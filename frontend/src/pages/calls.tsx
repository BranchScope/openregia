import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, LogOut, MoreVertical, Pencil, Phone, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { plural, rich, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { ago } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { BotAccount, BotCall } from '@/lib/types'
import { Button, Empty, Field, FormDialog, Input, Loading, Menu, NumberInput, Panel, Select, Switch, Table, Tag, confirm, useAction } from '@/ui'
import { BotsOff } from '@/ui/bots'
import { Frames } from '@/ui/frames'

type Kind = BotAccount['kind']
const NAMES: Record<Kind, string> = { telegram: 'Telegram', discord: 'Discord' }
const SOUNDS = {
  best: { kbps: 510, name: () => t('best_for_a_call'), help: () => t('the_most_a_call_can_carry') },
  balanced: { kbps: 256, name: () => t('balanced_for_a_call'), help: () => t('half_the_data_and_what_is_missing_cannot_be_heard') },
  light: { kbps: 128, name: () => t('light_for_a_call'), help: () => t('left_and_right_together_for_weak_connections') },
}
const out = (href: string) => (x: string) => (
  <a className="font-semibold underline" href={href} target="_blank" rel="noreferrer">
    {x}
  </a>
)

/** The station in the voice chats of Telegram and in the voice channels of Discord. */
export function Calls() {
  const s = useStation()
  const qc = useQueryClient()
  const opts = { refetchInterval: 2500 }
  const on = useQuery({ queryKey: [s.id, 'bots-status'], queryFn: () => api.get<{ running: boolean }>(s.base + '/bots-status'), ...opts }).data
  const bots = useQuery({ queryKey: [s.id, 'bots'], queryFn: () => api.get<BotAccount[]>(s.base + '/bots'), ...opts }).data
  const calls = useQuery({ queryKey: [s.id, 'calls'], queryFn: () => api.get<BotCall[]>(s.base + '/calls'), ...opts }).data
  const again = () => Promise.all(['bots', 'calls'].map((k) => qc.invalidateQueries({ queryKey: [s.id, k] })))
  if (!on || !bots || !calls) return <Loading rows={8} />
  return (
    <>
      {!on.running && (
        <BotsOff text={t('the_bots_are_off')} />
      )}
      {(['telegram', 'discord'] as Kind[]).map((k) => {
        const b = bots.find((x) => x.kind === k)
        return <Service key={k} kind={k} b={b} calls={calls.filter((c) => c.account_id === b?.id)} again={again} running={on.running} />
      })}
    </>
  )
}

function Service({ kind, b, calls, again, running }: { kind: Kind; b?: BotAccount; calls: BotCall[]; again: () => unknown; running: boolean }) {
  const s = useStation()
  const { run } = useAction()
  const can = s.can('webhooks')
  const [setup, setSetup] = useState(false)
  const [edit, setEdit] = useState<Partial<BotCall> | null>(null)
  const st = b?.state
  const missing = kind === 'telegram' && b && (!b.signed_in || !!st?.need) // Telegram can sign an account out by itself
  return (
    <Panel
      flush={!!b}
      title={
        <span className="flex flex-wrap items-center gap-2">
          {NAMES[kind]}
          {b && running && (st?.error ? <Tag tone="lamp">{t('error')}</Tag> : st?.status === 'ready' ? <Tag tone="ok">{t('ready')}</Tag> : st?.status === 'waiting' ? null : <Tag>{t('connecting')}</Tag>)}
        </span>
      }
      actions={
        can &&
        (b ? (
          <>
            {!missing && (
              <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({ account_id: b.id, video: false, quality: '1080', sound: 'best', volume: 100, is_enabled: true })}>
                {t('add_a_call')}
              </Button>
            )}
            <Menu
              label={t('actions_for_name', { name: NAMES[kind] })}
              icon={<MoreVertical className="size-4" />}
              items={[
                { label: t('edit'), icon: <Pencil />, onClick: () => setSetup(true) },
                b.signed_in && { label: t('sign_out_the_account'), icon: <LogOut />, onClick: () => run('out', () => api.del(`${s.base}/bots/${b.id}/login`).then(again)) },
                {
                  label: t('turn_off_and_delete'),
                  icon: <Trash2 />,
                  danger: true,
                  onClick: async () => {
                    if (await confirm({ title: t('delete_name_question', { name: NAMES[kind] }), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/bots/${b.id}`).then(again), t('deleted'))
                  },
                },
              ]}
            />
          </>
        ) : (
          <Button variant="primary" onClick={() => setSetup(true)}>
            {t('set_up')}
          </Button>
        ))
      }
    >
      {!b ? (
        <p className="max-w-[65ch] text-sm text-muted">
          {kind === 'telegram' ? t('a_bot_for_the_commands_and_an_account') : t('a_bot_joins_the_voice_channels')} {t('people_listen_without_leaving_the_chat')}
        </p>
      ) : (
        <>
          {(st?.name || st?.error) && (
            <div className="grid gap-1 px-5 pb-4 text-sm">
              {st.error && !missing && <p className="font-semibold text-lamp">{st.error}</p>}
              {st.name && (
                <p className="flex flex-wrap gap-x-5 text-muted">
                  <span>
                    Bot: <strong className="text-ink">{st.name}</strong>
                  </span>
                  {st.user && <span>{t('account_name', { name: st.user })}</span>}
                </p>
              )}
              {st.invite && (
                <a href={st.invite} target="_blank" rel="noreferrer" className="inline-flex w-fit items-center gap-1.5 font-semibold underline">
                  {kind === 'telegram' ? t('add_the_bot_to_a_group') : t('bring_the_bot_to_your_server')} <ExternalLink className="size-3.5" />
                </a>
              )}
            </div>
          )}
          {missing && running ? (
            <SignIn b={b} again={again} />
          ) : !calls.length ? (
            <Empty title={t('nowhere_yet')} icon={<Phone />}>
              {kind === 'telegram' ? t('or_write_play_in_the_group') : t('or_use_play_in_a_voice_channel')}
            </Empty>
          ) : (
            <Table head={[t('where_it_plays'), t('status'), t('on'), '']}>
              {calls.map((c) => (
                <tr key={c.id} className="row-hover">
                  <td>
                    <p className="font-semibold">{c.title || c.place}</p>
                    {c.video && <p className="text-note text-muted">{t('with_video_quality', { q: c.quality })}</p>}
                  </td>
                  <td>
                    {c.status === 'on_air' ? (
                      <>
                        <Tag tone="ok">{t('on_air')}</Tag>
                        {c.since && (
                          <p className="mt-0.5 text-note text-muted">
                            {ago(c.since)}
                            {c.viewers != null && <>, {plural(c.viewers, 'n_people_now')}</>}
                          </p>
                        )}
                      </>
                    ) : c.status === 'error' ? (
                      <>
                        <Tag tone="lamp">{t('error')}</Tag>
                        <p className="mt-0.5 max-w-[40ch] text-note text-muted">{c.error}</p>
                      </>
                    ) : c.asked && !c.is_enabled ? (
                      <>
                        <Tag tone="amber">{t('waiting_for_your_yes')}</Tag>
                        <p className="mt-0.5 max-w-[40ch] text-note text-muted">{t('somebody_asked_from_there')}</p>
                      </>
                    ) : c.status === 'connecting' ? (
                      <Tag>{t('connecting')}</Tag>
                    ) : (
                      <span className="text-muted">{c.is_enabled ? t('starts_with_the_station') : t('off')}</span>
                    )}
                  </td>
                  <td>
                    <Switch label={<span className="sr-only">{t('name_active', { name: c.title })}</span>} checked={c.is_enabled} disabled={!can} onChange={(v) => void run('t', () => api.put(`${s.base}/calls/${c.id}`, { ...c, is_enabled: v }).then(again))} />
                  </td>
                  <td className="text-right">
                    {can && (
                      <Menu
                        label={t('actions_for_name', { name: c.title })}
                        icon={<MoreVertical className="size-4" />}
                        items={[
                          { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(c) },
                          { label: t('delete'), icon: <Trash2 />, danger: true, onClick: () => run('dc', () => api.del(`${s.base}/calls/${c.id}`).then(again), t('deleted')) },
                        ]}
                      />
                    )}
                  </td>
                </tr>
              ))}
            </Table>
          )}
          {!missing && (
            <div className="border-t border-line px-5 py-4">
              <Switch label={t('anyone_can_bring_the_station_to_their_group')} help={t('off_every_new_place_waits_for_your_yes')} checked={b.open} disabled={!can} onChange={(open) => void run('open', () => api.put(`${s.base}/bots/${b.id}`, { open }).then(again))} />
            </div>
          )}
        </>
      )}
      {setup && <Setup kind={kind} b={b} onClose={() => setSetup(false)} again={again} />}
      {edit && b && <CallForm c={edit} b={b} onClose={() => setEdit(null)} again={again} />}
    </Panel>
  )
}

function Setup({ kind, b, onClose, again }: { kind: Kind; b?: BotAccount; onClose: () => void; again: () => unknown }) {
  const s = useStation()
  const [f, setF] = useState({ token: b?.token ?? '', api_id: b?.api_id ? String(b.api_id) : '', api_hash: b?.api_hash ?? '' })
  const steps: ReactNode[] =
    kind === 'telegram'
      ? [rich('open_my_telegram_org_and_create_an_app', { a: out('https://my.telegram.org') }), t('copy_api_id_and_api_hash_here'), rich('write_to_botfather_and_create_a_bot', { a: out('https://t.me/BotFather') })]
      : [rich('open_the_discord_developer_portal', { a: out('https://discord.com/developers/applications') }), t('under_bot_press_reset_token')]
  return (
    <FormDialog
      open
      size="lg"
      title={NAMES[kind]}
      onClose={onClose}
      onSubmit={async () => {
        const v = { kind, token: f.token, api_id: Number(f.api_id) || 0, api_hash: f.api_hash }
        if (b) await api.put(`${s.base}/bots/${b.id}`, v)
        else await api.post(s.base + '/bots', v)
        await again()
        onClose()
      }}
    >
      <ol className="grid list-decimal gap-1 rounded-ctl bg-sunken p-3 pl-8 text-sm">
        {steps.map((x, i) => (
          <li key={i}>{x}</li>
        ))}
      </ol>
      {kind === 'telegram' && (
        <div className="grid gap-4 sm:grid-cols-[10rem_minmax(0,1fr)]">
          <Field label="api_id">
            <Input required inputMode="numeric" pattern="[0-9]+" autoComplete="off" value={f.api_id} onChange={(e) => setF({ ...f, api_id: e.target.value })} />
          </Field>
          <Field label="api_hash">
            <Input required type="password" autoComplete="off" value={f.api_hash} onChange={(e) => setF({ ...f, api_hash: e.target.value })} />
          </Field>
        </div>
      )}
      <Field label={t('bot_token')} help={t('like_the_key_of_your_home')}>
        <Input required type="password" autoComplete="off" value={f.token} onChange={(e) => setF({ ...f, token: e.target.value })} />
      </Field>
    </FormDialog>
  )
}

/** The account that joins the calls signs in like on a new phone: number, code, and password if there is one. */
function SignIn({ b, again }: { b: BotAccount; again: () => unknown }) {
  const s = useStation()
  const { run } = useAction()
  const need = b.state.need || 'phone'
  const [v, setV] = useState('')
  const [sent, setSent] = useState('')
  const waiting = need === 'wait' || sent === need
  const step = need === 'wait' ? sent || 'phone' : need
  return (
    <form
      className="grid max-w-xl gap-4 px-5 pb-5"
      onSubmit={(e) => {
        e.preventDefault()
        setSent(need)
        void run('login', () => api.post(`${s.base}/bots/${b.id}/login`, { [step]: v }).then(again)).finally(() => {
          setV('')
          setTimeout(() => setSent(''), 6000)
        })
      }}
    >
      <div className="grid gap-1">
        <h3 className="font-semibold">{t('now_the_account_that_joins_the_calls')}</h3>
        <p className="text-sm text-muted">{t('better_a_second_account')}</p>
      </div>
      {b.state.error && !waiting && <p className="text-sm font-semibold text-lamp">{b.state.error}</p>}
      <Field
        label={step === 'code' ? t('code_received_on_telegram') : step === 'password' ? t('password_of_the_account') : t('phone_number')}
        help={step === 'code' ? undefined : step === 'password' ? t('we_never_store_it') : t('with_the_country_code')}
      >
        <Input key={step} required disabled={waiting} type={step === 'password' ? 'password' : step === 'phone' ? 'tel' : 'text'} inputMode={step === 'code' ? 'numeric' : undefined} autoComplete="off" value={v} onChange={(e) => setV(e.target.value)} />
      </Field>
      <Button type="submit" variant="primary" disabled={waiting} className="justify-self-start">
        {waiting ? t('one_moment') : step === 'phone' ? t('send_me_the_code') : t('sign_in')}
      </Button>
    </form>
  )
}

function CallForm({ c, b, onClose, again }: { c: Partial<BotCall>; b: BotAccount; onClose: () => void; again: () => unknown }) {
  const s = useStation()
  const [f, setF] = useState(c)
  const places = b.state.places
  const known = places.some((p) => p.id === f.place)
  return (
    <FormDialog
      open
      title={c.id ? t('edit_name', { name: c.title }) : t('add_a_call')}
      onClose={onClose}
      onSubmit={async () => {
        if (!f.place) throw new Error(t('choose_where_to_play'))
        if (c.id) await api.put(`${s.base}/calls/${c.id}`, f)
        else await api.post(s.base + '/calls', f)
        await again()
        onClose()
      }}
    >
      <Field label={b.kind === 'telegram' ? t('group_or_channel') : t('voice_channel')} help={b.kind === 'telegram' ? t('or_write_play_in_the_group') : t('or_use_play_in_a_voice_channel')}>
        <Select value={f.place ?? ''} onChange={(e) => setF({ ...f, place: e.target.value, title: places.find((p) => p.id === e.target.value)?.title ?? '' })}>
          <option value="">{t('choose')}</option>
          {f.place && !known && <option value={f.place}>{f.title || f.place}</option>}
          {places.map((p) => (
            <option key={p.id} value={p.id}>
              {p.title}
            </option>
          ))}
        </Select>
      </Field>
      {b.kind === 'telegram' && (
        <>
          <Switch label={t('show_the_video_too')} checked={!!f.video} onChange={(video) => setF({ ...f, video })} />
          {f.video && (
            <Field label={t('quality')}>
              <Select value={f.quality} onChange={(e) => setF({ ...f, quality: e.target.value })}>
                {['2160', '1440', '1080', '720', '480', '360'].map((q) => (
                  <option key={q} value={q}>
                    {q}p
                  </option>
                ))}
              </Select>
            </Field>
          )}
          <Field label={t('sound')} help={`${SOUNDS[f.sound || 'best'].help()} ${t('telegram_decides_how_its_app_plays_it')}`}>
            <Select value={f.sound || 'best'} onChange={(e) => setF({ ...f, sound: e.target.value as BotCall['sound'] })}>
              {(Object.keys(SOUNDS) as (keyof typeof SOUNDS)[]).map((k) => (
                <option key={k} value={k}>
                  {SOUNDS[k].name()}, {SOUNDS[k].kbps} kbit/s
                </option>
              ))}
            </Select>
          </Field>
          {f.video && <Frames value={f.frames} onChange={(frames) => setF({ ...f, frames })} />}
          {f.video && Number(f.quality) > 1080 && <p className="text-note text-muted">{t('this_quality_wants_a_strong_processor')}</p>}
        </>
      )}
      <Field label={t('volume')} className="max-w-40">
        <NumberInput min={1} max={200} unit="%" value={f.volume} onValue={(volume) => setF({ ...f, volume: volume ?? 100 })} />
      </Field>
    </FormDialog>
  )
}
