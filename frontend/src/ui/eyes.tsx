import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, Eye as EyeIcon, KeyRound, MoreVertical, Pencil, Plus, Send, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { ago, dateTime, day, hour } from '@/lib/format'
import { t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { Eye } from '@/lib/types'
import { Button, Checkbox, CopyText, Dialog, Field, FormDialog, Input, Menu, Notice, Panel, Segmented, Switch, Table, Tag, btn, confirm, toast, useAction } from '@/ui'

interface Means {
  bot: boolean
  telegram: boolean
  mail: boolean
  computer: boolean
}

const AWAY = 5 * 60_000
const away = (e: Eye) => !!e.seen_at && Date.now() - Date.parse(e.seen_at) > AWAY
const moment = (x: string) => (Date.now() - Date.parse(x) > 12 * 3600_000 ? dateTime(x) : hour(x))

/** Who listens to the station from another line, and writes when it is gone: this server could not tell that it is off. */
export function Eyes() {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const can = s.can('webhooks')
  const [edit, setEdit] = useState<Partial<Eye> | null>(null)
  const [get, setGet] = useState<number | null>(null)
  const list = useQuery({ queryKey: [s.id, 'eyes'], queryFn: () => api.get<Eye[]>(s.base + '/eyes'), refetchInterval: get ? 3000 : 20_000 }).data
  const means = useQuery({ queryKey: [s.id, 'eyes-means'], queryFn: () => api.get<Means>(s.base + '/eyes-means'), enabled: can }).data
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'eyes'] })
  if (!list || (!list.length && !can)) return null
  const getting = list.find((e) => e.id === get)
  const add = can && means && (
    <>
      <Button icon={<Plus className="size-4" />} onClick={() => setEdit({ address: 'https://' })}>
        {t('listen_to_another_radio')}
      </Button>
      {means.computer && (
        <Button icon={<Plus className="size-4" />} onClick={() => setEdit({ name: list.some((e) => !e.address) ? '' : t('my_computer') })}>
          {t('use_a_computer')}
        </Button>
      )}
    </>
  )
  return (
    <Panel flush={list.length > 0} title={t('an_eye_from_outside')} actions={add}>
      {!list.length ? (
        <div className="grid max-w-[80ch] gap-2 text-sm text-muted">
          <p>{t('an_eye_from_outside_intro')}</p>
          <p>{means?.computer === false ? t('a_computer_needs_who_manages_the_server') : t('which_eye_to_choose')}</p>
        </div>
      ) : (
        <Table head={[t('name'), t('what_it_hears'), t('on'), '']}>
          {list.map((e) => (
            <tr key={e.id} className="row-hover">
              <td>
                <p className="font-semibold break-words">{e.name}</p>
                <p className="text-note break-all text-muted">{e.address || [t('computer'), e.system].filter(Boolean).join(' · ')}</p>
              </td>
              <td>
                <Hears e={e} />
              </td>
              <td>
                <Switch label={<span className="sr-only">{t('name_active', { name: e.name })}</span>} checked={e.is_enabled} disabled={!can} onChange={(v) => void run('t', () => api.put(`${s.base}/eyes/${e.id}`, { is_enabled: v }).then(again))} />
              </td>
              <td className="text-right">
                {can && (
                  <Menu
                    label={t('actions_for_name', { name: e.name })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      ...(!e.address && means?.computer ? [{ label: t('get_the_program'), icon: <Download />, onClick: () => setGet(e.id) }] : []),
                      { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(e) },
                      {
                        label: t('send_a_test_message'),
                        icon: <Send />,
                        disabled: busy === 'try',
                        onClick: () =>
                          void run('try', async () => {
                            const r = await api.post<{ later: boolean }>(`${s.base}/eyes/${e.id}/try`, {})
                            toast(r.later ? t('it_leaves_from_that_computer') : t('sent'))
                          }),
                      },
                      ...(!e.address && means?.computer
                        ? [
                            {
                              label: t('give_a_new_key'),
                              icon: <KeyRound />,
                              onClick: async () => {
                                if (!(await confirm({ title: t('give_a_new_key'), body: t('the_old_program_stops_working'), action: t('go_on') }))) return
                                if (await run('k', () => api.post(`${s.base}/eyes/${e.id}/key`, {}).then(again))) setGet(e.id)
                              },
                            },
                          ]
                        : []),
                      {
                        label: t('delete'),
                        icon: <Trash2 />,
                        danger: true,
                        onClick: async () => {
                          if (await confirm({ title: t('delete_name_question', { name: e.name }), body: e.address ? undefined : t('the_program_forgets_the_keys'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/eyes/${e.id}`).then(again), t('deleted'))
                        },
                      },
                    ]}
                  />
                )}
              </td>
            </tr>
          ))}
        </Table>
      )}
      {edit && means && (
        <Form
          e={edit}
          means={means}
          onClose={(id) => {
            setEdit(null)
            void again()
            if (id) setGet(id)
          }}
        />
      )}
      {getting && <Program e={getting} onClose={() => setGet(null)} />}
    </Panel>
  )
}

function Hears({ e }: { e: Eye }) {
  const note = (x: string) => <p className="mt-0.5 text-note break-words text-muted">{x}</p>
  if (!e.is_enabled) return <span className="text-muted">{t('turned_off')}</span>
  if (!e.seen_at) return <span className="text-muted">{e.address ? t('it_is_about_to_listen') : t('never_seen_yet')}</span>
  return (
    <>
      {away(e) ? (
        <>
          <Tag tone="amber">{t('no_news_from_it')}</Tag>
          {note(t('last_seen_ago', { when: ago(e.seen_at) }) + (e.address ? '' : ' · ' + t('is_that_computer_on')))}
        </>
      ) : e.what ? (
        <>
          <Tag tone={e.told ? 'lamp' : 'amber'}>{t('something_is_wrong')}</Tag>
          {note(e.what + (e.since ? ' · ' + t('from_moment', { when: moment(e.since) }) : ''))}
        </>
      ) : (
        <>
          <Tag tone="ok">{t('it_hears_the_radio')}</Tag>
          {note(ago(e.seen_at) + (e.until ? ' · ' + t('certificate_until', { day: day(e.until) }) : ''))}
        </>
      )}
      {e.error && <p className="mt-0.5 text-note break-words text-lamp">{t('it_could_not_write', { error: e.error })}</p>}
      {e.deaf && note(t('it_does_not_know_silence'))}
    </>
  )
}

function Form({ e, means, onClose }: { e: Partial<Eye>; means: Means; onClose: (created?: number) => void }) {
  const s = useStation()
  const far = e.address !== undefined && e.address !== ''
  const [address, setAddress] = useState(e.address ?? '')
  const [name, setName] = useState(e.name ?? '')
  const [minutes, setMinutes] = useState(String(e.minutes ?? 3))
  const [telegram, setTelegram] = useState(e.telegram ?? means.bot)
  const [emails, setEmails] = useState((e.emails ?? []).join(', '))
  return (
    <FormDialog
      open
      title={e.id ? t('edit') : far ? t('listen_to_another_radio') : t('use_a_computer')}
      onClose={() => onClose()}
      onSubmit={async () => {
        const b = { name, minutes: Number(minutes), telegram, emails: emails.split(/[,;\s]+/).filter(Boolean), ...(far && { address }) }
        if (e.id) await api.put(`${s.base}/eyes/${e.id}`, b)
        const made = e.id ? undefined : await api.post<Eye>(s.base + '/eyes', b)
        onClose(far ? undefined : made?.id)
      }}
    >
      {far && (
        <Field label={t('address_of_the_radio')} help={t('its_page_or_its_stream')}>
          <Input required type="url" maxLength={300} value={address} onChange={(x) => setAddress(x.target.value)} />
        </Field>
      )}
      {(!far || e.id) && (
        <Field label={t('name')} help={far ? t('the_messages_have_this_name') : t('only_you_see_it')}>
          <Input required maxLength={60} value={name} onChange={(x) => setName(x.target.value)} />
        </Field>
      )}
      <Field label={t('minutes_without_sound')} help={t('before_it_writes')}>
        <Input required type="number" min={1} max={120} value={minutes} onChange={(x) => setMinutes(x.target.value)} />
      </Field>
      <div className="grid gap-1">
        <Checkbox checked={telegram} disabled={!means.bot} onChange={setTelegram} label={t('on_telegram_to_who_is_connected')} />
        {!means.telegram && <p className="text-note text-muted">{means.bot ? t('nobody_connected_to_the_bot') : t('there_is_no_bot_yet')}</p>}
      </div>
      <Field label={t('by_email_to')} help={means.mail ? t('more_addresses_with_a_comma') : t('first_set_up_the_email_server')}>
        <Input maxLength={600} disabled={!means.mail} value={emails} onChange={(x) => setEmails(x.target.value)} placeholder="me@example.com" />
      </Field>
      {!(telegram && means.telegram) && !(means.mail && emails.trim()) && <Notice tone="amber">{t('so_it_writes_to_nobody')}</Notice>}
      {!far && <p className="text-note text-muted">{t('that_computer_keeps_the_keys')}</p>}
    </FormDialog>
  )
}

type System = 'windows' | 'darwin' | 'linux'

function Program({ e, onClose }: { e: Eye; onClose: () => void }) {
  const s = useStation()
  const [system, setSystem] = useState<System>(/Mac/.test(navigator.userAgent) ? 'darwin' : /Linux|X11/.test(navigator.userAgent) && !/Android/.test(navigator.userAgent) ? 'linux' : 'windows')
  const key = useQuery({ queryKey: [s.id, 'eye-key', e.id, e.seen_at], queryFn: () => api.get<{ key: string }>(`${s.base}/eyes/${e.id}/key`), enabled: system !== 'windows', staleTime: 0 }).data?.key
  const here = window.location.origin
  const line = `curl -fL ${here}/api/eye/program/${system}-$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/') -o openregia-eye && chmod +x openregia-eye && ./openregia-eye -eye ${here} ${key ?? '…'}`
  return (
    <Dialog open onClose={onClose} title={t('the_program_for_name', { name: e.name })} size="lg">
      <div className="grid gap-4">
        <p className="text-sm">{t('use_one_on_another_line')}</p>
        <div className="grid justify-items-start gap-1.5">
          <p className="text-sm font-semibold">{t('which_computer_is_it')}</p>
          <Segmented
            label={t('which_computer_is_it')}
            value={system}
            onChange={setSystem}
            options={[
              { value: 'windows', label: 'Windows' },
              { value: 'darwin', label: 'Mac' },
              { value: 'linux', label: 'Linux' },
            ]}
          />
        </div>
        {system === 'windows' ? (
          <>
            <ol className="grid list-decimal gap-2 pl-5 text-sm">
              <li>{t('download_and_open_the_program')}</li>
              <li>{t('windows_does_not_know_it')}</li>
              <li>{t('leave_its_window_open')}</li>
            </ol>
            <a className={btn('primary') + ' justify-self-start'} href={`/api${s.base}/eyes/${e.id}/program?system=windows-amd64&at=${encodeURIComponent(here)}`} download>
              <Download className="size-4" />
              {t('get_the_program')}
            </a>
          </>
        ) : (
          <ol className="grid min-w-0 list-decimal gap-2 pl-5 text-sm">
            <li className="min-w-0">
              {t('paste_this_in_the_terminal')}
              <div className="mt-1 max-w-full">
                <CopyText text={line} />
              </div>
            </li>
            <li>{t('leave_its_window_open')}</li>
          </ol>
        )}
        <p className="text-note text-muted">{t('the_key_is_good_for_one_computer')}</p>
        <p className="flex items-center gap-2 rounded-ctl bg-sunken p-3 text-sm" role="status">
          <EyeIcon className="size-4 shrink-0" />
          {e.seen_at && !away(e) ? t('it_listens_and_has_written_to_you') : t('i_wait_for_the_computer')}
        </p>
      </div>
    </Dialog>
  )
}
