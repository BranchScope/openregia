import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Languages as Icon, MoreVertical, Pencil, Plus, QrCode, RefreshCw, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { plural, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { Language } from '@/lib/types'
import { Button, CopyText, Dialog, Empty, ErrorBox, Field, FormDialog, Input, Loading, Menu, Page, Panel, Segmented, Switch, Tag, confirm, useAction, useForm } from '@/ui'
import { PhoneLink } from '@/ui/qr'

const EMPTY: Partial<Language> = { name: '', mount: '', lower: 16, is_enabled: true }

/** The languages in which one can listen to the station, each with the link for its interpreter. */
export function LanguagesPage() {
  const s = useStation()
  const qc = useQueryClient()
  const key = [s.id, 'languages']
  const q = useQuery({ queryKey: key, queryFn: () => api.get<Language[]>(s.base + '/languages'), refetchInterval: 10_000 })
  const again = () => qc.invalidateQueries({ queryKey: key })
  const { run } = useAction()
  const [edit, setEdit] = useState<Partial<Language> | null>(null)
  const [link, setLink] = useState<Language | null>(null)
  const can = s.can('streamers')
  const short = s.overview?.station.short_name
  const invitation = (l: Language) => `${location.origin}/${short}/interpreter#${l.key}`
  return (
    <Page
      title={t('show_in_other_languages')}
      intro={t('an_interpreter_listens_and_talks')}
      actions={
        can && (
          <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit(EMPTY)}>
            {t('add_a_language')}
          </Button>
        )
      }
    >
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {!q.data ? (
        <Loading />
      ) : !q.data.length ? (
        <Panel>
          <Empty title={t('no_languages_yet')} icon={<Icon />}>
            {t('add_a_language_and_send_its_link')}
          </Empty>
        </Panel>
      ) : (
        <ul className="grid gap-4 lg:grid-cols-2">
          {q.data.map((l) => (
            <li key={l.id} className="grid content-start gap-4 rounded-panel bg-surface p-5">
              <div className="flex items-start gap-2">
                <div className="min-w-0 flex-1">
                  <p className="text-lg leading-tight font-bold break-words">{l.name}</p>
                  <p className="text-sm text-muted">{!l.is_enabled ? t('nobody_can_listen_to_it_now') : l.here ? t('name_is_interpreting', { name: l.here }) : t('without_an_interpreter_the_usual_program')}</p>
                </div>
                {l.is_enabled && l.here && <Tag tone="lamp">{t('interpreter_here')}</Tag>}
                {can && (
                  <Menu
                    label={t('actions_for_name', { name: l.name })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(l) },
                      {
                        label: t('make_a_new_link'),
                        icon: <RefreshCw />,
                        onClick: async () => {
                          if (await confirm({ title: t('make_a_new_link'), body: t('the_link_you_sent_stops_working'), action: t('make_a_new_link') })) await run('link', () => api.post(`${s.base}/languages/${l.id}/link`).then(again), t('saved'))
                        },
                      },
                      {
                        label: t('delete'),
                        icon: <Trash2 />,
                        danger: true,
                        onClick: async () => {
                          if (await confirm({ title: t('delete_name_question', { name: l.name }), body: t('its_address_stops_working'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/languages/${l.id}`).then(again))
                        },
                      },
                    ]}
                  />
                )}
              </div>
              {can && l.is_enabled && (
                <div className="grid gap-1.5">
                  <p className="text-sm font-semibold">{t('link_for_the_interpreter')}</p>
                  <div className="flex flex-wrap items-center gap-2">
                    <CopyText text={invitation(l)} label={t('copy_the_invitation')} />
                    <Button small icon={<QrCode className="size-4" />} onClick={() => setLink(l)}>
                      {t('open_it_on_a_phone')}
                    </Button>
                  </div>
                </div>
              )}
              {l.is_enabled && (
                <div className="grid gap-1.5">
                  <p className="text-sm font-semibold">{t('where_one_listens')}</p>
                  <CopyText text={new URL(l.url, location.origin).href} />
                  <p className="num text-note text-muted">{l.listeners ? plural(l.listeners, 'n_listen_in_this_language') : t('nobody_listens_in_this_language_yet')}</p>
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
      {link && (
        <Dialog open size="sm" title={link.name} onClose={() => setLink(null)}>
          <PhoneLink url={invitation(link)} label={t('whoever_opens_it_can_talk_there')} />
        </Dialog>
      )}
      {edit && <LanguageForm x={edit} onClose={() => (setEdit(null), void again())} />}
    </Page>
  )
}

function LanguageForm({ x, onClose }: { x: Partial<Language>; onClose: () => void }) {
  const s = useStation()
  const f = useForm({ name: x.name ?? '', mount: x.mount ?? '', lower: x.lower ?? 16, is_enabled: x.is_enabled ?? true })
  const save = async () => {
    await (x.id ? api.put(`${s.base}/languages/${x.id}`, f.v) : api.post(s.base + '/languages', f.v))
    onClose()
  }
  const near = [10, 16, 24].reduce((a, b) => (Math.abs(b - f.v.lower) < Math.abs(a - f.v.lower) ? b : a))
  return (
    <FormDialog open title={x.id ? t('edit_the_language') : t('add_a_language')} onClose={onClose} onSubmit={save}>
      <Field label={t('name_of_the_language')} help={t('as_who_speaks_it_writes_it')}>
        <Input required maxLength={30} placeholder="English" {...f.text('name')} />
      </Field>
      <Field label={t('end_of_its_address')} help={t('empty_it_comes_from_the_name')}>
        <Input maxLength={30} placeholder="english" {...f.text('mount')} />
      </Field>
      <div className="grid justify-items-start gap-1.5">
        <p className="text-sm font-semibold">{t('the_show_under_the_interpreter')}</p>
        <Segmented
          label={t('the_show_under_the_interpreter')}
          value={String(near)}
          onChange={(v) => f.set('lower', Number(v))}
          options={[
            { value: '10', label: t('well_heard') },
            { value: '16', label: t('in_the_background') },
            { value: '24', label: t('barely_heard') },
          ]}
        />
      </div>
      <Switch {...f.flag('is_enabled')} label={t('one_can_listen_to_it')} help={t('the_page_shows_it_while_the_interpreter')} />
    </FormDialog>
  )
}
