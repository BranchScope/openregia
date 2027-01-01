import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Copy, Download } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { api } from '@/lib/api'
import { ago } from '@/lib/format'
import { rich, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import { Button, CopyText, ErrorBox, Field, IconButton, Input, Loading, Notice, Section, Select, Switch, btn, copy, toast, useAction } from '@/ui'

interface Skill {
  enabled: boolean
  skill_id: string
  name: string
  locale: string
  saved: boolean
  languages: string[]
  address: string
  secure: boolean
  stream: string
  texts: { locales: string[]; name: string; summary: string; about: string; examples: string[]; keywords: string[]; testing: string }
  call: { good: string | null; refused: string | null; reason: string; skill: string }
}

const b = (x: string) => <b>{x}</b>
const out = (href: string) => (x: string) => (
  <a className="font-semibold underline" href={href} target="_blank" rel="noreferrer">
    {x}
  </a>
)
const languageName = (l: string) => new Intl.DisplayNames([l], { type: 'language' }).of(l) ?? l

export function Alexa() {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const key = [s.id, 'alexa']
  const q = useQuery({ queryKey: key, queryFn: () => api.get<Skill>(s.base + '/alexa'), refetchInterval: (x) => (x.state.data?.enabled ? 10_000 : false) })
  const [edit, setEdit] = useState<Partial<Pick<Skill, 'name' | 'locale' | 'skill_id' | 'enabled'>>>({})
  if (q.error && !q.data) return <ErrorBox error={q.error} retry={q.refetch} />
  if (!q.data) return <Loading rows={10} />
  const d = q.data
  const f = { ...d, ...edit }
  const can = s.can('webhooks')
  const named = d.saved && edit.name === undefined && edit.locale === undefined
  const save = (what: string, v: Partial<Skill>) =>
    void run(what, async () => {
      qc.setQueryData(key, await api.put<Skill>(s.base + '/alexa', v))
      setEdit((e) => Object.fromEntries(Object.entries(e).filter(([k]) => !(k in v))))
      toast(t('saved'))
    })
  const inside = (l: string) => `interactionModels/custom/${l}.json`
  return (
    <div className="grid max-w-5xl gap-6">
      <p className="max-w-3xl">{t('alexa_intro')}</p>
      {!d.secure && <Notice tone="amber">{rich('alexa_wants_https', { a: (x) => <Link className="font-semibold underline" to="/system">{x}</Link> })}</Notice>}
      {d.secure && !d.stream && <Notice tone="amber">{rich('alexa_wants_mp3', { a: (x) => <Link className="font-semibold underline" to={s.link('audio')}>{x}</Link> })}</Notice>}

      <Section title={t('alexa_step_name')} intro={t('alexa_step_name_intro')}>
        <form
          className="grid gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            save('name', { name: f.name, locale: f.locale })
          }}
        >
          <Field label={t('alexa_language')}>
            <Select value={f.locale} disabled={!can} onChange={(e) => setEdit({ ...edit, locale: e.target.value })}>
              {d.languages.map((l) => (
                <option key={l} value={l} lang={l}>
                  {languageName(l)}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('alexa_name_label')} help={named ? t('alexa_people_will_say', { examples: d.texts.examples.join(' · ') }) : undefined}>
            <Input required minLength={2} maxLength={50} autoComplete="off" autoCapitalize="none" disabled={!can} value={f.name} onChange={(e) => setEdit({ ...edit, name: e.target.value })} />
          </Field>
          {can && (
            <Button type="submit" variant={named ? 'soft' : 'primary'} className="justify-self-start" disabled={named} busy={busy === 'name'}>
              {t('save')}
            </Button>
          )}
        </form>
      </Section>

      <Section title={t('alexa_step_package')} intro={t('alexa_step_package_intro')}>
        {named && d.secure ? (
          <a className={btn('primary') + ' justify-self-start'} href={`/api${s.base}/alexa/package`} download>
            <Download className="size-4" />
            {t('alexa_download')}
          </a>
        ) : (
          <>
            <Button disabled className="justify-self-start" icon={<Download className="size-4" />}>
              {t('alexa_download')}
            </Button>
            {!named && <p className="text-sm text-muted">{t('alexa_save_first')}</p>}
          </>
        )}
      </Section>

      <Section title={t('alexa_step_create')} intro={t('alexa_step_create_intro')}>
        <Steps>
          <li>{rich('alexa_do_open', { a: out('https://developer.amazon.com/alexa/console/ask') })}</li>
          <li>{rich('alexa_do_create', { b, locale: d.texts.locales[0] })}</li>
          <li>{rich('alexa_do_type', { b })}</li>
          <li>{rich('alexa_do_json', { b, file: inside(d.texts.locales[0]) })}</li>
          <li>{rich('alexa_do_audio', { b })}</li>
          <li>
            {rich('alexa_do_endpoint', { b })}
            <div className="mt-2">
              <CopyText text={d.address} />
            </div>
          </li>
          <li>{rich('alexa_do_build', { b })}</li>
          {d.texts.locales.length > 1 && (
            <li>
              {rich('alexa_do_languages', { b })} <span className="text-muted">{d.texts.locales.slice(1).join(', ')}</span>
            </li>
          )}
        </Steps>
      </Section>

      <Section title={t('alexa_step_on')} intro={rich('alexa_step_on_intro', { b })}>
        <form
          className="grid gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            save('on', { skill_id: f.skill_id, enabled: f.enabled })
          }}
        >
          <Field label={t('alexa_skill_id')}>
            <Input autoComplete="off" spellCheck={false} placeholder="amzn1.ask.skill.…" disabled={!can} value={f.skill_id} onChange={(e) => setEdit({ ...edit, skill_id: e.target.value })} />
          </Field>
          <Switch label={t('alexa_answer')} checked={f.enabled} disabled={!can} onChange={(v) => setEdit({ ...edit, enabled: v })} />
          {can && (
            <div className="flex flex-wrap gap-3">
              <Button type="submit" variant="primary" disabled={edit.skill_id === undefined && edit.enabled === undefined} busy={busy === 'on'}>
                {t('save')}
              </Button>
              <Button disabled={!d.enabled} busy={busy === 'try'} onClick={() => void run('try', () => api.post(s.base + '/alexa/try').then(() => toast(t('alexa_reached'))))}>
                {t('alexa_check')}
              </Button>
            </div>
          )}
        </form>
        {d.enabled && (
          <div role="status" className="grid gap-2 text-sm">
            {d.call.refused && (!d.call.good || d.call.skill) ? (
              <Notice tone="amber">
                <p>
                  {t('alexa_refused', { when: ago(d.call.refused) })} {d.call.reason}
                </p>
                {d.call.skill && (
                  <div className="mt-2 grid gap-1">
                    {t('alexa_other_id')}
                    <CopyText text={d.call.skill} />
                  </div>
                )}
              </Notice>
            ) : (
              <p className="text-muted">{d.call.good ? t('alexa_called', { when: ago(d.call.good) }) : t('alexa_not_called_yet')}</p>
            )}
          </div>
        )}
      </Section>

      <Section title={t('alexa_step_publish')} intro={rich('alexa_step_publish_intro', { b })}>
        <Steps>
          <li>
            {rich('alexa_do_texts', { b, folder: 'assets/images' })}
            <dl className="mt-3 grid gap-3">
              <Text name={t('alexa_short_text')}>{d.texts.summary}</Text>
              <Text name={t('alexa_long_text')}>{d.texts.about}</Text>
              {named && <Text name={t('alexa_examples')}>{d.texts.examples.join('\n')}</Text>}
              <Text name={t('alexa_keywords')}>{d.texts.keywords.join(', ')}</Text>
              {named && <Text name={t('alexa_for_testers')}>{d.texts.testing}</Text>}
            </dl>
          </li>
          <li>{rich('alexa_do_privacy', { b })}</li>
          <li>{t('alexa_do_submit')}</li>
        </Steps>
      </Section>
    </div>
  )
}

const Steps = ({ children }: { children: ReactNode }) => <ol className="grid list-decimal gap-3 pl-5 marker:font-bold">{children}</ol>

const Text = ({ name, children }: { name: string; children: string }) => (
  <div className="min-w-0">
    <dt className="text-note text-muted">{name}</dt>
    <dd className="flex items-start gap-2">
      <span className="min-w-0 flex-1 text-sm break-words whitespace-pre-line">{children}</span>
      <IconButton label={t('copy_what', { what: name })} className="size-8" onClick={() => void copy(children).then(() => toast(t('copied')))}>
        <Copy className="size-4" />
      </IconButton>
    </dd>
  </div>
)
