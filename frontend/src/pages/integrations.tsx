import { useQuery, useQueryClient } from '@tanstack/react-query'
import { MoreVertical, Pencil, Plus, Send, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { Navigate, useParams } from 'react-router'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { ago } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Webhook, WebhookType } from '@/lib/types'
import { Button, Checkbox, Dialog, Empty, Field, FormDialog, Input, Loading, Menu, Notice, Page, Panel, Switch, Table, Tabs, Tag, Textarea, confirm, toast, useAction } from '@/ui'
import { Eyes } from '@/ui/eyes'
import { Alexa } from './alexa'
import { Automations } from './automations'
import { Calls } from './calls'
import { SmartHome } from './smart-home'
import { Lives } from './lives'

export function IntegrationsPage() {
  const { view = 'notifications' } = useParams()
  const s = useStation()
  if (!['notifications', 'live', 'calls', 'alexa', 'automations', 'home'].includes(view)) return <Navigate to={s.link('integrations')} replace />
  return (
    <Page title={t('integrations')} intro={t('your_station_on_the_other_platforms')}>
      <Tabs
        items={[
          { to: s.link('integrations'), label: t('notifications'), end: true },
          { to: s.link('integrations/live'), label: t('live_video'), end: true },
          { to: s.link('integrations/calls'), label: t('calls_tab'), end: true },
          { to: s.link('integrations/alexa'), label: 'Alexa', end: true },
          { to: s.link('integrations/automations'), label: t('automations'), end: true },
          { to: s.link('integrations/home'), label: t('smart_home'), end: true },
        ]}
      />
      {view === 'live' ? <Lives /> : view === 'calls' ? <Calls /> : view === 'alexa' ? <Alexa /> : view === 'automations' ? <Automations /> : view === 'home' ? <SmartHome /> : <Notifications />}
    </Page>
  )
}

