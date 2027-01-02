import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Headphones, LoaderCircle, Pause, Play, SlidersHorizontal, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { plural, t } from '@/lib/i18n'
import { api, qs } from '@/lib/api'
import { glide } from '@/lib/ease'
import { dec, hour, hourMark, instant, songLabel, wall } from '@/lib/format'
import { preview, usePreview } from '@/lib/player'
import { useStation } from '@/lib/station'
import type { FixedJoint, Joint, JointSide } from '@/lib/types'
import { Button, Choice, Empty, ErrorBox, Field, FormDialog, IconButton, Input, LinkButton, Loading, Notice, Page, Panel, Select, Switch, Tag, cx, toast, useAction } from '@/ui'
import { ScheduleTabs } from './calendar'

interface Try {
  out: number
  in: number
  long: number
  always: boolean
}
const AROUND = 10

/** The end of one track and the beginning of the other, where they meet. */
function Two({ j, v }: { j: Joint; v: Try }) {
  const s = useStation()
  const wave = (id: number) => ({ queryKey: [s.id, 'wave', id], queryFn: () => api.get<number[]>(`${s.base}/media/${id}/waveform`), staleTime: Infinity, retry: false })
  const a = useQuery(wave(j.from.media_id)).data
  const b = useQuery(wave(j.to.media_id)).data
  const wide = v.long + 2 * AROUND
  const bars = (d: number[] | undefined, x: JointSide, start: number, on: (at: number) => boolean, top: number) => {
    if (!d?.length) return null
    const peak = Math.max(1, ...d)
    const step = wide / 120
    return Array.from({ length: 120 }, (_, i) => {
      const at = start + i * step
      if (at < 0 || at >= x.length) return null
      const k = Math.floor((at / x.length) * d.length)
      const h = Math.max(1, (Math.max(...d.slice(k, Math.max(k + 1, Math.floor(((at + step) / x.length) * d.length)))) / peak) * 36)
      return <rect key={i} x={i * 2} y={top + (40 - h) / 2} width={1.3} height={h} fill={on(at) ? 'var(--c-brand)' : 'var(--c-line)'} />
    })
  }
  const x = (sec: number) => (sec / wide) * 240
  return (
    <svg viewBox="0 0 240 84" role="img" aria-label={t('they_play_together_for', { n: dec(v.long) })} className="w-full rounded-ctl bg-sunken">
      <rect x={x(AROUND)} width={Math.max(0.6, x(v.long))} y={0} height={84} fill="var(--c-amber)" fillOpacity={0.25} />
      {bars(a, j.from, v.out - v.long - AROUND, (at) => at < v.out, 1)}
      {bars(b, j.to, v.in - AROUND, (at) => at >= v.in, 43)}
    </svg>
  )
}

