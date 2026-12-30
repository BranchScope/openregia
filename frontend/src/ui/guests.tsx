import { ArrowDown, ArrowUp, Link2, Mic, MicOff, Radio, RefreshCw, Share, UserPlus, Video, VideoOff, Volume2, X } from 'lucide-react'
import type { Camera } from '@/lib/camera'
import { useEffect, useReducer, useRef } from 'react'
import type { ReactNode } from 'react'
import { t } from '@/lib/i18n'
import { Room, guestsSupported } from '@/lib/guests'
import type { Guest } from '@/lib/guests'
import type { Mixer } from '@/lib/mixer'
import { Shot } from './camera'
import { Meter } from './console'
import { Button, Checkbox, CopyText, IconButton, Notice, Panel, Tag, confirm, cx, toast } from '.'

const state = (g: Guest) =>
  g.state === 'failed' ? t('the_two_networks_dont_meet') : g.state === 'connecting' ? t('connecting') : g.on ? t('listeners_hear_them') : t('they_hear_the_show_listeners_dont')

const letters = (name: string) =>
  name
    .split(/\s+/)
    .slice(0, 2)
    .map((x) => x[0] ?? '')
    .join('')
    .toUpperCase()

/** One person in the call: what their camera shows, and what the host can do with them. */
function Person({ name, note, stream, on, wrong, tools, children }: { name: string; note: string; stream?: MediaStream; on: boolean; wrong?: boolean; tools?: ReactNode; children: ReactNode }) {
  return (
    <li className={cx('grid content-start overflow-hidden rounded-panel border-2', on ? 'border-[#c9281e]' : 'border-line')}>
      <div className="relative aspect-video bg-[#1c2a2e] text-white">
        {stream ? <Shot stream={stream} /> : <span className="grid size-full place-items-center text-3xl font-extrabold opacity-60">{letters(name)}</span>}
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
export function Guests({ url, link, creds, mixer, m, camera, c, mic }: { camera: () => Camera; c: Camera | null; mic: (on: boolean) => void; url: string; link: string; creds?: () => { user: string; password: string }; mixer: () => Mixer; m: Mixer | null }) {
  const [, draw] = useReducer((n: number) => n + 1, 0)
  const ref = useRef<Room | null>(null)
  useEffect(() => () => (ref.current?.close(), void (ref.current = null)), [])
  useEffect(() => ref.current?.tell(), [m?.state])
  const r = ref.current
  const open = (renew = false) => {
    if (!ref.current) {
      ref.current = new Room(mixer(), url, creds)
      ref.current.onchange = draw
      ref.current.oncamera = (g, video) => {
        camera().face(g.id, g.name, video)
        camera().air(g.id, g.on)
      }
    }
    ref.current.open(renew)
  }
  if (!guestsSupported()) return null
  const on = r?.state === 'open' || !!r?.guests.length
  const address = r?.token ? `${link}#${r.token}` : ''
  const people = r?.guests ?? []
  const ready = people.filter((g) => g.state === 'in')
  const heard = people.filter((g) => g.on).length + (m?.micOn ? 1 : 0)
  const air = (g: Guest, v: boolean) => {
    ref.current?.setGuest(g.id, { on: v })
    camera().air(g.id, v)
  }
  const move = (id: string, by: number) => {
    ref.current?.move(id, by)
    camera().order(ref.current?.guests.map((g) => g.id) ?? [])
  }
  /** Who is filmed can be kept out of the video, and still be heard. */
  const seen = (id: string, filmed: boolean) => (
    <Button small disabled={!filmed} aria-pressed={filmed && !c?.out(id)} icon={filmed && !c?.out(id) ? <Video className="size-4" /> : <VideoOff className="size-4" />} onClick={() => camera().keep(id, !!c?.out(id))}>
      {!filmed ? t('their_camera_is_off') : c?.out(id) ? t('not_in_the_video') : t('in_the_video')}
    </Button>
  )
  return (
    <Panel
      title={t('the_call_with_your_guests')}
      actions={
        on ? (
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-sm text-muted">{t('people_in_the_call', { n: people.length + 1, air: heard })}</span>
            <Button small icon={<X className="size-4" />} onClick={() => ref.current?.close()}>
              {t('close_to_guests')}
            </Button>
          </div>
        ) : (
          <Button small variant="primary" busy={r?.state === 'connecting'} icon={<UserPlus className="size-4" />} onClick={() => open()}>
            {t('invite_a_guest')}
          </Button>
        )
      }
    >
      {r?.state === 'error' && <Notice tone="lamp">{r.error}</Notice>}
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
              <Button
                small
                icon={<RefreshCw className="size-4" />}
                onClick={async () => {
                  if (await confirm({ title: t('make_a_new_link'), body: t('the_link_you_sent_stops_working'), action: t('make_a_new_link') })) open(true)
                }}
              >
                {t('make_a_new_link')}
              </Button>
            </div>
          </div>
        )}
        {on && (
          <>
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
              {ready.length > 1 && (
                <Button small icon={<Radio className="size-4" />} onClick={() => ready.forEach((g) => air(g, !ready.every((x) => x.on)))}>
                  {ready.every((g) => g.on) ? t('take_everybody_off_air') : t('put_everybody_on_air')}
                </Button>
              )}
            </div>
            <ul className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
              <Person name={t('you')} note={m?.micOn ? t('listeners_hear_you') : m?.talk ? t('only_the_guests_hear_you') : t('your_microphone_is_closed')} stream={c?.everybody.find((f) => !f.id)?.stream} on={!!m?.micOn && m.state === 'live'}>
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
                  stream={g.camera ? ref.current?.video(g.id) : undefined}
                  on={g.on && m?.state === 'live'}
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
                      <IconButton label={t('remove_name', { name: g.name })} onClick={() => ref.current?.remove(g.id)}>
                        <X className="size-4" />
                      </IconButton>
                    </>
                  }
                >
                  <Meter get={() => m?.guestLevel(g.id) ?? 0} label={t('level_of_name', { name: g.name })} />
                  <label className="flex items-center gap-3 text-muted">
                    <Volume2 className="size-4 shrink-0" />
                    <input type="range" aria-label={t('volume_of_name', { name: g.name })} min={0} max={2} step={0.01} value={g.vol} onChange={(e) => ref.current?.setGuest(g.id, { vol: Number(e.target.value) })} className="w-full accent-(--c-brand)" />
                  </label>
                  <div className="flex flex-wrap gap-2">{seen(g.id, g.camera)}</div>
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
  )
}
