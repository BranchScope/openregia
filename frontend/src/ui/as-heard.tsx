import { AudioLines, Car, CookingPot, Headphones, Laptop, Play, RotateCcw, Smartphone, Square, Store, Volume1 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { ENOUGH, HeardPlayer, lost } from '@/lib/as-heard'
import type { HeardView, LostId, WayId } from '@/lib/as-heard'
import { t } from '@/lib/i18n'
import { preview } from '@/lib/player'
import { useStation } from '@/lib/station'
import { Button, Notice, Panel, Segmented, cx } from '@/ui'
import { MediaField } from './media-field'

const WAYS: [WayId, string, string, ReactNode][] = [
  ['as_is', t('as_it_is'), t('as_it_is_help'), <AudioLines />],
  ['phone', t('the_speaker_of_a_phone'), t('the_speaker_of_a_phone_help'), <Smartphone />],
  ['laptop', t('a_laptop'), t('a_laptop_help'), <Laptop />],
  ['kitchen', t('a_kitchen_radio'), t('a_kitchen_radio_help'), <CookingPot />],
  ['car', t('a_car_on_the_highway'), t('a_car_on_the_highway_help'), <Car />],
  ['buds', t('cheap_earbuds'), t('cheap_earbuds_help'), <Headphones />],
  ['shop', t('the_ceiling_of_a_shop'), t('the_ceiling_of_a_shop_help'), <Store />],
  ['mono', t('in_mono'), t('in_mono_help'), <Volume1 />],
]
const SAYS: Record<LostId, (n: number) => string> = {
  mono_voice: (n) => t('in_mono_the_voice_goes_down', { n }),
  mono_gone: () => t('in_mono_the_voice_goes_away'),
  mono_bass: (n) => t('in_mono_the_bass_goes_down', { n }),
  mono_fine: () => t('in_mono_nothing_is_lost'),
  phone_bass: (n) => t('the_bass_is_not_on_a_phone', { n }),
  phone_gone: (n) => t('on_a_phone_almost_nothing_is_left', { n }),
  phone_fine: () => t('on_a_phone_nearly_all_is_heard'),
  car_lost: (n) => t('in_a_car_the_road_covers_it', { n }),
  car_fine: () => t('in_a_car_it_stays_above_the_road'),
  buds_harsh: (n) => t('in_cheap_earbuds_it_scratches', { n }),
  buds_fine: () => t('in_cheap_earbuds_it_does_not_scratch'),
}
const WHY: Partial<Record<LostId, string>> = { mono_voice: t('why_mono_takes_it_away'), mono_gone: t('why_mono_takes_it_away'), phone_gone: t('what_to_do_for_a_phone'), car_lost: t('what_to_do_for_a_car') }
const DOT = { ok: 'bg-ok', neutral: 'bg-muted', amber: 'bg-amber', lamp: 'bg-lamp' }

/** The station or a track, as it comes out of what people listen with, and what is lost on the way. quiet: something else of the page is playing. */
export function AsHeard({ quiet, onPlay }: { quiet: boolean; onPlay: () => void }) {
  const s = useStation()
  const [what, setWhat] = useState<'air' | 'track'>('air')
  const [media, setMedia] = useState<number | null>(null)
  const [way, setWay] = useState<WayId>('phone')
  const [view, setView] = useState<HeardView>({ on: 'off', measured: null })
  const player = useRef<HeardPlayer>(null)
  const stop = () => {
    player.current?.stop()
    player.current = null
  }
  useEffect(() => stop, [])
  useEffect(() => void (quiet && stop()), [quiet])
  const on = view.on === 'starting' || view.on === 'playing'
  const live = s.overview?.nowplaying.listen_url ?? ''
  const src = what === 'track' ? (media ? `/api${s.base}/media/${media}/audio` : '') : s.overview?.status.running ? (live.startsWith('http') ? new URL(live).pathname : live) : ''
  const play = () => {
    stop()
    onPlay()
    preview.stop()
    player.current = new HeardPlayer(src, what === 'track', way, setView)
  }
  useEffect(() => stop(), [src]) // eslint-disable-line -- another sound starts with its own measure
  const m = view.measured
  const left = Math.ceil(ENOUGH - (m?.seconds ?? 0))
  const found = m && left <= 0 ? lost(m) : []
  return (
    <Panel title={t('how_it_sounds_to_them')}>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-5">
        <p className="max-w-[72ch] text-sm text-muted">{t('how_it_sounds_to_them_intro')}</p>
        <div className="flex flex-wrap items-end gap-x-5 gap-y-3">
          <Segmented
            label={t('what_to_listen_to')}
            value={what}
            onChange={setWhat}
            options={[
              { value: 'air', label: t('what_is_on_air_now') },
              { value: 'track', label: t('a_track') },
            ]}
          />
          {what === 'track' && <MediaField label={t('track')} value={media} onChange={setMedia} />}
          <Button variant={on ? undefined : 'primary'} disabled={!src} busy={view.on === 'starting'} icon={on ? <Square className="size-4" /> : <Play className="size-4" />} onClick={() => (on ? stop() : play())}>
            {on ? t('stop') : t('listen')}
          </Button>
        </div>
        {what === 'air' && !src && <p className="text-sm text-muted">{t('the_station_is_off_choose_a_track')}</p>}
        {view.on === 'failed' && <Notice tone="amber">{t('this_sound_cannot_be_played_here')}</Notice>}
        <div role="group" aria-label={t('where_it_is_heard')} className="grid grid-cols-1 gap-2 sm:grid-cols-2 xl:grid-cols-4">
          {WAYS.map(([id, label, help, icon]) => (
            <button
              key={id}
              type="button"
              aria-pressed={way === id}
              onClick={() => {
                setWay(id)
                player.current?.change(id)
              }}
              className={cx('flex items-start gap-3 rounded-ctl border p-3 text-left transition [&>svg]:mt-0.5 [&>svg]:size-5 [&>svg]:shrink-0', way === id ? 'border-brand bg-brand-soft/50' : 'border-line hover:bg-sunken/60')}
            >
              {icon}
              <span className="grid gap-0.5">
                <span className="text-sm font-semibold">{label}</span>
                <span className="text-note leading-snug text-muted">{help}</span>
              </span>
            </button>
          ))}
        </div>
        <div className="grid gap-3 rounded-ctl bg-sunken/50 p-4">
          <h3 className="text-sm font-bold">{t('what_is_lost')}</h3>
          {found.length ? (
            <>
              <ul className="grid gap-2.5">
                {found.map((x) => (
                  <li key={x.id} className="flex items-start gap-2.5 text-sm">
                    <span className={cx('mt-1.5 size-2.5 shrink-0 rounded-full', DOT[x.tone])} />
                    <span className="grid gap-0.5">
                      <span className={cx(x.tone !== 'ok' && x.tone !== 'neutral' && 'font-semibold')}>{SAYS[x.id](x.n)}</span>
                      {WHY[x.id] && <span className="text-note text-muted">{WHY[x.id]}</span>}
                    </span>
                  </li>
                ))}
              </ul>
              <div className="flex flex-wrap items-center gap-3 text-note text-muted">
                {t('measured_on_n_seconds', { n: Math.floor(m!.seconds) })}
                {on && (
                  <Button small icon={<RotateCcw className="size-4" />} onClick={play}>
                    {t('measure_again')}
                  </Button>
                )}
              </div>
            </>
          ) : (
            <p className="text-sm text-muted">{on && m ? t('listen_n_seconds_more', { n: left }) : t('it_is_measured_while_you_listen', { n: ENOUGH })}</p>
          )}
        </div>
        <p className="max-w-[72ch] text-note text-muted">{t('how_it_sounds_limits')}</p>
      </div>
    </Panel>
  )
}
