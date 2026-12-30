import { Link2, MicOff, Video, RefreshCw, Share, UserPlus, Volume2, X } from 'lucide-react'
import type { Camera } from '@/lib/camera'
import { useEffect, useReducer, useRef } from 'react'
import { t } from '@/lib/i18n'
import { Room, guestsSupported } from '@/lib/guests'
import type { Guest } from '@/lib/guests'
import type { Mixer } from '@/lib/mixer'
import { Meter } from './console'
import { Button, Checkbox, CopyText, IconButton, Notice, Panel, confirm, cx, toast } from '.'

const state = (g: Guest) =>
  g.state === 'failed' ? t('the_two_networks_dont_meet') : g.state === 'connecting' ? t('connecting') : g.on ? t('listeners_hear_them') : t('they_hear_the_show_listeners_dont')

/** People who join the live show from a link: the host decides who the listeners hear. */
export function Guests({ url, link, creds, mixer, m, camera }: { camera: () => Camera; url: string; link: string; creds?: () => { user: string; password: string }; mixer: () => Mixer; m: Mixer | null }) {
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
  return (
    <Panel
      title={t('guests')}
      actions={
        on && (
          <Button small icon={<X className="size-4" />} onClick={() => ref.current?.close()}>
            {t('close_to_guests')}
          </Button>
        )
      }
    >
      {r?.state === 'error' && (
        <Notice tone="lamp">{r.error}</Notice>
      )}
      {!on ? (
        <div className="grid justify-items-start gap-4">
          <p className="max-w-[68ch] text-sm text-muted">{t('send_a_link_and_talk_together', { n: 6 })}</p>
          <Button variant="primary" busy={r?.state === 'connecting'} icon={<UserPlus className="size-4" />} onClick={() => open()}>
            {t('invite_a_guest')}
          </Button>
        </div>
      ) : (
        <div className="grid gap-5">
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
          <Checkbox
            checked={!!m?.talk}
            onChange={(v) =>
              void mixer()
                .setTalk(v)
                .catch((e) => toast(e.message, 'error'))
            }
            label={t('talk_to_guests_with_the_microphone_closed')}
          />
          {!r!.guests.length && <p className="text-sm text-muted">{t('nobody_has_come_in_yet')}</p>}
          <ul className="grid gap-3 xl:grid-cols-2">
            {r!.guests.map((g) => (
              <li key={g.id} className={cx('grid gap-3 rounded-panel border-2 p-4', g.on ? 'border-[#c9281e]' : 'border-line')}>
                <div className="flex items-start justify-between gap-3">
                  <div className="min-w-0">
                    <p className="flex items-center gap-2 font-bold">
                      <span className="truncate">{g.name}</span>
                      {g.camera && <Video className="size-4 shrink-0" aria-label={t('has_the_camera_on')} />}
                    </p>
                    <p className={cx('text-note', g.state === 'failed' ? 'text-lamp' : 'text-muted')}>{state(g)}</p>
                  </div>
                  <IconButton label={t('remove_name', { name: g.name })} onClick={() => ref.current?.remove(g.id)}>
                    <X className="size-4" />
                  </IconButton>
                </div>
                <Meter get={() => m?.guestLevel(g.id) ?? 0} label={t('level_of_name', { name: g.name })} />
                <label className="flex items-center gap-3 text-muted">
                  <Volume2 className="size-4 shrink-0" />
                  <input type="range" aria-label={t('volume_of_name', { name: g.name })} min={0} max={2} step={0.01} value={g.vol} onChange={(e) => ref.current?.setGuest(g.id, { vol: Number(e.target.value) })} className="w-full accent-(--c-brand)" />
                </label>
                <button
                  type="button"
                  aria-pressed={g.on}
                  disabled={g.state !== 'in'}
                  onClick={() => {
                    ref.current?.setGuest(g.id, { on: !g.on })
                    camera().air(g.id, !g.on)
                  }}
                  className={cx('flex min-h-12 items-center justify-center gap-2 rounded-panel font-bold transition disabled:opacity-50', g.on ? 'bg-[#c9281e] text-white' : 'bg-sunken hover:bg-brand-soft')}
                >
                  {g.on && <MicOff className="size-4.5" />}
                  {g.on ? t('take_off_air') : t('put_on_air')}
                </button>
              </li>
            ))}
          </ul>
        </div>
      )}
    </Panel>
  )
}
