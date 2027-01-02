import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Keyboard, MoreVertical, Pencil, Plus, RefreshCw, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api } from '@/lib/api'
import { ago } from '@/lib/format'
import { t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { Pad } from '@/lib/mixer'
import type { Automation } from '@/lib/types'
import { Button, CopyText, Empty, ErrorBox, Field, Fold, FormDialog, Input, Loading, Menu, Notice, Panel, Section, Select, Switch, Tag, confirm, useAction, useForm } from '@/ui'

interface Home {
  is_enabled: boolean
  address: string
  secure: boolean
  user: string
  password: string
  topic: string
  buttons: boolean
  now: boolean
  state: { since: string | null; error: string }
}
interface Key {
  id: number
  name: string
  do: string
  target: number
  now: boolean
  key: string
  used_at: string | null
}

const DOES: [string, string][] = [
  ['mic', t('deck_does_mic')],
  ['pad', t('deck_does_pad')],
  ['skip', t('deck_does_skip')],
  ['automation', t('deck_does_automation')],
  ['light', t('deck_does_light')],
  ['listeners', t('deck_does_listeners')],
]

/** The "on air" light: what the station says to the lamps of a house, and the keys that press something here. */
export function SmartHome() {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'home'], queryFn: () => api.get<Home>(s.base + '/home'), refetchInterval: (x) => (x.state.data?.is_enabled ? 3000 : false) })
  if (q.error && !q.data) return <ErrorBox error={q.error} retry={q.refetch} />
  if (!q.data) return <Loading rows={10} />
  return (
    <div className="grid gap-6">
      <p className="max-w-3xl">{t('smart_home_intro')}</p>
      <Broker saved={q.data} />
      <Keys />
    </div>
  )
}

function Broker({ saved }: { saved: Home }) {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const { state, ...before } = saved
  const f = useForm(before)
  const can = s.can('webhooks')
  const dirty = JSON.stringify(f.v) !== JSON.stringify(before)
  return (
    <Section title="Home Assistant (MQTT)" intro={t('smart_home_mqtt_intro')}>
      {saved.is_enabled && (
        <div aria-live="polite">{state.since ? <Notice tone="ok">{t('smart_home_connected', { when: ago(state.since) })}</Notice> : <Notice tone="amber">{state.error ? t('smart_home_not_connected', { error: state.error }) : t('smart_home_connecting')}</Notice>}</div>
      )}
      <form
        className="grid gap-5"
        onSubmit={(e) => {
          e.preventDefault()
          void run(
            'save',
            async () => {
              const { state: _, ...now } = await api.put<Home>(s.base + '/home', f.v)
              f.setV(now)
              await qc.invalidateQueries({ queryKey: [s.id, 'home'] })
            },
            t('saved'),
          )
        }}
      >
        <Switch label={t('smart_home_on')} disabled={!can} {...f.flag('is_enabled')} />
        <Field label={t('smart_home_address')} help={t('smart_home_address_help')}>
          <Input required={f.v.is_enabled} placeholder="homeassistant.example.com:1883" autoComplete="off" autoCapitalize="none" spellCheck={false} disabled={!can} {...f.text('address')} />
        </Field>
        <div className="grid items-start gap-5 sm:grid-cols-2">
          <Field label={t('username')}>
            <Input autoComplete="off" autoCapitalize="none" disabled={!can} {...f.text('user')} />
          </Field>
          <Field label={t('password')}>
            <Input type="password" autoComplete="new-password" disabled={!can} {...f.text('password')} />
          </Field>
        </div>
        <Switch label={t('smart_home_secure')} help={t('smart_home_secure_help')} disabled={!can} {...f.flag('secure')} />
        <Switch label={t('smart_home_buttons')} help={t('smart_home_buttons_help')} disabled={!can} {...f.flag('buttons')} />
        {f.v.buttons && <Switch label={t('deck_right_away')} help={t('deck_right_away_help')} disabled={!can} {...f.flag('now')} />}
        <Fold title={t('smart_home_topic')} note={f.v.topic}>
          <Field label={t('smart_home_topic')} help={t('smart_home_topic_help')}>
            <Input autoComplete="off" autoCapitalize="none" spellCheck={false} disabled={!can} {...f.text('topic')} />
          </Field>
        </Fold>
        {can && (
          <Button type="submit" variant={dirty ? 'primary' : 'soft'} className="justify-self-start" disabled={!dirty} busy={busy === 'save'}>
            {t('save')}
          </Button>
        )}
      </form>
    </Section>
  )
}

