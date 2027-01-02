import { AppWindow } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { listen } from '@/lib/events'
import { bytes, clock, dec, int, songLabel } from '@/lib/format'
import { plural, rich, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { Transmission } from '@/lib/types'
import { Button, Dialog, Loading, Meter, Notice, Table, Tag, cx, useNarrow } from '.'

type Levels = { left: number; right: number; loudness: number; full: number }

const FORMATS: Record<string, string> = { mp3: 'MP3', aac: 'AAC', aacplus: 'AAC+', ogg: 'Ogg Vorbis', vorbis: 'Ogg Vorbis', opus: 'Opus', flac: 'FLAC', alac: 'ALAC', wav: 'WAV', wmav2: 'WMA' }
const format = (f: string) => FORMATS[f] ?? f.toUpperCase()
const kbps = (n: number) => `${int(n)} kbit/s`
const flow = (n: number) => (n >= 1000 ? `${dec(n / 1000)} Mbps` : kbps(n))
const khz = (n: number) => `${dec(n / 1000)} kHz`
const db = (n: number) => `${n > 0 ? '+' : ''}${dec(n)} dB`

/** Opens the data of the broadcast over the page. On a computer it can also stay in a window of its own. */
export function TransmissionDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const s = useStation()
  const narrow = useNarrow()
  return (
    <Dialog
      open={open}
      onClose={onClose}
      size="xl"
      title={t('live_transmission')}
      tools={
        !narrow && (
          <Button
            small
            icon={<AppWindow className="size-4" />}
            onClick={() => {
              window.open(s.link('transmission'), 'openregia-transmission-' + s.id, 'popup,width=900,height=900')
              onClose()
            }}
          >
            {t('open_in_its_own_window')}
          </Button>
        )
      }
    >
      <TransmissionData dense />
    </Dialog>
  )
}

export function TransmissionPage() {
  const s = useStation()
  const name = s.overview?.station.name ?? ''
  useEffect(() => {
    document.title = [t('live_transmission'), name].filter(Boolean).join(' – ')
  }, [name])
  return (
    <main className="mx-auto grid min-h-dvh max-w-5xl content-start gap-5 bg-surface p-5 sm:p-6">
      <h1 className="wide text-xl font-extrabold">{[t('live_transmission'), name].filter(Boolean).join(' – ')}</h1>
      <TransmissionData />
    </main>
  )
}

/** Dense: over the page, where everything has to be seen without scrolling. */
function TransmissionData({ dense }: { dense?: boolean }) {
  const s = useStation()
  const [d, setD] = useState<Transmission>()
  const levels = useRef<((l: Levels) => void) | undefined>(undefined)
  const [cut, setCut] = useState(false)
  useEffect(() => {
    let full = -1
    return listen(s.base + '/transmission', {
      state: setD,
      levels: (l: Levels) => {
        levels.current?.(l)
        if (full >= 0 && l.full - full > 20) setCut(true)
        full = l.full
      },
    })
  }, [s.base])
  if (!d) return <Loading />
  const words = (
    <>
      <Path d={d} levels={levels} />
      {cut && <Notice tone="amber">{t('the_sound_reaches_its_maximum')}</Notice>}
      <Verdict d={d} />
    </>
  )
  if (dense)
    return (
      <div data-dense className="grid gap-4 short:gap-2.5">
        {words}
        <div className="grid gap-x-8 gap-y-4 lg:grid-cols-[minmax(0,1fr)_16rem]">
          <AudioOut d={d} />
          <ServerLoad d={d} />
        </div>
        <VideoOut d={d} />
      </div>
    )
  return (
    <div className="grid gap-7">
      {words}
      <AudioOut d={d} />
      <VideoOut d={d} />
      <ServerLoad d={d} />
    </div>
  )
}

