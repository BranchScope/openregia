import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, Sparkles, Trash2, Volume2 } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import type { RefObject } from 'react'
import { lang, rich, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { bytes } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Announcement, NaturalVoices, Pronunciation, Station, Voice } from '@/lib/types'
import { Button, Field, FormDialog, IconButton, Input, Meter, Notice, Select, Switch, btn, toast } from '.'
import { BotsOff } from './bots'
import { Cost } from './cost'

interface Voices {
  on: boolean
  voices: Voice[]
  natural: NaturalVoices
}
export const useVoices = () => {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'voices'], refetchInterval: (q) => (q.state.data?.natural.progress != null ? 1500 : 15_000), queryFn: () => api.get<Voices>(s.base + '/voices') })
}

/** The people behind the natural voices, best known by how they speak. */
const PEOPLE = [
  ['F3', () => t('woman_announcer')],
  ['F1', () => t('woman_calm')],
  ['F2', () => t('woman_bright')],
  ['F4', () => t('woman_crisp')],
  ['F5', () => t('woman_kind')],
  ['M3', () => t('man_firm')],
  ['M1', () => t('man_lively')],
  ['M2', () => t('man_deep')],
  ['M4', () => t('man_soft')],
  ['M5', () => t('man_warm')],
] as const
/** The key of a natural voice says everything about it: language, person, way of reading, and whether it takes its time. */
export const naturalOf = (key = '') => {
  const m = /^st3-(\w\w)-(\w\d)(?:-(calm|lively))?(-care)?$/.exec(key)
  return m && { lang: m[1], who: m[2], tone: m[3] ?? '', care: !!m[4] }
}
const keyOf = (x: { lang: string; who: string; tone?: string; care?: boolean }) => ['st3', x.lang, x.who, x.tone, x.care && 'care'].filter(Boolean).join('-')
export const voiceName = (key: string, list: Voice[] = []) => {
  const n = naturalOf(key)
  return n ? PEOPLE.find(([k]) => k === n.who)?.[1]() : list.find((v) => v.key === key)?.name
}

const base = (code: string) => code.split('-')[0]
const language = (code: string) => {
  const name = new Intl.DisplayNames([lang], { type: 'language' }).of(code) ?? code
  return name[0].toUpperCase() + name.slice(1)
}
const country = (code: string) => {
  const c = code.split('-')[1]
  return c ? new Intl.DisplayNames([lang], { type: 'region' }).of(c) : ''
}
const inLanguage = (d: Voices, l: string) => (d.natural.fits && d.natural.langs.includes(l) ? keyOf({ lang: l, who: 'F3' }) : (d.voices.find((v) => base(v.lang) === l)?.key ?? (d.natural.langs.includes(l) ? keyOf({ lang: l, who: 'F3' }) : '')))
/** The voice to begin with: one that speaks the language of the control panel. */
export const firstVoice = (d?: Voices) => (d ? inLanguage(d, lang.slice(0, 2)) || inLanguage(d, 'en') : '')

