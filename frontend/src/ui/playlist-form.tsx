import { useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { hhmm, plural } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Playlist } from '@/lib/types'
import { Button, Choice, Field, FormDialog, IconButton, Input, NumberInput, Segmented, Select, Switch, Textarea, useForm } from '.'
import { usePlaylists } from './nastro'
import { ScheduleEditor, slotText } from './schedule-editor'

export const COLORS = ['#2f6f73', '#c2553a', '#7a5195', '#b8860b', '#3b6fb6', '#8a4f6d', '#4f7a3a', '#a0522d']

/** Quando suona, in una frase. */
export function whenText(p: Playlist): string {
  const t =
    p.type === 'per_songs'
      ? `Una ogni ${plural(p.per_songs, 'brano', 'brani')}`
      : p.type === 'per_minutes'
        ? `Una ogni ${plural(p.per_minutes, 'minuto', 'minuti')}`
        : p.type === 'per_hour'
          ? `Ogni ora, al minuto ${p.per_hour_minute}`
          : p.type === 'advanced'
            ? 'Gestita dal codice audio'
            : 'In rotazione'
  if (!p.schedule.length) return p.type === 'default' ? `${t} tutto il giorno` : t
  if (p.schedule.length > 1) return `${t}, in ${p.schedule.length} fasce orarie`
  const s = slotText(p.schedule[0])
  return p.type === 'default' ? s : `${t}, ${s.toLowerCase()}`
}

const blank: Partial<Playlist> = {
  name: '', description: '', color: '', is_enabled: true, type: 'default', source: 'songs', order: 'shuffle', weight: 3, per_songs: 5, per_minutes: 30, per_hour_minute: 0, is_jingle: false, avoid_duplicates: true, interrupt: false,
  include_in_requests: true, include_in_on_demand: true, remote_url: '', remote_type: 'stream', remote_buffer: 10, members: [], schedule: [],
}

