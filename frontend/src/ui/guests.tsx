import { ArrowDown, ArrowUp, Ban, Link2, Mic, MicOff, Phone, PhoneOff, Radio, RefreshCw, Share, UserPlus, Video, VideoOff, Volume2, X } from 'lucide-react'
import type { Camera } from '@/lib/camera'
import { useEffect, useReducer } from 'react'
import type { ReactNode } from 'react'
import { inside, t } from '@/lib/i18n'
import { describe, obey } from '@/lib/beside'
import type { Beside } from '@/lib/beside'
import { Room, guestsSupported } from '@/lib/guests'
import type { Call, Guest } from '@/lib/guests'
import type { Mixer, Pad } from '@/lib/mixer'
import { listed } from '@/lib/format'
import { Shot } from './camera'
import { Meter } from './console'
import { BesidePanel } from './beside'
import { nameOfUse } from './said'
import { Button, Checkbox, CopyText, IconButton, Notice, Panel, Tag, confirm, cx, toast } from '.'

const state = (g: Guest) =>
  g.beside && g.state === 'in' ? t('sits_beside_you') : g.state === 'failed' ? t('the_two_networks_dont_meet') : g.state === 'connecting' ? t('connecting') : g.on ? t('listeners_hear_them') : g.phone ? t('on_the_phone_waiting') : t('they_hear_the_show_listeners_dont')

/** The buttons with the jingles there are: the panel that draws them says it. */
export const known: { pads: Pad[] } = { pads: [] }

const letters = (name: string) =>
  name
    .split(/\s+/)
    .slice(0, 2)
    .map((x) => x[0] ?? '')
    .join('')
    .toUpperCase()

/** One person in the call: what their camera shows, and what the host can do with them. */
function Person({ name, note, stream, phone, on, wrong, tools, children }: { name: string; note: string; phone?: boolean; stream?: MediaStream; on: boolean; wrong?: boolean; tools?: ReactNode; children: ReactNode }) {
  return (
    <li className={cx('grid content-start overflow-hidden rounded-panel border-2', on ? 'border-[#c9281e]' : 'border-line')}>
      <div className="relative aspect-video bg-[#1c2a2e] text-white">
        {stream ? <Shot stream={stream} /> : <span className="grid size-full place-items-center text-3xl font-extrabold opacity-60">{phone ? <Phone className="size-10" aria-hidden /> : letters(name)}</span>}
        {on && (
          <span className="absolute top-2 left-2">
            <Tag tone="lamp">{t('on_air')}</Tag>
          </span>
        )}
      </div>
      <div className="grid gap-3 p-4">
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0">
            <p className="truncate font-bold">{name}</p>
            <p className={cx('text-note', wrong ? 'text-lamp' : 'text-muted')}>{note}</p>
          </div>
          {tools && <div className="flex shrink-0">{tools}</div>}
        </div>
        {children}
      </div>
    </li>
  )
}

const Big = ({ on, disabled, onClick, icon, children }: { on: boolean; disabled?: boolean; onClick: () => void; icon: ReactNode; children: ReactNode }) => (
  <button type="button" aria-pressed={on} disabled={disabled} onClick={onClick} className={cx('flex min-h-12 items-center justify-center gap-2 rounded-panel px-3 font-bold transition disabled:opacity-50', on ? 'bg-[#c9281e] text-white' : 'bg-sunken hover:bg-brand-soft')}>
    {icon}
    {children}
  </button>
)

