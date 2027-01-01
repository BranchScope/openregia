import { useQuery, useQueryClient } from '@tanstack/react-query'
import { AudioWaveform, Check, Play, ScanSearch, Upload } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { clock, int, listed, span } from '@/lib/format'
import { inside, plural, t } from '@/lib/i18n'
import { preview } from '@/lib/player'
import { useStation } from '@/lib/station'
import type { Media } from '@/lib/types'
import { AUDIO, uploadFile } from '@/lib/upload'
import { Button, Dialog, FilePick, Meter, Tag, btn, confirm, toast, useAction } from '.'
import { mediaTitle } from './song-picker'

export type Kind = 'broken' | 'short' | 'damaged' | 'one_side' | 'clipped' | 'fake' | 'opposite' | 'silence' | 'abrupt'
interface Fault {
  kind: Kind
  at: number
  to: number
  value: number
}
export interface Ray {
  faults: Fault[] | null
  as_is: boolean
  codec: string
  kbps: number
  lossless: boolean
}
export interface Rayed {
  xray: Ray | null
  play: [number, number] | null
}

export const FAULTS: Record<Kind, string> = {
  broken: t('fault_broken'),
  short: t('fault_short'),
  damaged: t('fault_damaged'),
  one_side: t('fault_one_side'),
  clipped: t('fault_clipped'),
  fake: t('fault_fake'),
  opposite: t('fault_opposite'),
  silence: t('fault_silence'),
  abrupt: t('fault_abrupt'),
}
const replace: Kind[] = ['broken', 'short', 'damaged', 'one_side', 'opposite']

const NAMES: Record<string, string> = { mp3: 'MP3', aac: 'AAC', vorbis: 'Vorbis', opus: 'Opus', flac: 'FLAC', alac: 'ALAC', wmav2: 'WMA' }
export const saved = (x: { codec: string; kbps: number; lossless: boolean }) => {
  const name = NAMES[x.codec] ?? x.codec.replace(/^pcm_.*/, 'WAV')
  return x.lossless || !x.kbps ? name : `${name} ${x.kbps} kbit/s`
}

function explain(f: Fault, x: Ray): string {
  const time = clock(f.at)
  switch (f.kind) {
    case 'broken':
      return t('fault_broken_text')
    case 'clipped':
      return t('fault_clipped_text')
    case 'opposite':
      return t('fault_opposite_text')
    case 'short':
      return t('fault_short_text', { length: clock(f.value), time })
    case 'damaged':
      return plural(f.value, 'fault_damaged_text', { time })
    case 'one_side':
      if (f.at > 0) return t(f.value === 1 ? 'fault_left_is_silent_from' : 'fault_right_is_silent_from', { time })
      return t(f.value === 1 ? 'fault_left_is_silent' : 'fault_right_is_silent')
    case 'fake':
      return t('fault_fake_text', { kind: saved(x), kbps: int(f.value) })
    case 'silence':
      return t('fault_silence_text', { length: span(f.to - f.at), time })
    case 'abrupt':
      return t('fault_abrupt_text', { time })
  }
}

/** What is wrong in a file, why it matters and what can be done. */
export function Faults({ m, xray, play, onMend }: Rayed & { m: Media; xray: Ray; onMend: (m: Media) => void }) {
  const s = useStation()
  const { run, busy } = useAction()
  const mend = (kind: Kind) => run(kind, () => api.post<{ media: Media }>(`${s.base}/media/${m.id}/mend`, { kind }).then((r) => onMend(r.media)), t('put_right_on_air'))
  const hear = (at: number) => preview.toggle({ src: `/api${s.base}/media/${m.id}/audio#t=${Math.max(0, Math.floor(at - 4))}`, title: mediaTitle(m) })
  const silences = xray.faults?.filter((f) => f.kind === 'silence') ?? []
  return (
    <ul className="grid gap-3">
      {xray.faults?.map((f) => (
        <li key={f.kind + f.at} className="grid justify-items-start gap-1.5">
          <Tag tone={replace.includes(f.kind) ? 'lamp' : 'amber'}>{FAULTS[f.kind]}</Tag>
          <p className="max-w-[75ch] text-sm leading-relaxed">{explain(f, xray)}</p>
          <div className="flex flex-wrap gap-2 empty:hidden">
            {f.at > 0 && f.kind !== 'broken' && (
              <Button small icon={<Play className="size-3.5" />} onClick={() => hear(f.at)}>
                {t('listen_to_the_point', { time: clock(Math.max(0, f.at - 4)) })}
              </Button>
            )}
            {f === silences[0] && play && s.can('media') && (
              <Button small icon={<Check className="size-3.5" />} busy={busy === 'silence'} onClick={() => void mend('silence')}>
                {t('play_only_from_to', { from: clock(play[0]), to: clock(play[1]) })}
              </Button>
            )}
            {f.kind === 'abrupt' && m.fade_out == null && s.can('media') && (
              <Button small icon={<Check className="size-3.5" />} busy={busy === 'abrupt'} onClick={() => void mend('abrupt')}>
                {t('make_it_fade_out')}
              </Button>
            )}
          </div>
        </li>
      ))}
    </ul>
  )
}

