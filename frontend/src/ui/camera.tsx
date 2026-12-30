import { Video, VideoOff } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { t } from '@/lib/i18n'
import { cameraSupported, handheld } from '@/lib/camera'
import type { Camera, Side } from '@/lib/camera'
import type { Mixer } from '@/lib/mixer'
import { Button, Field, Panel, Segmented, Select, Tag, useAction } from '.'

const why = (e: any) => new Error(e.name === 'NotAllowedError' ? t('the_browser_isnt_allowed_to_use_the_camera') : e.name === 'NotFoundError' || e.name === 'OverconstrainedError' ? t('i_cant_find_a_camera') : t('the_camera_isnt_available_another_program'))

/** The camera of the host, for the live video. */
export function CameraPanel({ camera, c, m }: { camera: () => Camera; c: Camera | null; m: Mixer | null }) {
  const { busy, run } = useAction()
  const [list, setList] = useState<MediaDeviceInfo[]>([])
  const box = useRef<HTMLDivElement>(null)
  const on = !!c?.on
  useEffect(() => {
    if (on && c && box.current) box.current.replaceChildren(c.canvas)
  }, [on, c])
  if (!cameraSupported()) return null
  const start = (device?: string) =>
    run('on', async () => {
      try {
        await camera().turnOn(device)
      } catch (e) {
        throw why(e)
      }
      setList((await navigator.mediaDevices.enumerateDevices()).filter((d) => d.kind === 'videoinput'))
    })
  const s = c?.server
  const state = m?.state !== 'live' ? t('the_camera_starts_with_the_live_show') : !s ? t('connecting') : !s.video ? t('no_live_video_is_on') : c?.visible ? t('you_are_in_the_video') : t('the_video_shows_the_covers')
  return (
    <Panel
      title={t('camera')}
      actions={
        on && (
          <Button small icon={<VideoOff className="size-4" />} onClick={() => c?.turnOff()}>
            {t('turn_off_the_camera')}
          </Button>
        )
      }
    >
      {!on ? (
        <div className="grid justify-items-start gap-4">
          <p className="max-w-[68ch] text-sm text-muted">{t('camera_intro')}</p>
          <Button variant="primary" busy={!!busy} icon={<Video className="size-4" />} onClick={() => void start()}>
            {t('turn_on_the_camera')}
          </Button>
        </div>
      ) : (
        <div className="grid items-start gap-5 md:grid-cols-[minmax(0,26rem)_minmax(0,1fr)]">
          <div ref={box} role="img" aria-label={t('camera')} className="overflow-hidden rounded-panel bg-black [&>canvas]:block [&>canvas]:h-auto [&>canvas]:w-full" />
          <div className="grid gap-4">
            <p className="flex flex-wrap items-center gap-2 text-sm" aria-live="polite">
              {c?.visible && s?.video && <Tag tone="lamp">{t('on_air')}</Tag>}
              {state}
              {c?.visible && s?.video && !s.found && <span className="w-full text-muted">{t('say_something_to_match_picture_and_voice')}</span>}
            </p>
            <Segmented
              label={t('when_the_camera_is_seen')}
              value={c!.mode}
              onChange={(v) => c?.setMode(v)}
              options={[
                { value: 'voice', label: t('when_somebody_talks') },
                { value: 'always', label: t('always') },
                { value: 'never', label: t('camera_never') },
              ]}
            />
            {list.length > 1 && handheld() ? (
              <Segmented
                label={t('which_camera')}
                value={c!.side}
                onChange={(v: Side) => void start(v)}
                options={[
                  { value: 'user', label: t('camera_front') },
                  { value: 'environment', label: t('camera_back') },
                ]}
              />
            ) : list.length > 1 && (
              <Field label={t('which_camera')}>
                <Select value={c!.device} onChange={(e) => void start(e.target.value)}>
                  {list.map((d, i) => (
                    <option key={d.deviceId} value={d.deviceId}>
                      {d.label || `${t('camera')} ${i + 1}`}
                    </option>
                  ))}
                </Select>
              </Field>
            )}
            {c?.upright && <p className="text-sm">{t('turn_the_phone_on_its_side')}</p>}
            <p className="text-note text-muted">{t('camera_and_guests')}</p>
          </div>
        </div>
      )}
    </Panel>
  )
}
