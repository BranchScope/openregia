import { useSearchParams } from 'react-router'
import { addDays, isoDay } from '@/lib/format'
import { Input, Segmented } from '.'

export interface Period {
  from: string
  to: string
}
const today = () => new Date()
/** Come si nomina un periodo dentro una frase: "Negli ultimi 7 giorni… rispetto ai 7 giorni prima". */
export interface PeriodWords {
  name: string
  before: string
}
const PRESETS: { value: string; label: string; words: PeriodWords; get: () => Period }[] = [
  { value: 'oggi', label: 'Oggi', words: { name: 'Oggi', before: 'a ieri alla stessa ora' }, get: () => ({ from: isoDay(today()), to: isoDay(today()) }) },
  { value: 'ieri', label: 'Ieri', words: { name: 'Ieri', before: 'al giorno prima' }, get: () => ({ from: isoDay(addDays(today(), -1)), to: isoDay(addDays(today(), -1)) }) },
  { value: '7', label: '7 giorni', words: { name: 'Negli ultimi 7 giorni', before: 'ai 7 giorni prima' }, get: () => ({ from: isoDay(addDays(today(), -6)), to: isoDay(today()) }) },
  { value: '30', label: '30 giorni', words: { name: 'Negli ultimi 30 giorni', before: 'ai 30 giorni prima' }, get: () => ({ from: isoDay(addDays(today(), -29)), to: isoDay(today()) }) },
  { value: 'mese', label: 'Mese scorso', words: { name: 'Il mese scorso', before: 'al periodo prima' }, get: () => ({ from: isoDay(new Date(today().getFullYear(), today().getMonth() - 1, 1)), to: isoDay(new Date(today().getFullYear(), today().getMonth(), 0)) }) },
]

/** Periodo scelto, conservato nell'indirizzo così il link si può condividere. */
export function usePeriod(def: string): [Period, React.ReactNode, PeriodWords] {
  const [sp, setSp] = useSearchParams()
  const from = sp.get('dal')
  const to = sp.get('al')
  const key = sp.get('periodo') ?? (from && to ? 'altro' : def)
  const preset = key === 'altro' && from && to ? undefined : (PRESETS.find((x) => x.value === key) ?? PRESETS.find((x) => x.value === def)!)
  const p = preset ? preset.get() : { from: from!, to: to! }
  const put = (o: Record<string, string>) => {
    const n = new URLSearchParams(sp)
    for (const k of ['periodo', 'dal', 'al', 'da']) n.delete(k)
    for (const [k, v] of Object.entries(o)) n.set(k, v)
    setSp(n, { replace: true })
  }
  const ui = (
    <div className="flex max-w-full min-w-0 flex-wrap items-center gap-3">
      <Segmented label="Periodo" value={key} onChange={(v) => (v === 'altro' ? put({ dal: p.from, al: p.to }) : put({ periodo: v }))} options={[...PRESETS.map(({ value, label }) => ({ value, label })), { value: 'altro', label: 'Scegli le date' }]} />
      {key === 'altro' && (
        <span className="flex items-center gap-2 text-sm">
          <Input type="date" aria-label="Dal" className="w-auto!" value={p.from} max={p.to} onChange={(e) => e.target.value && put({ dal: e.target.value, al: p.to })} />
          al
          <Input type="date" aria-label="Al" className="w-auto!" value={p.to} min={p.from} max={isoDay(today())} onChange={(e) => e.target.value && put({ dal: p.from, al: e.target.value })} />
        </span>
      )}
    </div>
  )
  const short = (d: string) => new Date(`${d}T12:00`).toLocaleDateString('it-IT', { day: 'numeric', month: 'long' })
  return [p, ui, preset?.words ?? (p.from === p.to ? { name: `Il ${short(p.from)}`, before: 'al giorno prima' } : { name: `Dal ${short(p.from)} al ${short(p.to)}`, before: 'al periodo prima' })]
}