/** The call with the people who join the live show from a link: the host decides who the listeners hear and see. */
export function Guests({ url, link, creds, mixer, m, live, far, golive, room, beside, sit, camera, c, mic, phone }: { phone?: () => void; room: { current: Room | null }; beside: Beside | null; sit: () => void; live: boolean; far: Beside | null; golive: () => void; camera: () => Camera; c: Camera | null; mic: (on: boolean) => void; url: string; link: string; creds?: () => { user: string; password: string }; mixer: () => Mixer; m: Mixer | null }) {
  const [, draw] = useReducer((n: number) => n + 1, 0)
  const ref = room
  useEffect(() => () => (ref.current?.close(), void (ref.current = null)), [])
  useEffect(() => ref.current?.tell(), [m?.state])
  useEffect(() => ref.current?.say(120)) // whatever changed here changes there too
  useEffect(() => {
    const id = setInterval(() => ref.current?.say(), 5000) // the clocks of two computers drift apart
    return () => clearInterval(id)
  }, [])
  const r: Call | null = far ?? ref.current
  const near = ref.current
  const make = () => {
    if (!ref.current) {
      ref.current = new Room(mixer(), url, creds)
      ref.current.onchange = draw
      ref.current.oncamera = (g, video) => {
        camera().face(g.id, g.name, video)
        camera().air(g.id, g.on)
      }
      ref.current.describe = () => describe(mixer(), ref.current!, known.pads)
      ref.current.onask = (id, what) => {
        obey(mixer(), ref.current!, id, what, golive)
        for (const g of ref.current!.guests) camera().air(g.id, g.on)
      }
    }
    return ref.current
  }
  const open = (renew = false) => make().invite(renew)
  const directed = (!!m?.booth?.directors.length || !!m?.booth?.next) && !far
  useEffect(() => void (directed && guestsSupported() && make().listen()), [directed])
  if (!guestsSupported()) return null
  const on = far ? !!far.token : (near?.state === 'open' && !near.quiet) || !!near?.guests.length
  const address = r?.token ? `${link}#${r.token}` : ''
  const people = r?.guests ?? []
  const ready = people.filter((g) => g.state === 'in')
  const heard = people.filter((g) => g.on).length + (m?.micOn ? 1 : 0)
  const air = (g: Guest, v: boolean) => {
    r?.setGuest(g.id, { on: v })
    if (!far) camera().air(g.id, v)
  }
  const move = (id: string, by: number) => {
    r?.move(id, by)
    if (!far) camera().order(ref.current?.guests.map((g) => g.id) ?? [])
  }
  /** Who is filmed can be kept out of the video, and still be heard. */
  const seen = (id: string, filmed: boolean) => (
    <Button small disabled={!filmed} aria-pressed={filmed && !c?.out(id)} icon={filmed && !c?.out(id) ? <Video className="size-4" /> : <VideoOff className="size-4" />} onClick={() => camera().keep(id, !!c?.out(id))}>
      {!filmed ? t('their_camera_is_off') : c?.out(id) ? t('not_in_the_video') : t('in_the_video')}
    </Button>
  )
  return (
    <>
    <BesidePanel b={beside} sit={sit} room={near} offer={(v) => make().offer(v)} live={live} />
    <Panel
      title={t('the_call_with_your_guests')}
      actions={
        <>
        {phone && !far && (
          <Button small icon={<Phone className="size-4" />} onClick={phone}>
            {t('phone_line')} ({inside(t('beta'))})
          </Button>
        )}
        {on ? (
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-sm text-muted">{t('people_in_the_call', { n: people.length + 1, air: heard })}</span>
            {!far && (
              <Button small icon={<X className="size-4" />} onClick={() => (ref.current?.close(), directed && ref.current?.listen())}>
                {t('close_to_guests')}
              </Button>
            )}
          </div>
        ) : (
          <Button small variant="primary" busy={near?.state === 'connecting' && !near.quiet} icon={<UserPlus className="size-4" />} onClick={() => open()}>
            {t('invite_a_guest')}
          </Button>
        )}
        </>
      }
    >
      {!far && near?.state === 'error' && !near.quiet && <Notice tone="lamp">{near.error}</Notice>}
      <div className="grid gap-5">
        {!on ? (
          <ol className="grid max-w-[68ch] list-decimal gap-1.5 pl-5 text-sm text-muted">
            <li>{t('call_step_invite', { n: 6 })}</li>
            <li>{t('call_step_air')}</li>
            <li>{t('call_step_camera')}</li>
          </ol>
        ) : (
          <div className="grid gap-1.5">
            <p className="flex items-center gap-2 text-sm font-semibold">
              <Link2 className="size-4" />
              {t('send_this_link_to_your_guests')}
            </p>
            <div className="flex flex-wrap items-center gap-2">
              <CopyText text={address} label={t('copy_the_invitation')} />
              {!!navigator.share && (
                <Button small icon={<Share className="size-4" />} onClick={() => void navigator.share({ url: address }).catch(() => undefined)}>
                  {t('share')}
                </Button>
              )}
              {!far && <Button
                small
                icon={<RefreshCw className="size-4" />}
                onClick={async () => {
                  if (await confirm({ title: t('make_a_new_link'), body: t('the_link_you_sent_stops_working'), action: t('make_a_new_link') })) open(true)
                }}
              >
                {t('make_a_new_link')}
              </Button>}
            </div>
          </div>
        )}
        {on && (
          <>
            {!far && near?.phone && (
              <div className="flex flex-wrap items-center gap-x-6 gap-y-2">
                <p className={cx('flex items-center gap-2 text-sm font-semibold', !near.phone.works && 'text-lamp')}>
                  <Phone className="size-4" />
                  {t(near.phone.works ? 'who_calls_number_ends_up_here' : 'the_number_is_not_working', { number: near.phone.number })}
                </p>
                <Checkbox checked={near.answers} onChange={(v) => near.answer(v)} label={t('answer_the_phone')} />
              </div>
            )}
            <div className="flex flex-wrap items-center gap-x-6 gap-y-3">
              <Checkbox
                checked={!!m?.talk}
                onChange={(v) =>
                  void mixer()
                    .setTalk(v)
                    .catch((e) => toast(e.message, 'error'))
                }
                label={t('talk_to_guests_with_the_microphone_closed')}
              />
              {!far && (
                <Checkbox
                  checked={!!m?.share.on}
                  onChange={(v) => {
                    void mixer()
                      .share.set(v)
                      .catch(() => toast(t('this_browser_cannot_balance'), 'error'))
                      .then(draw)
                    draw()
                  }}
                  label={
                    <>
                      {t('microphones_that_balance_themselves')}
                      <span className="block text-note font-normal text-muted">{t('who_talks_stays_clear')}</span>
                    </>
                  }
                />
              )}
              {ready.length > 1 && (
                <Button small icon={<Radio className="size-4" />} onClick={() => ready.forEach((g) => air(g, !ready.every((x) => x.on)))}>
                  {ready.every((g) => g.on) ? t('take_everybody_off_air') : t('put_everybody_on_air')}
                </Button>
              )}
            </div>
            <ul className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
              <Person name={t('you')} note={m?.micOn ? t('listeners_hear_you') : m?.talk ? t('only_the_guests_hear_you') : t('your_microphone_is_closed')} stream={c?.everybody.find((f) => !f.id)?.stream} on={!!m?.micOn && live}>
                <Meter get={() => m?.level('mic') ?? 0} label={t('microphone_level')} />
                <div className="flex flex-wrap gap-2">{c?.on ? seen('', true) : null}</div>
                <Big on={!!m?.micOn} onClick={() => mic(!m?.micOn)} icon={m?.micOn ? <MicOff className="size-4.5" /> : <Mic className="size-4.5" />}>
                  {m?.micOn ? t('close_the_microphone') : t('open_the_microphone')}
                </Big>
              </Person>
              {people.map((g, i) => (
                <Person
                  key={g.id}
                  name={g.name}
                  note={state(g)}
                  wrong={g.state === 'failed'}
                  phone={g.phone}
                  stream={g.camera ? r?.video(g.id) : undefined}
                  on={g.on && live}
                  tools={
                    <>
                      {people.length > 1 && (
                        <>
                          <IconButton label={t('move_name_before', { name: g.name })} disabled={!i} onClick={() => move(g.id, -1)}>
                            <ArrowUp className="size-4" />
                          </IconButton>
                          <IconButton label={t('move_name_after', { name: g.name })} disabled={i === people.length - 1} onClick={() => move(g.id, 1)}>
                            <ArrowDown className="size-4" />
                          </IconButton>
                        </>
                      )}
                      {!far && g.known && (
                        <IconButton
                          label={t('block_this_number')}
                          onClick={async () => {
                            if (await confirm({ title: t('block_name', { name: g.name }), body: t('block_number_explained'), action: t('block_this_number') })) near?.block(g.id)
                          }}
                        >
                          <Ban className="size-4" />
                        </IconButton>
                      )}
                      <IconButton label={g.phone ? t('hang_up') : t('remove_name', { name: g.name })} onClick={() => r?.remove(g.id)}>
                        {g.phone ? <PhoneOff className="size-4" /> : <X className="size-4" />}
                      </IconButton>
                    </>
                  }
                >
                  {g.said && (g.said.waiting || g.said.no.length > 0) && <p className="rounded-ctl bg-amber-soft px-3 py-2 text-note">{g.said.waiting ? t('ask_them_by_voice') : t('said_no_to', { uses: listed(g.said.no.map(nameOfUse)) })}</p>}
                  <Meter get={() => r?.loud(g.id) ?? 0} label={t('level_of_name', { name: g.name })} />
                  <label className="flex items-center gap-3 text-muted">
                    <Volume2 className="size-4 shrink-0" />
                    <input type="range" aria-label={t('volume_of_name', { name: g.name })} min={0} max={2} step={0.01} value={g.vol} onChange={(e) => r?.setGuest(g.id, { vol: Number(e.target.value) })} className="w-full accent-(--c-brand)" />
                  </label>
                  {!far && !g.phone && <div className="flex flex-wrap gap-2">{seen(g.id, g.camera)}</div>}
                  <Big on={g.on} disabled={g.state !== 'in'} onClick={() => air(g, !g.on)} icon={g.on ? <MicOff className="size-4.5" /> : <Mic className="size-4.5" />}>
                    {g.on ? t('take_off_air') : t('put_on_air')}
                  </Big>
                </Person>
              ))}
              {!people.length && <li className="grid min-h-40 place-items-center rounded-panel border-2 border-dashed border-line p-6 text-center text-sm text-muted">{t('nobody_has_come_in_yet')}</li>}
            </ul>
          </>
        )}
      </div>
    </Panel>
    </>
  )
}