function Keys() {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const q = useQuery({ queryKey: [s.id, 'keys'], queryFn: () => api.get<Key[]>(s.base + '/keys') })
  const [edit, setEdit] = useState<Partial<Key> | null>(null)
  const [turn, setTurn] = useState(0)
  const can = s.can('webhooks')
  const some = !!q.data?.length
  useEffect(() => {
    if (!some) return
    const i = setInterval(() => document.hidden || setTurn((x) => x + 1), 5000)
    return () => clearInterval(i)
  }, [some])
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'keys'] })
  return (
    <>
      <Panel
        flush
        title={t('deck_keys')}
        actions={
          can && (
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({})}>
              {t('deck_new_key')}
            </Button>
          )
        }
      >
        <p className="max-w-[72ch] px-5 pt-1 pb-4 text-sm text-muted">{t('deck_intro')}</p>
        {!q.data ? (
          <Loading />
        ) : !some ? (
          <Empty title={t('deck_no_keys')} icon={<Keyboard />}>
            {t('deck_no_keys_help')}
          </Empty>
        ) : (
          <ul className="border-t border-line/60">
            {q.data.map((k) => (
              <li key={k.id} className="flex items-start gap-4 border-b border-line/60 px-5 py-4 last:border-0">
                {k.key && <img src={`/api/key/${k.key}/picture.png?${turn}`} alt="" width={72} height={72} className="size-[72px] shrink-0 rounded-ctl" />}
                <div className="grid min-w-0 flex-1 gap-1.5">
                  <p className="font-bold">{k.name}</p>
                  <p className="text-sm">
                    {DOES.find((x) => x[0] === k.do)?.[1]}
                    {k.do === 'pad' && k.now && <Tag>{t('deck_right_away_tag')}</Tag>}
                  </p>
                  {k.key && (
                    <div className="grid grid-cols-[auto_minmax(0,1fr)] items-center gap-x-3 gap-y-1 text-note max-sm:grid-cols-[minmax(0,1fr)]">
                      {k.do !== 'light' && k.do !== 'listeners' && (
                        <>
                          <span className="text-muted">{t('deck_address')}</span>
                          <CopyText text={`${location.origin}/api/key/${k.key}`} label={t('deck_copy_address', { name: k.name })} />
                        </>
                      )}
                      <span className="text-muted">{t('deck_picture')}</span>
                      <CopyText text={`${location.origin}/api/key/${k.key}/picture.png`} label={t('deck_copy_picture', { name: k.name })} />
                    </div>
                  )}
                  {k.used_at && <p className="text-note text-muted">{t('last_time_when', { when: ago(k.used_at) })}</p>}
                </div>
                {can && (
                  <Menu
                    label={t('actions_for_name', { name: k.name })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(k) },
                      {
                        label: t('deck_another_address'),
                        icon: <RefreshCw />,
                        onClick: async () => {
                          if (await confirm({ title: t('deck_another_address_sure', { name: k.name }), body: t('deck_another_address_body'), action: t('deck_another_address') })) await run('a', () => api.post(`${s.base}/keys/${k.id}/again`).then(again), t('done'))
                        },
                      },
                      {
                        label: t('delete'),
                        icon: <Trash2 />,
                        danger: true,
                        onClick: async () => {
                          if (await confirm({ title: t('delete_name_question', { name: k.name }), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/keys/${k.id}`).then(again))
                        },
                      },
                    ]}
                  />
                )}
              </li>
            ))}
          </ul>
        )}
      </Panel>
      {edit && <KeyForm key={edit.id ?? 0} k={edit} onClose={() => setEdit(null)} saved={again} />}
    </>
  )
}

function KeyForm({ k, onClose, saved }: { k: Partial<Key>; onClose: () => void; saved: () => unknown }) {
  const s = useStation()
  const f = useForm<Partial<Key>>({ do: 'mic', target: 0, now: false, name: '', ...k })
  const pads = useQuery({ queryKey: [s.id, 'pads'], enabled: f.v.do === 'pad', queryFn: () => api.get<Pad[]>(s.base + '/pads') }).data
  const autos = useQuery({ queryKey: [s.id, 'automations'], enabled: f.v.do === 'automation', queryFn: () => api.get<Automation[]>(s.base + '/automations') }).data
  const list = f.v.do === 'pad' ? pads?.map((p) => ({ id: p.id, name: p.label || p.title || '–' })) : f.v.do === 'automation' ? autos?.map((a) => ({ id: a.id, name: a.name })) : undefined
  return (
    <FormDialog
      open
      onClose={onClose}
      title={k.id ? t('deck_edit_key') : t('deck_new_key')}
      onSubmit={async () => {
        const v = { name: f.v.name, do: f.v.do, target: f.v.target, now: f.v.now }
        await (k.id ? api.put(`${s.base}/keys/${k.id}`, v) : api.post(s.base + '/keys', v))
        await saved()
        onClose()
      }}
    >
      <Field label={t('deck_what')}>
        <Select value={f.v.do} onChange={(e) => f.setV({ ...f.v, do: e.target.value, target: 0 })}>
          {DOES.map(([id, name]) => (
            <option key={id} value={id}>
              {name}
            </option>
          ))}
        </Select>
      </Field>
      {list &&
        (list.length ? (
          <Field label={f.v.do === 'pad' ? t('deck_which_jingle') : t('deck_which_automation')}>
            <Select required value={f.v.target || ''} onChange={(e) => f.set('target', +e.target.value)}>
              <option value="" disabled>
                {t('choose')}
              </option>
              {list.map((x) => (
                <option key={x.id} value={x.id}>
                  {x.name}
                </option>
              ))}
            </Select>
          </Field>
        ) : (
          <Notice tone="amber">{f.v.do === 'pad' ? t('deck_no_jingles') : t('deck_no_automations')}</Notice>
        ))}
      {f.v.do === 'pad' && <Switch label={t('deck_right_away')} help={t('deck_right_away_help')} {...f.flag('now')} />}
      <Field label={t('deck_name')} help={t('deck_name_help')}>
        <Input maxLength={40} {...f.text('name')} />
      </Field>
    </FormDialog>
  )
}