/** How two tracks go together, moved by hand and heard before it is kept. */
function Fix({ j, id, sound, onClose, onDone }: { j: Joint; id?: number; sound: (j: Joint, v?: Try) => string; onClose: () => void; onDone: (v: Try | null, l: FixedJoint[]) => void }) {
  const s = useStation()
  const on = usePreview()
  const [v, setV] = useState<Try>({ out: j.from.out, in: j.to.in, long: j.long, always: false })
  const set = (o: Partial<Try>) => setV((x) => ({ ...x, ...o }))
  const src = sound(j, v)
  const first = Math.max(0, Math.min(j.from.length - 60, j.from.out - 30))
  const last = Math.min(j.to.length - 2, Math.max(60, j.to.in + 30))
  const slide = (k: 'out' | 'in' | 'long', min: number, max: number, step: number) => (
    <input type="range" min={min} max={max} step={step} value={v[k]} onChange={(e) => set({ [k]: Number(e.target.value) })} className="w-full accent-(--c-brand)" />
  )
  const close = () => {
    if (on.track?.src === src) preview.stop()
    onClose()
  }
  return (
    <FormDialog
      open
      onClose={close}
      title={t('how_they_go_together')}
      size="lg"
      extra={
        id ? (
          <Button
            onClick={async () => {
              try {
                onDone(null, await api.del<FixedJoint[]>(`${s.base}/joints/fixed/${id}`))
                toast(t('back_to_the_automatic_choice'))
                close()
              } catch (e: any) {
                toast(e.message, 'error')
              }
            }}
          >
            {t('back_to_automatic')}
          </Button>
        ) : undefined
      }
      onSubmit={async () => {
        onDone(v, await api.post<FixedJoint[]>(s.base + '/joints/fixed', { from_id: j.from.media_id, to_id: j.to.media_id, ...v }))
        toast(t('saved'))
      }}
    >
      <div className="grid gap-5">
        <p className="text-sm">
          <strong>{songLabel(j.from)}</strong> → <strong>{songLabel(j.to)}</strong>
        </p>
        <Two j={j} v={v} />
        <Field label={t('how_long_together')} help={v.long ? t('n_s', { n: dec(v.long) }) : t('one_after_the_other')}>
          {slide('long', 0, 15, 0.5)}
        </Field>
        <Field label={t('the_first_one_ends')} help={j.from.length - v.out < 0.05 ? t('at_the_very_end') : t('n_s_before_the_end', { n: dec(j.from.length - v.out) })}>
          {slide('out', first, j.from.length, 0.1)}
        </Field>
        <Field label={t('the_second_one_starts')} help={v.in < 0.05 ? t('from_the_very_beginning') : t('n_s_after_the_beginning', { n: dec(v.in) })}>
          {slide('in', 0, last, 0.1)}
        </Field>
        <Button className="justify-self-start" icon={on.track?.src === src && on.waiting ? <LoaderCircle className="size-4 animate-spin" /> : on.is(src) ? <Pause className="size-4" /> : <Headphones className="size-4" />} onClick={() => preview.toggle({ src, title: `${j.from.title} → ${j.to.title}`, onFail: () => why(src) })}>
          {t(on.is(src) && !on.waiting ? 'pause' : 'listen_to_how_it_sounds')}
        </Button>
        {j.how !== 'beat' && s.can('media') ? (
          <Choice
            value={v.always ? 'always' : 'pair'}
            onChange={(x) => set({ always: x === 'always' })}
            options={[
              { value: 'pair', label: t('only_when_these_two_meet'), help: t('only_when_these_two_meet_help') },
              { value: 'always', label: t('every_time_for_both'), help: t('every_time_for_both_help') },
            ]}
          />
        ) : (
          <p className="text-note text-muted">{t('only_when_these_two_meet_help')}</p>
        )}
      </div>
    </FormDialog>
  )
}

/** The player only knows that there is no sound: the server knows why. */
const why = (src: string) => void api.get(src.replace(/^\/api/, '')).catch((e: any) => toast(e.message, 'error'))