/** The way of the sound: the file, what the station does to it, what goes out. */
function Path({ d, levels }: { d: Transmission; levels: { current?: (l: Levels) => void } }) {
  const { source: x, station: st } = d
  const f = x.file
  const out = d.audio.filter((a) => a.online)
  const best = out.find((a) => a.kind === 'mount') ?? out[0]
  const total = out.reduce((n, a) => n + (a.kind === 'relay' ? 0 : a.out), 0) + d.hls.out
  return (
    <section className="grid rounded-panel bg-rail text-rail-ink sm:grid-cols-[1fr_1.15fr_1fr]">
      <Stage title={x.kind === 'live' ? t('live_shows') : x.kind === 'jingle' ? t('jingle') : t('track')} head={x.kind === 'live' ? (x.live?.name ?? '') : f ? [format(f.codec), kbps(f.kbps)].join(', ') : x.kind ? '…' : '–'}>
        {!!(x.title || x.artist) && <p className="narrow truncate">{songLabel(x)}</p>}
        {x.live && <Row k={t('received')} v={kbps(x.live.kbps)} />}
        {f && <Row k={t('sound')} v={[khz(f.rate), f.lossless && f.bits ? `${f.bits} bit` : '', f.channels === 1 ? t('mono') : f.channels === 2 ? t('stereo') : `${f.channels} ch`].filter(Boolean).join(', ')} />}
        {x.loudness != null && <Row k={t('perceived_volume')} v={`${dec(x.loudness)} LUFS`} />}
        {x.peak != null && <Row k={t('highest_peak')} v={db(x.peak)} />}
      </Stage>
      <Stage title={t('station')} head={<Loudness levels={levels} on={d.running} />}>
        <Row k={t('sound')} v={`${khz(st.rate)}, 16 bit, ${t('stereo')}`} />
        <Row k={t('volume')} v={x.gain ? db(x.gain) : t('unchanged')} />
        <Row k={t('processing')} v={processing(st.processing)} />
        <Row k={t('crossfade')} v={st.crossfade ? `${dec(st.crossfade)} s` : t('none')} />
      </Stage>
      <Stage title={t('goes_out')} head={best ? [format(best.format), best.format === 'flac' ? '' : kbps(best.bitrate)].filter(Boolean).join(', ') : '–'}>
        <Row k={t('addresses')} v={int(out.length)} />
        <Row k={t('listeners')} v={int(d.audio.reduce((n, a) => n + a.listeners, 0) + d.hls.listeners)} />
        <Row k={t('to_the_listeners')} v={flow(total)} />
        {d.since && <Row k={t('on_air')} v={clock((Date.now() - +new Date(d.since)) / 1000)} />}
      </Stage>
    </section>
  )
}
const Stage = ({ title, head, children }: { title: string; head: ReactNode; children: ReactNode }) => (
  <div className="grid min-w-0 content-start gap-2 border-rail-line p-5 in-data-dense:gap-1 in-data-dense:px-4 in-data-dense:py-3 short:in-data-dense:py-2 not-last:border-b sm:not-last:border-r sm:not-last:border-b-0">
    <h2 className="text-note text-rail-muted">{title}</h2>
    <div className="wide min-h-8 truncate text-xl leading-8 font-extrabold">{head}</div>
    <div className="grid gap-1 text-sm in-data-dense:gap-0.5">{children}</div>
  </div>
)
const Row = ({ k, v }: { k: string; v: ReactNode }) => (
  <div className="flex items-baseline justify-between gap-4">
    <span className="text-rail-muted">{k}</span>
    <span className="num text-right font-semibold">{v}</span>
  </div>
)
const processing = (p: string) => ({ none: t('none'), soft: t('light_sound_processing'), radio: t('fm_radio'), voice: t('speech'), ear: t('set_by_ear') })[p] ?? 'Stereo Tool'