/** The language, one of its voices, and how it reads. hear is what the two ways of reading are compared with. */
export function VoicePick({ value, onChange, hear }: { value?: string; onChange: (key: string) => void; hear?: object }) {
  const s = useStation()
  const d = useVoices().data
  const [teach, setTeach] = useState(false)
  const list = d?.voices ?? []
  const natural = d?.natural
  const langs = useMemo(() => [...new Set([...(natural?.langs ?? []), ...list.map((v) => base(v.lang))])].map((c) => [c, language(c)] as const).sort((a, b) => a[1].localeCompare(b[1])), [list.length, natural?.langs.length]) // eslint-disable-line
  if (!d || !natural) return null
  const n = naturalOf(value)
  const cur = list.find((v) => v.key === value)
  const l = n?.lang ?? (cur ? base(cur.lang) : '')
  const simple = list.filter((v) => base(v.lang) === l)
  const places = new Set(simple.map((v) => v.lang)).size > 1
  return (
    <div className="grid gap-3">
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('language')}>
          <Select value={l} onChange={(e) => onChange(n && natural.langs.includes(e.target.value) ? keyOf({ ...n, lang: e.target.value }) : inLanguage(d, e.target.value))}>
            {langs.map(([c, name]) => (
              <option key={c} value={c}>
                {name}
              </option>
            ))}
          </Select>
        </Field>
        <Field label={t('voice')} help={cur && !cur.ready ? t('the_first_time_it_downloads_size', { size: bytes(cur.size) }) : n && !natural.ready && natural.progress == null ? t('natural_voices_download_once', { size: bytes(natural.size) }) : undefined}>
          <Select
            value={n ? keyOf({ lang: n.lang, who: n.who }) : value}
            onChange={(e) => {
              const next = naturalOf(e.target.value)
              onChange(next && n ? keyOf({ ...n, who: next.who }) : e.target.value)
            }}
          >
            {natural.langs.includes(l) && (
              <optgroup label={t('natural_voices')}>
                {PEOPLE.map(([k, name]) => (
                  <option key={k} value={keyOf({ lang: l, who: k })}>
                    {name()}
                  </option>
                ))}
              </optgroup>
            )}
            {!!simple.length && (
              <optgroup label={t('simple_voices')}>
                {simple.map((v) => (
                  <option key={v.key} value={v.key}>
                    {v.name + (places ? ` (${country(v.lang)})` : '')}
                  </option>
                ))}
              </optgroup>
            )}
          </Select>
        </Field>
        {n && (
          <Field label={t('how_it_reads')}>
            <Select value={n.tone} onChange={(e) => onChange(keyOf({ ...n, tone: e.target.value }))}>
              <option value="calm">{t('reads_calmly')}</option>
              <option value="">{t('reads_normally')}</option>
              <option value="lively">{t('reads_with_energy')}</option>
            </Select>
          </Field>
        )}
      </div>
      {n && (
        <div className="flex flex-wrap items-center gap-x-6 gap-y-2">
          <div className="min-w-64 flex-1">
            <Switch checked={n.care} onChange={(care) => onChange(keyOf({ ...n, care }))} label={t('read_with_care')} help={t('read_with_care_help')} />
          </div>
          {hear && d.on && (
            <div className="flex items-center gap-1 text-note text-muted">
              <Listen small label={t('hear_it_as_usual')} off={false} body={{ ...hear, voice: keyOf({ ...n, care: false }) }} />
              {t('as_usual')}
              <Listen small label={t('hear_it_with_care')} off={false} body={{ ...hear, voice: keyOf({ ...n, care: true }) }} />
              {t('with_care')}
            </div>
          )}
        </div>
      )}
      {n && natural.progress != null && (
        <div className="grid gap-1.5" role="status">
          <p className="text-note font-semibold">{t('natural_voices_are_arriving')}</p>
          <Meter progress value={natural.progress} max={1} label={t('natural_voices_are_arriving')} />
        </div>
      )}
      {n && !natural.fits && <Notice tone="amber">{t('natural_voices_take_memory')}</Notice>}
      {n && natural.fits && <Cost of="voices" />}
      {n && (
        <p className="max-w-[75ch] text-note text-muted">
          {rich('natural_voices_by_supertone', {
            license: natural.license,
            a: (x) => (
              <a className="underline" href="https://huggingface.co/Supertone/supertonic-3" target="_blank" rel="noreferrer">
                {x}
              </a>
            ),
          })}
        </p>
      )}
      {s.can('profile') && (
        <Button small className="justify-self-start" onClick={() => setTeach(true)}>
          {t('teach_it_a_word')}
        </Button>
      )}
      {teach && <Words voice={value ?? ''} onClose={() => setTeach(false)} />}
    </div>
  )
}

/** Hears a text with a voice, before it goes on air. */
export function Listen({ body, off, label, small, to = '/announcements/listen' }: { body: object; off: boolean; label?: string; small?: boolean; to?: string }) {
  const s = useStation()
  const qc = useQueryClient()
  const [url, setUrl] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => () => void (url && URL.revokeObjectURL(url)), [url])
  const hear = async () => {
    setBusy(true)
    const look = setTimeout(() => void qc.invalidateQueries({ queryKey: [s.id, 'voices'] }), 1500) // it may be downloading them
    try {
      const r = await fetch(`/api${s.base}${to}`, { method: 'POST', headers: { 'X-OpenRegia': '1', 'X-Language': lang, 'Content-Type': 'application/json' }, body: JSON.stringify(body) })
      if (!r.ok) throw new Error((await r.json().catch(() => ({}))).error || t('something_went_wrong'))
      setUrl(URL.createObjectURL(await r.blob()))
    } catch (e: any) {
      toast(e.message, 'error')
    }
    clearTimeout(look)
    setBusy(false)
  }
  if (small)
    return (
      <>
        <IconButton label={label ?? t('hear_how_it_sounds')} disabled={off || busy} onClick={() => void hear()}>
          <Volume2 className={busy ? 'size-4 animate-pulse' : 'size-4'} />
        </IconButton>
        {url && <audio src={url} autoPlay hidden />}
      </>
    )
  return (
    <div className="flex flex-wrap items-center gap-3">
      <button type="button" className={btn('soft')} disabled={off || busy} onClick={() => void hear()}>
        <Volume2 className="size-4" />
        {busy ? t('the_voice_is_reading') : t('hear_how_it_sounds')}
      </button>
      {url && <audio src={url} controls autoPlay className="h-10 max-w-full" />}
      {off && (
        <div className="w-full">
          <BotsOff text={t('you_cannot_hear_it_yet')} />
        </div>
      )}
    </div>
  )
}