export function TransitionsPage() {
  const s = useStation()
  const qc = useQueryClient()
  const on = usePreview()
  const { run, busy } = useAction()
  const tz = s.overview?.station.timezone
  const can = s.can('playlists')
  const today = wall(new Date(), tz).slice(0, 10)
  const after = (n: number) => new Date(Date.parse(today + 'T12:00:00Z') + n * 86_400_000).toISOString().slice(0, 10)
  const [day, setDay] = useState('')
  const [at, setAt] = useState(8)
  const [hours, setHours] = useState(1)
  const [jingles, setJingles] = useState(false)
  const [fix, setFix] = useState<Joint | null>(null)
  const date = day || after(1)
  const ask = tz ? { from: instant(`${date}T${String(at).padStart(2, '0')}:00`, tz).toISOString(), minutes: hours * 60, jingles } : null
  const key = [s.id, 'joints', ask]
  const q = useQuery({ queryKey: key, enabled: !!ask, staleTime: 10 * 60_000, retry: false, queryFn: () => api.get<Joint[]>(`${s.base}/joints${qs(ask!)}`) })
  const fixed = useQuery({ queryKey: [s.id, 'joints-fixed'], queryFn: () => api.get<FixedJoint[]>(s.base + '/joints/fixed') }).data ?? []
  const l = q.data ?? []
  // What was fixed goes into the address, or the browser would play again what it has already heard.
  const sound = (j: Joint, v?: Try) =>
    `/api${s.base}/joints/sound${qs({ from: j.from.media_id, to: j.to.media_id, from_jingle: j.from.jingle, to_jingle: j.to.jingle, ...(v ? { out: v.out.toFixed(2), in: v.in.toFixed(2), long: v.long.toFixed(2), always: v.always } : { mix: j.how === 'beat', as: `${j.from.out}-${j.to.in}-${j.long}` }) })}`
  const here = useRef(true)
  useEffect(() => {
    here.current = true
    return () => void (here.current = false)
  }, [])
  const play = (i: number, all: boolean) => {
    const j = l[i]
    const src = sound(j)
    const next = all && l[i + 1]
    preview.toggle({ src, title: `${j.from.title} → ${j.to.title}`, onFail: () => why(src), onEnd: next ? () => here.current && play(i + 1, true) : undefined })
    if (next) void fetch(sound(next)).catch(() => {}) // made while this one plays: no wait in between
    document.getElementById('j' + i)?.scrollIntoView({ block: 'nearest', behavior: glide() })
  }
  const now = l.findIndex((j) => on.track?.src === sound(j))
  const how = (j: Joint) => (j.how === 'apart' || !j.long ? t('one_after_the_other') : t(j.how === 'beat' ? 'on_the_beat_n_s' : j.how === 'hand' ? 'as_you_want_it_n_s' : j.how === 'smart' ? 'smart_crossfade_up_to_n_s' : 'crossfade_n_s', { n: dec(j.long) }))
  const done = (j: Joint, v: Try | null, list: FixedJoint[]) => {
    qc.setQueryData([s.id, 'joints-fixed'], list)
    if (!v) return void qc.invalidateQueries({ queryKey: [s.id, 'joints'] })
    // The day is not worked out again: it would be another one, and people are in the middle of this.
    qc.setQueryData<Joint[]>(key, (old) => old?.map((x) => (x.from.media_id === j.from.media_id && x.to.media_id === j.to.media_id ? { ...x, from: { ...x.from, out: v.out }, to: { ...x.to, in: v.in }, long: v.long, how: v.always ? 'usual' : 'hand', fixed: !v.always } : x)))
  }
  const idOf = (j: Joint) => fixed.find((x) => x.from_id === j.from.media_id && x.to_id === j.to.media_id)?.id
  return (
    <Page title={t('schedule')} intro={t('hear_how_the_tracks_of_tomorrow_meet')}>
      <ScheduleTabs />
      <Panel>
        <div className="flex flex-wrap items-end gap-3">
          <Field label={t('day')}>
            <Input type="date" min={today} max={after(13)} value={date} onChange={(e) => setDay(e.target.value)} />
          </Field>
          <Field label={t('from')}>
            <Select value={at} onChange={(e) => setAt(Number(e.target.value))}>
              {Array.from({ length: 24 }, (_, h) => (
                <option key={h} value={h}>
                  {hourMark(h)}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('how_long_to_rehearse')}>
            <Select value={hours} onChange={(e) => setHours(Number(e.target.value))}>
              {[1, 2, 4].map((h) => (
                <option key={h} value={h}>
                  {plural(h, 'n_hours')}
                </option>
              ))}
            </Select>
          </Field>
          <Switch checked={jingles} onChange={setJingles} label={t('with_the_jingles_too')} />
        </div>
        <p className="mt-3 max-w-[80ch] text-note text-muted">{t('it_is_a_forecast')}</p>
      </Panel>
      {q.error ? <ErrorBox error={q.error} retry={q.refetch} /> : null}
      {q.isFetching && !q.data && <Loading />}
      {q.data && !l.length && (
        <Panel>
          <Empty icon={<Headphones />} title={t('no_track_meets_another')}>
            {t('no_track_meets_another_help')}
          </Empty>
        </Panel>
      )}
      {!!l.length && (
        <>
          {l.every((j) => j.how === 'apart') && (
            <Notice
              action={
                <LinkButton small to={s.link('audio')}>
                  {t('open_the_audio_page')}
                </LinkButton>
              }
            >
              {t('crossfades_are_off')}
            </Notice>
          )}
          <Panel
            title={plural(l.length, 'n_joints')}
            actions={
              can && (
                <>
                  <span className="text-note text-muted">{plural(Math.max(1, Math.round(l.reduce((a, j) => a + 16 + j.long, 0) / 60)), 'about_n_minutes_of_listening')}</span>
                  <Button variant="primary" icon={now >= 0 && on.playing ? <Pause className="size-4" /> : <Headphones className="size-4" />} onClick={() => play(now >= 0 ? now : 0, true)}>
                    {t(now >= 0 && on.playing ? 'pause' : now >= 0 ? 'go_on_listening' : 'listen_to_them_all')}
                  </Button>
                </>
              )
            }
            flush
          >
            <ol>
              {l.map((j, i) => {
                const src = sound(j)
                const wait = on.track?.src === src && on.waiting
                return (
                  <li key={i} id={'j' + i} aria-current={i === now || undefined} className={cx('flex flex-wrap items-center gap-x-3 gap-y-1.5 border-b border-line/60 px-3 py-2.5 last:border-0 sm:px-5', i === now && 'bg-brand-soft/60')}>
                    {can && (
                      <IconButton label={t(wait ? 'getting_it_ready' : on.is(src) ? 'pause_name' : 'listen_to_name', { name: `${j.from.title} → ${j.to.title}` })} onClick={() => play(i, true)}>
                        {wait ? <LoaderCircle className="size-4 animate-spin" /> : on.is(src) ? <Pause className="size-4" /> : <Play className="size-4" />}
                      </IconButton>
                    )}
                    <span className="num w-16 text-note text-muted">{hour(j.at, tz)}</span>
                    <p className="min-w-0 flex-1 basis-60 text-sm">
                      <span className="block truncate font-semibold">{songLabel(j.from)}</span>
                      <span className="block truncate font-semibold">→ {songLabel(j.to)}</span>
                    </p>
                    {j.times > 1 && <span className="text-note text-muted">{plural(j.times, 'they_meet_n_times')}</span>}
                    <Tag tone={j.fixed ? 'brand' : 'neutral'}>{how(j)}</Tag>
                    {can && (
                      <Button small icon={<SlidersHorizontal className="size-3.5" />} aria-label={t('fix_name', { name: `${j.from.title} → ${j.to.title}` })} onClick={() => setFix(j)}>
                        {t('fix_it')}
                      </Button>
                    )}
                  </li>
                )
              })}
            </ol>
          </Panel>
        </>
      )}
      {!!fixed.length && (
        <Panel title={t('the_joints_you_fixed')} flush>
          <ul>
            {fixed.map((x) => (
              <li key={x.id} className="flex flex-wrap items-center gap-3 border-b border-line/60 px-5 py-2.5 last:border-0">
                <p className="min-w-0 flex-1 basis-60 text-sm">
                  <span className="block truncate font-semibold">{songLabel({ title: x.from_title, artist: x.from_artist })}</span>
                  <span className="block truncate font-semibold">→ {songLabel({ title: x.to_title, artist: x.to_artist })}</span>
                </p>
                <Tag tone="brand">{x.long ? t('as_you_want_it_n_s', { n: dec(x.long) }) : t('one_after_the_other')}</Tag>
                {can && (
                  <IconButton
                    label={t('back_to_automatic_name', { name: `${x.from_title} → ${x.to_title}` })}
                    disabled={busy === 'free'}
                    onClick={() =>
                      void run('free', async () => {
                        qc.setQueryData([s.id, 'joints-fixed'], await api.del<FixedJoint[]>(`${s.base}/joints/fixed/${x.id}`))
                        void qc.invalidateQueries({ queryKey: [s.id, 'joints'] })
                      }, t('back_to_the_automatic_choice'))
                    }
                  >
                    <Trash2 className="size-4" />
                  </IconButton>
                )}
              </li>
            ))}
          </ul>
        </Panel>
      )}
      {fix && <Fix j={fix} id={idOf(fix)} sound={sound} onClose={() => setFix(null)} onDone={(v, list) => done(fix, v, list)} />}
    </Page>
  )
}