/** Moves ten times a second: it is drawn without going through React. */
function Loudness({ levels, on }: { levels: { current?: (l: Levels) => void }; on: boolean }) {
  const bars = [useRef<HTMLSpanElement>(null), useRef<HTMLSpanElement>(null)]
  const text = useRef<HTMLSpanElement>(null)
  useEffect(() => {
    let n = 0
    levels.current = (l) => {
      ;[l.left, l.right].forEach((v, i) => bars[i].current && (bars[i].current.style.transform = `scaleX(${Math.max(0, 1 + v / 48)})`))
      if (text.current && n++ % 5 === 0) text.current.textContent = l.loudness > -60 ? `${dec(l.loudness)} LUFS` : t('silence')
    }
    return () => void (levels.current = undefined)
  }, []) // eslint-disable-line
  return (
    <span className="flex items-center gap-3">
      <span className="grid w-20 shrink-0 gap-1" aria-hidden>
        {bars.map((r, i) => (
          <span key={i} className="block h-2 overflow-hidden rounded-[2px] bg-white/15">
            <span ref={r} className="block h-full origin-left bg-[#56b7bb] transition-transform duration-100 ease-linear" style={{ transform: 'scaleX(0)' }} />
          </span>
        ))}
      </span>
      <span ref={text} className="num truncate">
        {on ? '…' : t('off_station_state')}
      </span>
    </span>
  )
}

/** In words: what changes the sound between the file and whoever listens. */
function Verdict({ d }: { d: Transmission }) {
  const s = useStation()
  const st = d.station
  const audio = (x: ReactNode) => (
    <Link className="font-semibold text-brand-ink hover:underline" to={s.link('audio/sound')}>
      {x}
    </Link>
  )
  if (!d.running) return null
  if (st.processing !== 'none') return <Notice tone="amber">{rich('name_changes_the_sound_of_the_files', { name: processing(st.processing), none: t('no_processing'), a: audio })}</Notice>
  if (st.custom) return <Notice tone="amber">{t('your_own_code_may_change_the_sound')}</Notice>
  return <Notice tone="ok">{d.source.gain ? rich('only_the_volume_changes', { a: audio }) : t('nothing_changes_the_sound')}</Notice>
}

function AudioOut({ d }: { d: Transmission }) {
  const hls = d.audio.filter((a) => a.kind === 'hls')
  const rows = d.audio.filter((a) => a.kind !== 'hls')
  const measured = (a: Transmission['audio'][number]) => (a.kind === 'relay' ? '–' : a.online && a.asleep ? <Tag>{t('it_rests_nobody_listens')}</Tag> : a.online ? kbps(a.kbps) : <Tag tone="lamp">{t('off_station_state')}</Tag>)
  const type = (a: Transmission['audio'][number]) => `${format(a.format)}${a.format === 'flac' ? '' : ` ${a.bitrate}`}, ${khz(a.rate)}`
  return (
    <section className="grid content-start gap-2 in-data-dense:gap-0.5">
      <h2 className="wide font-bold">{t('audio')}</h2>
      <div className="-mx-4 sm:mx-0 in-data-dense:[&_td]:py-1.5 in-data-dense:[&_th]:py-1.5 short:in-data-dense:[&_td]:py-0.5 short:in-data-dense:[&_th]:py-0.5">
        <Table head={[t('address'), t('format'), { label: t('measured'), className: 'text-right' }, { label: t('listeners'), className: 'text-right' }, { label: t('to_the_listeners'), className: 'text-right max-sm:hidden' }]}>
          {rows.map((a) => (
            <tr key={a.kind + a.name}>
              <td className="font-semibold">{a.name}</td>
              <td className="num">{type(a)}</td>
              <td className="num text-right">{measured(a)}</td>
              <td className="num text-right">{int(a.listeners)}</td>
              <td className="num text-right max-sm:hidden">{a.kind === 'relay' ? '–' : flow(a.out)}</td>
            </tr>
          ))}
          {hls.map((a, i) => (
            <tr key={'hls' + a.name}>
              <td className="font-semibold">{t('automatic_quality_name', { name: a.name })}</td>
              <td className="num">{type(a)}</td>
              <td className="num text-right">{measured(a)}</td>
              {/* who listens this way moves from one to the other: they are counted together */}
              <td className="num text-right">{i === 0 && int(d.hls.listeners)}</td>
              <td className="num text-right max-sm:hidden">{i === 0 && flow(d.hls.out)}</td>
            </tr>
          ))}
        </Table>
      </div>
    </section>
  )
}