/** Puts another copy, chosen on this device, in the place of a track. */
export function ReplaceFile({ m, xray, onDone }: { m: Media; xray: Ray | null; onDone: () => void }) {
  const s = useStation()
  const [open, setOpen] = useState(false)
  const [sent, setSent] = useState<number | null>(null)
  const [wrong, setWrong] = useState('')
  const long = xray?.faults?.find((f) => f.kind === 'short')?.value || m.length
  const put = async (file: File) => {
    setWrong('')
    setSent(0)
    try {
      const fresh = (await uploadFile(file, s.base + '/media/upload', { dir: m.path.includes('/') ? m.path.slice(0, m.path.lastIndexOf('/')) : '' }, setSent)).media as Media
      const same = fresh.id === m.id // the server says so, in its own words
      const found = same ? null : await api.post<Rayed>(`${s.base}/media/${fresh.id}/xray`).catch(() => null)
      const doubts = [
        !same && long > 0 && Math.abs(fresh.length - long) > Math.max(5, long * 0.03) && t('the_new_copy_lasts_differently', { new: clock(fresh.length), old: clock(long) }),
        !!found?.xray?.faults?.length && t('the_new_copy_has_faults_too', { what: listed(found.xray.faults.map((f) => inside(FAULTS[f.kind]))) }),
      ].filter(Boolean)
      if (doubts.length && !(await confirm({ title: t('replace_the_file'), body: doubts.join(' '), action: t('use_it_anyway') }))) {
        await api.post(s.base + '/media/batch', { do: 'delete', ids: [fresh.id] })
        toast(t('the_new_copy_was_not_used'))
      } else {
        const r = await api.post<{ failed: string[] | null }>(`${s.base}/media/${m.id}/replace`, { with: fresh.id })
        if (r.failed?.length) toast(r.failed.join('\n'), 'error')
        else toast(t('the_file_has_been_replaced'))
        onDone()
      }
      setOpen(false)
    } catch (e: any) {
      setWrong(e.message)
    } finally {
      setSent(null)
    }
  }
  return (
    <>
      <Button small icon={<Upload className="size-3.5" />} onClick={() => setOpen(true)}>
        {t('replace_the_file')}
      </Button>
      {open && (
        <Dialog open onClose={() => sent == null && setOpen(false)} title={t('replace_the_file')}>
          <div className="grid justify-items-start gap-4">
            <p className="text-sm font-semibold wrap-anywhere">
              {mediaTitle(m)} <span className="font-normal text-muted">{m.artist}</span>
            </p>
            <p className="text-sm leading-relaxed">{t('replace_explained')}</p>
            {sent == null ? (
              <FilePick className={btn('primary')} accept={AUDIO} onFiles={(f) => void put(f[0])}>
                <Upload className="size-4" />
                {t('choose_the_better_copy')}
              </FilePick>
            ) : (
              <div className="grid w-full gap-2" role="status">
                <p className="text-sm text-muted">{sent < 1 ? t('uploading') : t('checking_the_new_copy')}</p>
                <Meter progress value={sent} max={1} label={t('uploading')} />
              </div>
            )}
            {wrong && (
              <p role="alert" className="text-sm font-medium text-lamp">
                {wrong}
              </p>
            )}
          </div>
        </Dialog>
      )}
    </>
  )
}

/** The X-ray in the details of a track. */
export function XraySection({ m, onMend, onReplaced }: { m: Media; onMend: (m: Media) => void; onReplaced: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const key = [s.id, 'media', 'xray', 'one', m.id]
  const q = useQuery({ queryKey: key, queryFn: () => api.get<Rayed>(`${s.base}/media/${m.id}/xray`), enabled: s.can('media') })
  if (!q.data) return null
  const { xray, play } = q.data
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'media'] })
  const look = (
    <Button small icon={<ScanSearch className="size-3.5" />} busy={busy === 'look'} onClick={() => void run('look', () => api.post<Rayed>(`${s.base}/media/${m.id}/xray`).then((r) => (qc.setQueryData(key, r), again())))}>
      {t('check_this_file')}
    </Button>
  )
  return (
    <section className="grid justify-items-start gap-3 border-t border-line pt-4">
      <h3 className="flex items-center gap-2 text-sm font-semibold">
        <AudioWaveform className="size-4 text-muted" />
        {t('xray_of_this_file')}
        {xray && xray.codec && <span className="num font-normal text-muted">{saved(xray)}</span>}
      </h3>
      {!xray ? (
        <>
          <p className="text-sm text-muted">{t('xray_not_taken_yet')}</p>
          {look}
        </>
      ) : !xray.faults?.length ? (
        <p className="text-sm text-muted">{t('nothing_wrong_in_this_file')}</p>
      ) : (
        <>
          <Faults
            m={m}
            xray={xray}
            play={play}
            onMend={(x) => {
              onMend(x)
              void again()
            }}
          />
          <div className="flex flex-wrap gap-2">
            <ReplaceFile m={m} xray={xray} onDone={onReplaced} />
            <Button small busy={busy === 'leave'} onClick={() => void run('leave', () => api.post(s.base + '/media/xray/leave', { ids: [m.id], as_is: !xray.as_is }).then(again))}>
              {xray.as_is ? t('show_it_again') : t('leave_it_as_it_is')}
            </Button>
          </div>
        </>
      )}
    </section>
  )
}