function Notifications() {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const types = useQuery({ queryKey: ['webhook-types'], staleTime: Infinity, queryFn: () => api.get<{ types: WebhookType[]; triggers: [string, string][] }>('/webhook-types') }).data
  const q = useQuery({ queryKey: [s.id, 'webhooks'], queryFn: () => api.get<Webhook[]>(s.base + '/webhooks') })
  const [edit, setEdit] = useState<Partial<Webhook> | null>(null)
  const [pick, setPick] = useState(false)
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'webhooks'] })
  const can = s.can('webhooks')
  const type = (name: string) => types?.types.find((x) => x.type === name)
  return (
    <>
      <Panel
        flush
        title={t('tell_other_services_when_something_happens')}
        actions={
          can && (
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setPick(true)}>
              {t('new_integration')}
            </Button>
          )
        }
      >
        {!q.data ? (
          <Loading />
        ) : !q.data.length ? (
          <Empty title={t('no_integrations')} icon={<Send />}>
            {t('one_thats_useful_right_away')}
          </Empty>
        ) : (
          <Table head={[t('integration'), { label: t('when'), className: 'max-md:hidden' }, t('last_sent'), t('on'), '']}>
            {q.data.map((w) => {
              const kind = type(w.type)
              return (
                <tr key={w.id} className="row-hover">
                  <td>
                    <p className="font-semibold">{w.name}</p>
                    <p className="text-note text-muted">{kind?.name}</p>
                  </td>
                  <td className="max-w-72 text-muted max-md:hidden">
                    {kind?.triggers?.length ? (kind.triggers[0] === 'periodic' ? t('every_minute') : t('on_every_track')) : (w.triggers ?? []).map((x) => types?.triggers.find((y) => y[0] === x)?.[1]).join(', ') || t('never_choose_an_event')}
                  </td>
                  <td>{w.last_error ? <Tag tone="lamp" title={w.last_error}>{t('error')}</Tag> : w.last_sent ? ago(w.last_sent) : <span className="text-muted">{t('never')}</span>}</td>
                  <td>
                    <Switch label={<span className="sr-only">{t('name_active', { name: w.name })}</span>} checked={w.is_enabled} disabled={!can} onChange={(v) => void run('t', () => api.put(`${s.base}/webhooks/${w.id}`, { ...w, is_enabled: v }).then(again))} />
                  </td>
                  <td className="text-right">
                    {can && (
                      <Menu
                        label={t('actions_for_name', { name: w.name })}
                        icon={<MoreVertical className="size-4" />}
                        items={[
                          { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(w) },
                          { label: t('try_it_now'), icon: <Send />, disabled: busy === 'test', onClick: () => void run('test', () => api.post(`${s.base}/webhooks/${w.id}/test`).finally(again), t('sent')) },
                          {
                            label: t('delete'),
                            icon: <Trash2 />,
                            danger: true,
                            onClick: async () => {
                              if (await confirm({ title: t('delete_name_question', { name: w.name }), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/webhooks/${w.id}`).then(again), t('integration_deleted'))
                            },
                          },
                        ]}
                      />
                    )}
                  </td>
                </tr>
              )
            })}
          </Table>
        )}
      </Panel>
      {q.data?.some((w) => w.last_error) && (
        <Notice tone="lamp">
          {q.data
            .filter((w) => w.last_error)
            .map((w) => (
              <p key={w.id}>
                <strong>{w.name}:</strong> {w.last_error}
              </p>
            ))}
        </Notice>
      )}
      <Dialog open={pick} onClose={() => setPick(false)} title={t('where_do_you_want_to_send')} size="lg">
        <ul className="grid gap-2 sm:grid-cols-2">
          {[...(types?.types ?? [])].sort((a, b) => +(a.type === 'generic') - +(b.type === 'generic')).map((kind) => (
            <li key={kind.type}>
              <button
                className="grid size-full content-start gap-0.5 rounded-ctl border border-line p-3 text-left transition hover:border-brand hover:bg-brand-soft/50"
                onClick={() => {
                  setPick(false)
                  setEdit({ type: kind.type, name: kind.name })
                }}
              >
                <span className="text-sm font-semibold">{kind.name}</span>
                <span className="text-note leading-snug text-muted">{kind.description}</span>
              </button>
            </li>
          ))}
        </ul>
      </Dialog>
      <Eyes />
      {edit && types && <WebhookForm w={edit} kind={type(edit.type!)!} triggers={types.triggers} onClose={() => setEdit(null)} again={again} />}
    </>
  )
}

function WebhookForm({ w, kind, triggers, onClose, again }: { w: Partial<Webhook>; kind: WebhookType; triggers: [string, string][]; onClose: () => void; again: () => void }) {
  const s = useStation()
  const [name, setName] = useState(w.name ?? kind.name)
  const [on, setOn] = useState<string[]>(w.triggers ?? ['song_changed'])
  const [cfg, setCfg] = useState<Record<string, string>>(() => Object.fromEntries(kind.fields.map((x) => [x.key, w.config?.[x.key] ?? (w.id ? '' : (x.default ?? ''))])))
  const fixed = !!kind.triggers?.length
  return (
    <FormDialog
      open
      size="lg"
      title={w.id ? t('edit_name', { name: w.name }) : kind.name}
      onClose={onClose}
      onSubmit={async () => {
        if (!fixed && !on.length) throw new Error(t('choose_at_least_one_event'))
        const b = { name, type: kind.type, is_enabled: w.is_enabled ?? true, config: cfg, triggers: fixed ? [] : on }
        if (w.id) await api.put(`${s.base}/webhooks/${w.id}`, b)
        else await api.post(s.base + '/webhooks', b)
        toast(t('integration_saved'))
        again()
        onClose()
      }}
    >
      <Field label={t('name')}>
        <Input value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      {!fixed && (
        <fieldset className="grid gap-2 sm:grid-cols-2">
          <legend className="mb-2 text-sm font-semibold">{t('when_to_notify')}</legend>
          {triggers.map(([k, l]) => (
            <Checkbox key={k} label={l} checked={on.includes(k)} onChange={(v) => setOn(v ? [...on, k] : on.filter((x) => x !== k))} />
          ))}
        </fieldset>
      )}
      {kind.fields.map((x) => (
        <Field key={x.key} label={x.label} help={x.help}>
          {x.type === 'textarea' ? (
            <Textarea required={x.required} value={cfg[x.key]} onChange={(e) => setCfg({ ...cfg, [x.key]: e.target.value })} />
          ) : (
            <Input type={x.type === 'password' ? 'password' : x.type === 'url' ? 'url' : 'text'} autoComplete="off" required={x.required} value={cfg[x.key]} onChange={(e) => setCfg({ ...cfg, [x.key]: e.target.value })} />
          )}
        </Field>
      ))}
    </FormDialog>
  )
}