function VideoOut({ d }: { d: Transmission }) {
  const v = d.video
  return (
    <section className="grid gap-3 in-data-dense:gap-1.5">
      <h2 className="wide font-bold">{t('video')}</h2>
      {v.device && <p className="text-sm">{t('on_the_public_page_the_devices_draw_it', { people: plural(v.watchers, 'n_people') })}</p>}
      {!v.outputs.length && !v.device && <p className="text-sm text-muted">{t('no_video_is_going_out')}</p>}
      {v.outputs.map((o, i) => (
        <div key={i} className="grid gap-3 rounded-ctl border border-line p-4 in-data-dense:gap-x-6 in-data-dense:gap-y-2 in-data-dense:px-4 in-data-dense:py-2.5 short:in-data-dense:py-1.5 lg:in-data-dense:grid-cols-[12rem_minmax(0,1fr)]">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="font-semibold">{o.name || [o.page && t('public_page'), o.calls && t('voice_calls')].filter(Boolean).join(', ')}</span>
            {o.status === 'on_air' ? <Tag tone="ok">{t('on_air')}</Tag> : o.status === 'connecting' ? <Tag>{t('connecting')}</Tag> : <Tag tone="lamp">{t('error')}</Tag>}
          </div>
          <dl className="grid grid-cols-2 gap-x-6 gap-y-3 text-sm sm:grid-cols-4">
            <Cell k={t('picture')} v={`${o.w}×${o.h}, ${o.fps} fps, ${o.codec}`} />
            <Cell k={t('planned')} v={o.sound ? `${int(o.picture)} + ${kbps(o.sound)}` : kbps(o.picture)} />
            <Cell k={t('measured')} v={flow(o.kbps)} />
            {!!o.sounds?.length && <Cell k={t('sound')} v={`${o.sounds.map((n) => int(n)).join(' / ')} kbit/s`} />}
            <Cell k={t('heaviest_second')} v={`${int(o.peak)} KB`} />
            {o.by && <Cell k={t('made_by')} v={o.by} />}
          </dl>
          {(o.error || o.times > 1) && (
            <p className={cx('text-note lg:in-data-dense:col-span-2', o.status === 'on_air' ? 'text-muted' : 'text-lamp')}>
              {[o.status !== 'on_air' && o.error, o.times > 1 && t('reconnected_times', { times: plural(o.times - 1, 'n_times') })].filter(Boolean).join(' ')}
            </p>
          )}
        </div>
      ))}
      {v.late > 0 && <Notice tone="amber">{t('frames_skipped', { n: int(v.late) })}</Notice>}
    </section>
  )
}
const Cell = ({ k, v, bad }: { k: string; v: ReactNode; bad?: boolean }) => (
  <div>
    <dt className="text-note text-muted">{k}</dt>
    <dd className={cx('num font-semibold', bad && 'text-lamp')}>{v}</dd>
  </div>
)

function ServerLoad({ d }: { d: Transmission }) {
  const x = d.server
  return (
    <section className="grid content-start gap-3 in-data-dense:gap-1.5">
      <h2 className="wide font-bold">{t('server')}</h2>
      <div className="grid gap-x-8 gap-y-4 text-sm in-data-dense:gap-y-2 sm:grid-cols-3 lg:in-data-dense:grid-cols-1 in-data-dense:[&>div]:gap-0.5">
        <div className="grid content-start gap-1.5">
          <span className="text-muted">{t('processor')}</span>
          <Meter value={x.cpu} max={100} label={t('processor')} />
          <span className="num font-semibold">{t('percent_percent_of_cores', { percent: dec(x.cpu), cores: plural(x.cores, 'n_cores') })}</span>
        </div>
        <div className="grid content-start gap-1.5">
          <span className="text-muted">{t('memory')}</span>
          <Meter value={x.memory} max={x.total} label={t('memory')} />
          <span className="num font-semibold">{t('used_of_total', { used: bytes(x.memory), total: bytes(x.total) })}</span>
        </div>
        <div className="grid content-start gap-1.5">
          <span className="text-muted">{t('network')}</span>
          <span className="num font-semibold">{t('sent_and_received', { sent: flow((x.out * 8) / 1000), received: flow((x.in * 8) / 1000) })}</span>
        </div>
      </div>
    </section>
  )
}