export function PlaylistForm({ p, onClose, onSaved, tab: first = 'cosa' }: { p?: Partial<Playlist>; onClose: () => void; onSaved?: (id: number) => void; tab?: 'cosa' | 'quando' | 'opzioni' }) {
  const s = useStation()
  const qc = useQueryClient()
  const all = usePlaylists().data ?? []
  const f = useForm<Playlist>({ ...blank, color: COLORS[all.length % COLORS.length], ...p } as Playlist)
  const [tab, setTab] = useState(first)
  const v = f.v
  const songs = all.filter((x) => x.source === 'songs' && x.id !== v.id)
  return (
    <FormDialog
      open
      size="lg"
      title={v.id ? `Impostazioni di ${p?.name}` : 'Nuova playlist'}
      action={v.id ? 'Salva' : 'Crea la playlist'}
      onClose={onClose}
      onSubmit={async () => {
        if (!v.name.trim()) {
          setTab('cosa')
          throw new Error('Dai un nome alla playlist')
        }
        const r = v.id ? await api.put(`${s.base}/playlists/${v.id}`, v) : await api.post(s.base + '/playlists', v)
        for (const k of ['playlists', 'playlist', 'calendar', 'health', 'queue']) void qc.invalidateQueries({ queryKey: [s.id, k] })
        onClose()
        onSaved?.(r.id)
      }}
    >
      <Segmented
        label="Sezione"
        value={tab}
        onChange={setTab}
        options={[
          { value: 'cosa', label: 'Cosa suona' },
          { value: 'quando', label: 'Quando suona' },
          { value: 'opzioni', label: 'Opzioni' },
        ]}
      />
      {tab === 'cosa' && (
        <>
          <div className="grid gap-4 sm:grid-cols-[1fr_auto]">
            <Field label="Nome">
              <Input autoFocus {...f.text('name')} />
            </Field>
            <Field label="Colore" help="Nel nastro e nel palinsesto">
              <input type="color" className="h-10 w-24 rounded-ctl border border-line bg-surface p-1" value={v.color || '#2f6f73'} onChange={(e) => f.set('color', e.target.value)} />
            </Field>
          </div>
          <Choice
            value={v.source}
            onChange={(x) => f.set('source', x)}
            options={[
              { value: 'songs', label: 'Brani della mia musica', help: 'Li aggiungi a mano oppure colleghi una cartella.' },
              { value: 'group', label: 'Scaletta di altre playlist', help: 'Una sequenza che si ripete: per esempio 1 sigla, 3 novità, 1 classico.' },
              { value: 'remote', label: 'Un flusso o una playlist su internet', help: 'Ritrasmette un indirizzo esterno nelle fasce che scegli.' },
            ]}
          />
          {v.source === 'songs' && (
            <Field label="Ordine dei brani">
              <Select value={v.order} onChange={(e) => f.set('order', e.target.value as any)}>
                <option value="shuffle">Mescolati: tutti una volta prima di ripetere</option>
                <option value="random">Estratti a caso ogni volta</option>
                <option value="sequential">Nell'ordine che decido io</option>
              </Select>
            </Field>
          )}
          {v.source === 'group' && (
            <div className="grid gap-2">
              <p className="text-sm font-semibold">Scaletta</p>
              {(v.members ?? []).map((m, i) => {
                const move = (d: number) => {
                  const l = [...v.members]
                  ;[l[i], l[i + d]] = [l[i + d], l[i]]
                  f.set('members', l)
                }
                const set = (o: object) => f.set('members', v.members.map((x, j) => (j === i ? { ...x, ...o } : x)))
                return (
                  <div key={i} className="flex flex-wrap items-center gap-2">
                    <span className="num w-6 text-center text-sm text-muted">{i + 1}</span>
                    <input aria-label="Quanti brani" type="number" min={1} max={50} className="ctl num w-20!" value={m.count} onChange={(e) => set({ count: Number(e.target.value) })} />
                    <span className="text-sm">da</span>
                    <Select aria-label="Playlist" className="min-w-40 flex-1" value={m.playlist_id} onChange={(e) => set({ playlist_id: Number(e.target.value) })}>
                      {songs.map((x) => (
                        <option key={x.id} value={x.id}>
                          {x.name}
                        </option>
                      ))}
                    </Select>
                    <IconButton label="Sposta su" disabled={i === 0} onClick={() => move(-1)}>
                      <ArrowUp className="size-4" />
                    </IconButton>
                    <IconButton label="Sposta giù" disabled={i === v.members.length - 1} onClick={() => move(1)}>
                      <ArrowDown className="size-4" />
                    </IconButton>
                    <IconButton label="Togli il blocco" onClick={() => f.set('members', v.members.filter((_, j) => j !== i))}>
                      <Trash2 className="size-4" />
                    </IconButton>
                  </div>
                )
              })}
              {songs.length ? (
                <Button className="justify-self-start" icon={<Plus className="size-4" />} onClick={() => f.set('members', [...(v.members ?? []), { playlist_id: songs[0].id, count: 1 }])}>
                  Aggiungi un blocco
                </Button>
              ) : (
                <p className="text-sm text-muted">Prima crea almeno una playlist di brani.</p>
              )}
            </div>
          )}
          {v.source === 'remote' && (
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label="Indirizzo" className="sm:col-span-2">
                <Input type="url" placeholder="https://…" {...f.text('remote_url')} />
              </Field>
              <Field label="Che cos'è">
                <Select {...f.text('remote_type')}>
                  <option value="stream">Un flusso in diretta</option>
                  <option value="playlist">Un elenco di file (M3U o PLS)</option>
                </Select>
              </Field>
              <Field label="Margine di sicurezza" help="Quanti secondi accumulare prima di partire.">
                <NumberInput unit="s" {...f.num('remote_buffer')} />
              </Field>
            </div>
          )}
        </>
      )}
      {tab === 'quando' && (
        <>
          <Choice
            value={v.type}
            onChange={(x) => f.set('type', x)}
            options={[
              { value: 'default', label: 'In rotazione', help: 'È la programmazione normale. Più è alto il peso, più spesso viene scelta.' },
              { value: 'per_songs', label: 'Una ogni tot brani', help: 'Adatta alle sigle.' },
              { value: 'per_minutes', label: 'Una ogni tot minuti' },
              { value: 'per_hour', label: 'Una volta ogni ora', help: 'A un minuto preciso: notiziario, segnale orario.' },
              { value: 'advanced', label: 'La gestisco nel codice audio', help: 'Disponibile come sorgente nella configurazione avanzata; da sola non suona.' },
            ]}
          />
          {v.type === 'default' && (
            <Field label={`Peso: ${v.weight}`} help="Conta solo rispetto alle altre playlist in rotazione nello stesso momento.">
              <input type="range" min={1} max={25} value={v.weight} onChange={(e) => f.set('weight', Number(e.target.value))} className="w-full max-w-sm accent-(--c-brand)" />
            </Field>
          )}
          {v.type === 'per_songs' && (
            <Field label="Ogni quanti brani" className="max-w-48">
              <NumberInput unit="brani" {...f.num('per_songs')} />
            </Field>
          )}
          {v.type === 'per_minutes' && (
            <Field label="Ogni quanti minuti" className="max-w-48">
              <NumberInput unit="min" {...f.num('per_minutes')} />
            </Field>
          )}
          {v.type === 'per_hour' && (
            <Field label="Al minuto" help={`Per esempio alle ${hhmm(900 + v.per_hour_minute)}, alle ${hhmm(1000 + v.per_hour_minute)}…`} className="max-w-56">
              <NumberInput {...f.num('per_hour_minute')} />
            </Field>
          )}
          <div className="grid gap-2">
            <p className="text-sm font-semibold">Fasce orarie</p>
            <p className="text-[13px] leading-snug text-muted">Senza fasce la playlist è sempre disponibile. Con una fascia suona solo in quell'orario e ha la precedenza sulla rotazione senza fasce.</p>
            <ScheduleEditor value={v.schedule ?? []} onChange={(x) => f.set('schedule', x)} />
          </div>
        </>
      )}
      {tab === 'opzioni' && (
        <div className="grid gap-3">
          <Switch {...f.flag('is_enabled')} label="Attiva" help="Da spenta conserva i brani ma non va in onda." />
          <Switch {...f.flag('interrupt')} label="Interrompe il brano in corso" help="All'orario previsto entra subito, invece di aspettare la fine del brano." />
          <Switch {...f.flag('avoid_duplicates')} label="Evita ripetizioni ravvicinate" help="Non ripropone lo stesso titolo o artista se è passato da poco." />
          <Switch {...f.flag('is_jingle')} label="Sono jingle o annunci" help="Non compaiono nello storico, nella pagina pubblica e nelle app: resta visibile il brano precedente." />
          <Switch {...f.flag('include_in_requests')} label="Si possono richiedere" help="Se le richieste degli ascoltatori sono attive." />
          <Switch {...f.flag('include_in_on_demand')} label="Ascoltabili su richiesta" help="Se l'ascolto dei singoli brani è attivo nella pagina pubblica." />
          <Field label="Note">
            <Textarea {...f.text('description')} />
          </Field>
        </div>
      )}
    </FormDialog>
  )
}