/** The words that the voices of a station get wrong, and how they are said. */
function Words({ voice, onClose }: { voice: string; onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const st = useQuery({ queryKey: [s.id, 'station'], queryFn: () => api.get<Station>(s.base) }).data
  const [list, setList] = useState<Pronunciation[] | null>(null)
  const on = useVoices().data?.on
  const l = list ?? (st?.pronunciations?.length ? st.pronunciations : [{ word: '', say: '' }])
  const put = (i: number, x: Partial<Pronunciation>) => setList(l.map((o, k) => (k === i ? { ...o, ...x } : o)))
  return (
    <FormDialog
      open
      size="lg"
      title={t('how_words_are_said')}
      onClose={onClose}
      onSubmit={async () => {
        qc.setQueryData([s.id, 'station'], await api.put<Station>(s.base, { pronunciations: l.filter((x) => x.word.trim() && x.say.trim()) }))
        onClose()
      }}
    >
      <p className="max-w-[65ch] text-sm">{t('write_a_word_and_how_it_sounds')}</p>
      <div className="grid gap-2">
        <div className="grid grid-cols-[1fr_1fr_5rem] gap-2 text-sm font-semibold" aria-hidden>
          <span>{t('the_word_as_it_is_written')}</span>
          <span>{t('the_word_as_it_is_said')}</span>
        </div>
        {l.map((x, i) => (
          <div key={i} className="grid grid-cols-[1fr_1fr_5rem] items-center gap-2">
            <Input aria-label={t('the_word_as_it_is_written')} placeholder={i ? undefined : t('for_example_word')} maxLength={60} value={x.word} onChange={(e) => put(i, { word: e.target.value })} />
            <Input aria-label={t('the_word_as_it_is_said')} placeholder={i ? undefined : t('for_example_said')} maxLength={120} value={x.say} onChange={(e) => put(i, { say: e.target.value })} />
            <span className="flex">
              <Listen small label={t('hear_word', { word: x.word })} off={!on || !voice || !x.say.trim()} body={{ voice, speed: 1, text: x.say }} />
              <IconButton label={t('remove') + ': ' + x.word} onClick={() => setList(l.filter((_, k) => k !== i))}>
                <Trash2 className="size-4" />
              </IconButton>
            </span>
          </div>
        ))}
        {!l.length && <p className="text-sm text-muted">{t('no_words_taught_yet')}</p>}
      </div>
      <Button small className="justify-self-start" icon={<Plus className="size-4" />} disabled={l.length >= 200} onClick={() => setList([...l, { word: '', say: '' }])}>
        {t('add')}
      </Button>
    </FormDialog>
  )
}

/** Marks some words of a text for a natural voice: to stress them, or to read them in another language. */
export function VoiceMarks({ voice, area, value, onChange }: { voice?: string; area: RefObject<HTMLTextAreaElement | null>; value: string; onChange: (v: string) => void }) {
  const d = useVoices().data
  const n = naturalOf(voice)
  if (!n || !d) return null
  const mark = (before: string, after: string) => {
    const e = area.current
    let [a, b] = e ? [e.selectionStart, e.selectionEnd] : [value.length, value.length]
    if (a === b) {
      // nothing is selected: the word where the cursor is
      a -= /[\p{L}\p{N}'’]*$/u.exec(value.slice(0, a))![0].length
      b += /^[\p{L}\p{N}'’]*/u.exec(value.slice(b))![0].length
    }
    while (a < b && value[a] === ' ') a++
    while (b > a && value[b - 1] === ' ') b--
    if (a === b) return void e?.focus()
    const words = value.slice(a, b)
    const off = value.slice(a - before.length, a) === before && value.slice(b, b + after.length) === after // the same button takes it away
    const [from, to, text] = off ? [a - before.length, b + after.length, words] : [a, b, before + words.replace(before === '*' ? /\*/g : /\[\w\w: ?|\]/g, '') + after]
    onChange(value.slice(0, from) + text + value.slice(to))
    requestAnimationFrame(() => {
      e?.focus()
      e?.setSelectionRange(from + (off ? 0 : before.length), from + text.length - (off ? 0 : after.length))
    })
  }
  const chip = 'min-h-8 rounded-full bg-sunken px-3 text-note font-semibold hover:bg-line'
  return (
    <div className="grid gap-1.5">
      <div className="flex flex-wrap items-center gap-1.5">
        <span className="text-note text-muted">{t('to_say_it_better')}</span>
        <button type="button" className={chip} onClick={() => mark('*', '*')}>
          {t('stress_them')}
        </button>
        <select className={chip} aria-label={t('read_them_in')} value="" onChange={(e) => mark(`[${e.target.value}: `, ']')}>
          <option value="" disabled>
            {t('read_them_in')}…
          </option>
          {d.natural.langs
            .filter((c) => c !== n.lang)
            .map((c) => (
              <option key={c} value={c}>
                {language(c)}
              </option>
            ))}
        </select>
      </div>
      <p className="text-note text-muted">{t('select_words_and_choose')}</p>
    </div>
  )
}

/** Where a station still has the simple voices everywhere: one step to change them all. */
export function NaturalOffer({ list, again }: { list: Announcement[]; again: () => unknown }) {
  const s = useStation()
  const qc = useQueryClient()
  const d = useVoices().data
  const st = useQuery({ queryKey: [s.id, 'station'], queryFn: () => api.get<Station>(s.base) }).data
  const [open, setOpen] = useState(false)
  const [voice, setVoice] = useState('')
  if (!d || !st || !d.on || !d.natural.fits || !s.can('profile') || !s.can('playlists')) return null
  const spoken = (key?: string) => {
    const v = d.voices.find((x) => x.key === key)
    return v && d.natural.langs.includes(base(v.lang)) ? base(v.lang) : ''
  }
  const mine = list.filter((x) => spoken(x.voice))
  const host = spoken(st.host?.voice)
  const chart = spoken(st.chart?.voice)
  if (!mine.length && !(host && st.host.enabled) && !(chart && st.chart.enabled)) return null
  const first = spoken(mine[0]?.voice) || host || chart
  const now = voice || keyOf({ lang: first, who: 'F3' })
  const like = (l: string) => keyOf({ ...naturalOf(now)!, lang: l })
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-3 rounded-panel bg-brand-soft px-5 py-4">
      <Sparkles className="size-5 shrink-0 text-brand-ink" />
      <div className="min-w-56 flex-1 text-sm">
        <p className="font-bold">{t('more_natural_voices_are_here')}</p>
        <p>{t('they_say_foreign_names_well')}</p>
      </div>
      <Button variant="primary" onClick={() => setOpen(true)}>
        {t('change_the_voices')}
      </Button>
      {open && (
        <FormDialog
          open
          size="lg"
          title={t('change_the_voices')}
          action={t('use_them_everywhere')}
          onClose={() => setOpen(false)}
          onSubmit={async () => {
            for (const x of mine) await api.put(`${s.base}/announcements/${x.id}`, { voice: like(spoken(x.voice)) })
            if (host || chart) qc.setQueryData([s.id, 'station'], await api.put<Station>(s.base, { ...(host && { host: { ...st.host, voice: like(host) } }), ...(chart && { chart: { ...st.chart, voice: like(chart) } }) }))
            await again()
            setOpen(false)
            toast(t('voices_changed'))
          }}
        >
          <p className="text-sm">{t('each_keeps_its_language')}</p>
          <VoicePick value={now} onChange={(k) => naturalOf(k) && setVoice(k)} />
          <Listen off={false} body={{ ...(mine[0] ?? { text: st.name, news_count: 1 }), voice: now, speed: 1 }} />
        </FormDialog>
      )}
    </div>
  )
}
