import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, RefreshCw, Trash2, Upload } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { api } from '@/lib/api'
import { useMe, useStation } from '@/lib/station'
import type { Broadcast, Branding, Station, StorageLocation } from '@/lib/types'
import { Art, Button, Checkbox, Choice, CopyText, Field, FilePick, Input, Loading, Notice, NumberInput, Page, Panel, Section, Segmented, Select, Switch, Textarea, btn, toast, useAction, useForm } from '@/ui'
import { slug } from './stations'

/** Barra che compare solo quando ci sono modifiche da salvare. */
export function SaveBar({ dirty, onSave, onReset, note }: { dirty: boolean; onSave: () => Promise<unknown>; onReset: () => void; note?: ReactNode }) {
  const { run, busy } = useAction()
  useEffect(() => {
    if (!dirty) return
    const f = (e: BeforeUnloadEvent) => e.preventDefault()
    addEventListener('beforeunload', f)
    return () => removeEventListener('beforeunload', f)
  }, [dirty])
  if (!dirty) return null
  return (
    <div className="sticky bottom-3 z-10 flex flex-wrap items-center gap-3 rounded-panel bg-rail px-5 py-3 text-rail-ink shadow-2xl">
      <span className="mr-auto text-sm font-semibold">Hai modifiche non salvate{note && <span className="font-normal text-rail-muted">. {note}</span>}</span>
      <button type="button" className="min-h-10 rounded-ctl px-4 text-sm font-semibold hover:bg-white/10" onClick={onReset}>
        Annulla
      </button>
      <Button variant="primary" busy={!!busy} onClick={() => run('save', onSave)}>
        Salva
      </Button>
    </div>
  )
}

function useStationForm() {
  const s = useStation()
  const qc = useQueryClient()
  const q = useQuery({ queryKey: [s.id, 'station'], queryFn: () => api.get<Station>(s.base), staleTime: 0, refetchOnWindowFocus: false })
  const f = useForm<Station>({} as Station)
  const saved = useRef('')
  useEffect(() => {
    if (q.data) {
      f.setV(q.data)
      saved.current = JSON.stringify(q.data)
    }
  }, [q.data]) // eslint-disable-line
  const ready = !!f.v.id
  const save = async () => {
    const r = await api.put<Station>(s.base, f.v)
    qc.setQueryData([s.id, 'station'], r)
    toast('Impostazioni salvate')
    for (const k of ['overview', 'health', 'mounts']) void qc.invalidateQueries({ queryKey: [s.id, k] })
    void qc.invalidateQueries({ queryKey: ['me'] })
  }
  const sub = <K extends 'broadcast' | 'branding' | 'access'>(k: K) => {
    const o = (f.v[k] ?? {}) as Station[K]
    const set = <F extends keyof Station[K]>(n: F, x: Station[K][F]) => f.set(k, { ...o, [n]: x })
    return {
      v: o,
      set,
      text: (n: keyof Station[K]) => ({ value: (o[n] as any) ?? '', onChange: (e: { target: { value: string } }) => set(n, e.target.value as any) }),
      num: (n: keyof Station[K]) => ({ value: o[n] as any, onValue: (x: number | null) => set(n, (x ?? 0) as any) }),
      flag: (n: keyof Station[K]) => ({ checked: !!o[n], onChange: (x: boolean) => set(n, x as any) }),
    }
  }
  return { ...f, ready, sub, refresh: q.refetch, bar: <SaveBar dirty={ready && JSON.stringify(f.v) !== saved.current} onSave={save} onReset={() => q.data && f.setV(q.data)} /> }
}

const zones: string[] = (() => {
  try {
    return (Intl as any).supportedValuesOf('timeZone')
  } catch {
    return ['Europe/Rome', 'UTC']
  }
})()
const lines = (l: string[] | null) => (l ?? []).join('\n')
const unlines = (s: string) => s.split(/[\n,]+/).map((x) => x.trim())

export function SettingsPage() {
  const f = useStationForm()
  const admin = useMe().data?.global.includes('stations')
  const a = f.sub('access')
  const store = useQuery({ queryKey: ['storage'], enabled: !!admin, queryFn: () => api.get<StorageLocation[]>('/storage').catch(() => [] as StorageLocation[]) })
  if (!f.ready) return <Loading rows={10} />
  const list = (k: 'banned_ips' | 'allowed_ips' | 'banned_countries' | 'banned_agents') => ({ value: lines(a.v[k]), onChange: (e: { target: { value: string } }) => a.set(k, unlines(e.target.value)) })
  return (
    <Page title="Impostazioni" intro={f.v.name}>
      <Section title="La stazione" intro="Nome e descrizione compaiono nella pagina pubblica, nelle app e nelle anteprime dei link.">
        <Field label="Nome">
          <Input required {...f.text('name')} />
        </Field>
        <Field label="Descrizione">
          <Textarea {...f.text('description')} />
        </Field>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Genere">
            <Input {...f.text('genre')} />
          </Field>
          <Field label="Sito web">
            <Input type="url" placeholder="https://" {...f.text('url')} />
          </Field>
          <Field label="Fuso orario" help="Vale per palinsesto, report e storico.">
            <Select {...f.text('timezone')}>
              {[...new Set([f.v.timezone, ...zones])].map((z) => (
                <option key={z}>{z}</option>
              ))}
            </Select>
          </Field>
          <Field label="Brani recenti da mostrare" help="Nella pagina pubblica e nelle API.">
            <NumberInput {...f.num('history_items')} />
          </Field>
        </div>
      </Section>
      <Section title="Cosa possono fare gli ascoltatori">
        <Switch {...f.flag('enable_public_page')} label="Pagina pubblica" help="Il lettore, il palinsesto e tutto il resto qui sotto." />
        <Switch {...f.flag('enable_requests')} label="Richiedere un brano" />
        {f.v.enable_requests && (
          <div className="grid gap-4 border-l-2 border-line pl-5 sm:grid-cols-2">
            <Field label="Attesa minima" help="Tempo tra la richiesta e la messa in onda.">
              <NumberInput unit="min" {...f.num('request_delay')} />
            </Field>
            <Field label="Non ripetere entro" help="Rifiuta un brano passato da poco.">
              <NumberInput unit="min" {...f.num('request_threshold')} />
            </Field>
          </div>
        )}
        <Switch {...f.flag('enable_votes')} label="Votare il brano in onda" help="Mi piace o non mi piace, una volta per brano. I risultati sono nei report." />
        <Switch {...f.flag('enable_messages')} label="Scrivere allo studio" help="I messaggi compaiono nello studio e in Messaggi e richieste." />
        <Switch {...f.flag('enable_on_demand')} label="Ascoltare i singoli brani" help="Solo quelli delle playlist che lo permettono. Verifica di averne i diritti." />
        {f.v.enable_on_demand && (
          <div className="border-l-2 border-line pl-5">
            <Switch {...f.flag('enable_on_demand_download')} label="Anche scaricarli" />
          </div>
        )}
      </Section>
      <Section title="Funzioni della stazione">
        <Switch {...f.flag('enable_streamers')} label="Dirette dei DJ" />
        <Switch {...f.flag('enable_hls')} label="HLS" help="Ascolto adattivo, consigliato per i telefoni." />
        <Field label="Dopo aver scollegato un DJ, bloccalo per" className="max-w-64">
          <NumberInput unit="s" {...f.num('disconnect_ban')} />
        </Field>
      </Section>
      <Section title="Chi può ascoltare" intro="Lascia vuoto per non mettere limiti. Una voce per riga.">
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Indirizzi IP bloccati" help="Anche intervalli: 203.0.113.0/24">
            <Textarea {...list('banned_ips')} />
          </Field>
          <Field label="Solo questi indirizzi IP" help="Se compilato, tutti gli altri restano fuori.">
            <Textarea {...list('allowed_ips')} />
          </Field>
          <Field label="Paesi bloccati" help="Sigle di due lettere, per esempio US.">
            <Textarea {...list('banned_countries')} />
          </Field>
          <Field label="Programmi bloccati" help="Una parte del nome (user agent).">
            <Textarea {...list('banned_agents')} />
          </Field>
        </div>
      </Section>
      {admin && (
        <Section title="Amministrazione" intro="Visibile solo a chi gestisce tutte le stazioni.">
          <Switch {...f.flag('is_enabled')} label="Stazione attiva" help="Da disattivata non trasmette e non si riaccende da sola." />
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Indirizzo breve" help="Cambiandolo, i link già condivisi smettono di funzionare.">
              <Input value={f.v.short_name} onChange={(e) => f.set('short_name', slug(e.target.value) + (e.target.value.endsWith('-') ? '-' : ''))} />
            </Field>
            <Field label="Massimo ascoltatori" help="0 = nessun limite.">
              <NumberInput {...f.num('max_listeners')} />
            </Field>
            {(['media', 'recordings', 'podcasts'] as const).map((t) => (
              <Field key={t} label={{ media: 'Archivio della musica', recordings: 'Archivio delle registrazioni', podcasts: 'Archivio dei podcast' }[t]}>
                <Select value={f.v[`${t}_storage_id`]} onChange={(e) => f.set(`${t}_storage_id`, Number(e.target.value))}>
                  {store.data
                    ?.filter((x) => x.type === t)
                    .map((x) => (
                      <option key={x.id} value={x.id}>
                        {x.name}
                      </option>
                    ))}
                </Select>
              </Field>
            ))}
          </div>
        </Section>
      )}
      {f.bar}
    </Page>
  )
}

// ---------------------------------------------------------------- audio

export function AudioPage() {
  const s = useStation()
  const f = useStationForm()
  const { run, busy } = useAction()
  const admin = useMe().data?.global.includes('stations')
  const b = f.sub('broadcast')
  if (!f.ready) return <Loading rows={10} />
  const v = b.v as Broadcast
  return (
    <Page title="Audio" intro="Come suonano i passaggi, il volume e le dirette. I valori iniziali vanno bene per quasi tutte le radio.">
      <Section title="Passaggio tra i brani">
        <Choice
          value={v.crossfade_type}
          onChange={(x) => b.set('crossfade_type', x)}
          options={[
            { value: 'normal', label: 'Dissolvenza', help: 'La fine di un brano si sovrappone all’inizio del successivo.' },
            { value: 'smart', label: 'Dissolvenza intelligente', help: 'Guarda il volume dei due brani e sceglie se sovrapporli e quanto.' },
            { value: 'none', label: 'Uno dopo l’altro', help: 'Adatta a musica classica, opere e album dal vivo.' },
          ]}
        />
        {v.crossfade_type !== 'none' && (
          <Field label={`Durata: ${v.crossfade_seconds.toLocaleString('it-IT')} secondi`}>
            <input type="range" min={0.5} max={12} step={0.5} value={v.crossfade_seconds} onChange={(e) => b.set('crossfade_seconds', Number(e.target.value))} className="w-full max-w-sm accent-(--c-brand)" />
          </Field>
        )}
        <Switch {...b.flag('auto_cue')} label="Taglia da solo i silenzi in testa e in coda" help="I brani si agganciano al punto giusto anche se il file ha secondi vuoti." />
      </Section>
      <Section title="Volume" intro="I brani arrivano da fonti diverse: senza correzione alcuni urlano e altri sussurrano.">
        <Switch {...b.flag('loudness_enabled')} label="Porta tutti i brani allo stesso volume" help="Misura il volume percepito (norma EBU R128) e lo corregge in onda. I file non vengono toccati." />
        {v.loudness_enabled && (
          <Field label="Obiettivo" help="Da -16 a -14 per lo streaming. Un numero più vicino allo zero suona più forte ma meno dinamico." className="max-w-64">
            <NumberInput unit="LUFS" {...b.num('loudness_target')} />
          </Field>
        )}
        <Choice
          value={v.processing}
          onChange={(x) => b.set('processing', x)}
          options={[
            { value: 'none', label: 'Nessun trattamento', help: 'Il suono resta come nei file.' },
            { value: 'soft', label: 'Leggero', help: 'Un compressore delicato che riempie i passaggi più deboli.' },
            { value: 'radio', label: 'Da radio FM', help: 'Suono compatto e presente, come nelle emittenti commerciali.' },
            { value: 'voice', label: 'Parlato', help: 'Mette davanti la voce: notiziari, interviste, talk.' },
            { value: 'stereotool', label: 'Stereo Tool', help: 'Il processore professionale di Thimeo: serve la sua libreria e una licenza.', disabled: !admin },
          ]}
        />
        {v.processing === 'stereotool' && admin && (
          <div className="grid gap-4 border-l-2 border-line pl-5">
            <Field label="Percorso della libreria" help="Il file .so di Stereo Tool dentro il volume dei dati.">
              <Input {...b.text('stereo_tool_library')} placeholder="/var/openregia/stereotool/libStereoTool.so" />
            </Field>
            <Field label="Percorso del preset (.sts)">
              <Input {...b.text('stereo_tool_preset')} />
            </Field>
            <Field label="Chiave di licenza">
              <Input type="password" autoComplete="off" {...b.text('stereo_tool_key')} />
            </Field>
          </div>
        )}
      </Section>
      <Section title="Silenzi e imprevisti">
        <Field label="Avvisa dopo un silenzio di" help="0 = mai. L'avviso compare nella panoramica e nelle integrazioni." className="max-w-64">
          <NumberInput unit="s" {...b.num('silence_seconds')} />
        </Field>
        <Switch {...b.flag('silence_skip')} label="Passa anche al brano successivo" />
        <Fallback path={f.v.fallback_path} done={() => void f.refresh()} />
      </Section>
      <Section title="Programmazione">
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Brani preparati in anticipo" help="Quanti ne vedi nella coda.">
            <NumberInput {...b.num('queue_length')} />
          </Field>
          <Field label="Evita ripetizioni entro" help="Stesso titolo o artista, quando la playlist lo consente.">
            <NumberInput unit="min" {...b.num('duplicate_window')} />
          </Field>
        </div>
        <Switch {...b.flag('write_tags')} label="Scrivi le modifiche anche dentro i file" help="Titolo, artista e copertina corretti qui restano nel file." />
      </Section>
      <Section title="Dirette">
        <Switch {...b.flag('record_streams')} label="Registra tutte le dirette" />
        {v.record_streams && (
          <Field label="Conserva le registrazioni per" help="0 = per sempre." className="max-w-64">
            <NumberInput unit="giorni" {...b.num('recordings_keep_days')} />
          </Field>
        )}
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Memoria per connessioni instabili" help="Più alta: meno interruzioni, più ritardo.">
            <NumberInput unit="s" {...b.num('dj_buffer')} />
          </Field>
          <Field label="Se il DJ sparisce, aspetta" help="Poi riprende la programmazione.">
            <NumberInput unit="s" {...b.num('dj_timeout')} />
          </Field>
        </div>
        <Field label="Titolo quando il DJ non ne invia uno">
          <Input {...b.text('live_message')} />
        </Field>
      </Section>
      {f.v.enable_hls && (
        <Section title="HLS" intro="Segmenti corti riducono il ritardo, lunghi reggono meglio le reti lente.">
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Durata di un segmento">
              <NumberInput unit="s" {...b.num('hls_segment')} />
            </Field>
            <Field label="Segmenti in lista">
              <NumberInput {...b.num('hls_segments')} />
            </Field>
          </div>
        </Section>
      )}
      {admin && (
        <Section
          title="Codice Liquidsoap"
          intro={
            <>
              Per chi conosce{' '}
              <a className="underline" href="https://www.liquidsoap.info/doc-2.4.0/" target="_blank" rel="noreferrer">
                Liquidsoap
              </a>
              : blocchi aggiunti alla configurazione generata. Se un blocco ha un errore la stazione continua con la versione precedente e te lo segnala.
            </>
          }
        >
          {(
            [
              ['custom_top', 'All’inizio'],
              ['custom_before_fade', 'Prima delle dissolvenze'],
              ['custom_before_live', 'Prima delle dirette'],
              ['custom_before_output', 'Prima dell’uscita'],
              ['custom_bottom', 'Alla fine'],
            ] as const
          ).map(([k, l]) => (
            <Field key={k} label={l}>
              <Textarea rows={v[k] ? 5 : 2} spellCheck={false} className="font-[ui-monospace,Consolas,monospace] text-[13px]" {...b.text(k)} />
            </Field>
          ))}
          <Button className="justify-self-start" busy={busy === 'check'} onClick={() => run('check', () => api.post(s.base + '/check'), 'La configurazione salvata è valida')}>
            Controlla la configurazione salvata
          </Button>
        </Section>
      )}
      {f.bar}
    </Page>
  )
}

function Fallback({ path, done }: { path: string; done: () => void }) {
  const s = useStation()
  const { run, busy } = useAction()
  return (
    <div className="grid gap-2">
      <p className="text-sm font-semibold">Brano di emergenza</p>
      <p className="text-[13px] leading-snug text-muted">Suona quando non c'è nient'altro da trasmettere. {path ? 'Ne hai caricato uno tuo.' : 'Ora si usa un breve segnale generato da OpenRegia.'}</p>
      <div className="flex flex-wrap gap-2">
        <FilePick accept="audio/*" onFiles={(x) => void run('up', () => api.upload(s.base + '/fallback', x[0]).then(done), 'Brano di emergenza caricato')}>
          <Upload className="size-4" />
          {busy === 'up' ? 'Carico…' : path ? 'Sostituisci' : 'Carica un file'}
        </FilePick>
        {path && (
          <Button variant="danger" icon={<Trash2 className="size-4" />} onClick={() => void run('del', () => api.del(s.base + '/fallback').then(done))}>
            Rimuovi
          </Button>
        )}
      </div>
    </div>
  )
}

// ---------------------------------------------------------------- aspetto

export function BrandingPage() {
  const f = useStationForm()
  const b = f.sub('branding')
  const admin = useMe().data?.global.includes('stations')
  if (!f.ready) return <Loading rows={10} />
  const v = b.v as Branding
  const short = f.v.short_name
  return (
    <Page
      title="Pagina pubblica"
      intro="L'aspetto di ciò che vedono gli ascoltatori, e i codici per portare la radio sul tuo sito."
      actions={
        f.v.enable_public_page && (
          <a className={btn('soft')} href={`/${short}`} target="_blank" rel="noreferrer">
            <ExternalLink className="size-4" />
            Apri la pagina
          </a>
        )
      }
    >
      {!f.v.enable_public_page && <Notice tone="amber">La pagina pubblica è spenta: si accende nelle impostazioni della stazione.</Notice>}
      <Section title="Immagini" intro="Vengono applicate appena le carichi.">
        <BrandImage kind="logo" title="Logo" help="Quadrato, meglio con sfondo trasparente." short={short} v={v} done={() => void f.refresh()} />
        <BrandImage kind="default_art" title="Copertina predefinita" help="Per i brani senza copertina. Se manca ne disegno una con le iniziali e il colore della stazione." short={short} v={v} done={() => void f.refresh()} />
        <BrandImage kind="background" title="Sfondo" help="Una foto orizzontale, dello studio o del vostro mondo." short={short} v={v} done={() => void f.refresh()} />
      </Section>
      <Section title="Colore e testi">
        <Field label="Colore principale">
          <input type="color" className="h-11 w-28 rounded-ctl border border-line bg-surface p-1" value={v.accent || '#e4572e'} onChange={(e) => b.set('accent', e.target.value)} />
        </Field>
        <Field label="Motto">
          <Input {...b.text('tagline')} />
        </Field>
        <Field label="Messaggio quando la radio è spenta">
          <Input placeholder="Torniamo in onda alle 8" {...b.text('offline_message')} />
        </Field>
        <Field label="Contatti" help="Email, telefono, indirizzo: compare in fondo alla pagina.">
          <Textarea {...b.text('contacts')} />
        </Field>
        <Field label="Informativa sulla privacy" help="Un testo oppure un indirizzo https://">
          <Textarea {...b.text('privacy')} />
        </Field>
      </Section>
      <Section title="Social">
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Instagram">
            <Input type="url" placeholder="https://instagram.com/…" {...b.text('instagram')} />
          </Field>
          <Field label="Facebook">
            <Input type="url" placeholder="https://facebook.com/…" {...b.text('facebook')} />
          </Field>
          <Field label="WhatsApp" help="Il numero con prefisso, per esempio +39 333 1234567.">
            <Input {...b.text('whatsapp')} />
          </Field>
        </div>
      </Section>
      <Embed short={short} />
      <Section title="Personalizzazione avanzata">
        <Field label="CSS aggiuntivo">
          <Textarea rows={5} spellCheck={false} className="font-[ui-monospace,Consolas,monospace] text-[13px]" {...b.text('public_css')} />
        </Field>
        {admin && (
          <Field label="JavaScript aggiuntivo" help="Viene eseguito nel browser di tutti gli ascoltatori: incolla solo codice di cui ti fidi.">
            <Textarea rows={4} spellCheck={false} className="font-[ui-monospace,Consolas,monospace] text-[13px]" {...b.text('public_js')} />
          </Field>
        )}
      </Section>
      {f.bar}
    </Page>
  )
}

function BrandImage({ kind, title, help, short, v, done }: { kind: 'logo' | 'default_art' | 'background'; title: string; help: string; short: string; v: Branding; done: () => void }) {
  const s = useStation()
  const { run, busy } = useAction()
  const has = v[kind]
  const src = kind === 'default_art' ? `/api/public/${short}/art/default?v=${has || v.accent}` : has ? `/api/public/${short}/branding/${kind}?v=${has}` : undefined
  return (
    <div className="flex flex-wrap items-center gap-5">
      <Art src={src} className={kind === 'background' ? 'h-20 w-36 rounded-ctl' : 'size-20 rounded-ctl'} />
      <div className="grid flex-1 basis-56 gap-1.5">
        <p className="text-sm font-semibold">{title}</p>
        <p className="text-[13px] leading-snug text-muted">{help}</p>
        <div className="flex flex-wrap gap-2">
          <FilePick className={btn('soft', true)} accept="image/*" onFiles={(x) => void run('up', () => api.upload(`${s.base}/branding/${kind}`, x[0]).then(done), 'Immagine aggiornata')}>
            <Upload className="size-4" />
            {busy === 'up' ? 'Carico…' : has ? 'Cambia' : 'Carica'}
          </FilePick>
          {has && (
            <Button small variant="danger" onClick={() => void run('del', () => api.del(`${s.base}/branding/${kind}`).then(done))}>
              Rimuovi
            </Button>
          )}
        </div>
      </div>
    </div>
  )
}

function Embed({ short }: { short: string }) {
  const [kind, setKind] = useState<'player' | 'bar' | 'requests' | 'schedule' | 'history'>('player')
  const [theme, setTheme] = useState('')
  const [auto, setAuto] = useState(false)
  const [lang, setLang] = useState('')
  const h = { player: 170, bar: 84, requests: 560, schedule: 560, history: 420 }[kind]
  const url = `${location.origin}/${short}/embed?tipo=${kind}${theme ? `&tema=${theme}` : ''}${lang ? `&lang=${lang}` : ''}${auto ? '&autoplay=1' : ''}`
  const code = `<iframe src="${url}" title="Radio" width="100%" height="${h}" style="border:0" allow="autoplay"></iframe>`
  return (
    <Section title="Sul tuo sito" intro="Copia il codice nella pagina dove vuoi il lettore.">
      <Segmented
        label="Cosa incorporare"
        value={kind}
        onChange={setKind}
        options={[
          { value: 'player', label: 'Lettore' },
          { value: 'bar', label: 'Barra' },
          { value: 'requests', label: 'Richieste' },
          { value: 'schedule', label: 'Palinsesto' },
          { value: 'history', label: 'Ultimi brani' },
        ]}
      />
      <div className="flex flex-wrap items-center gap-5">
        <Select aria-label="Tema" className="w-auto!" value={theme} onChange={(e) => setTheme(e.target.value)}>
          <option value="">Tema automatico</option>
          <option value="chiaro">Chiaro</option>
          <option value="scuro">Scuro</option>
        </Select>
        <Select aria-label="Lingua" className="w-auto!" value={lang} onChange={(e) => setLang(e.target.value)}>
          <option value="">Lingua di chi ascolta</option>
          <option value="it">Italiano</option>
          <option value="en">Inglese</option>
        </Select>
        {(kind === 'player' || kind === 'bar') && <Checkbox checked={auto} onChange={setAuto} label="Prova a partire da solo (molti browser lo impediscono)" />}
      </div>
      <CopyText text={code} label="Copia il codice" />
      <iframe key={url} src={url} title="Anteprima" className="w-full rounded-ctl border border-line" style={{ height: h }} />
    </Section>
  )
}

// ---------------------------------------------------------------- log

export function LogPage() {
  const s = useStation()
  const admin = useMe().data?.global.includes('stations')
  const [tab, setTab] = useState<'log' | 'config'>('log')
  const q = useQuery({ queryKey: [s.id, 'log', tab], queryFn: () => api.get<{ text: string }>(`${s.base}/${tab === 'log' ? 'logs' : 'config'}`), refetchInterval: tab === 'log' ? 10_000 : false })
  return (
    <Page
      wide
      title="Log"
      intro="Cosa ha fatto la regia audio. Serve quando qualcosa non va e per chiedere aiuto: le password sono già nascoste."
      actions={
        <Button icon={<RefreshCw className="size-4" />} onClick={() => q.refetch()}>
          Aggiorna
        </Button>
      }
    >
      {admin && (
        <Segmented
          label="Cosa vedere"
          value={tab}
          onChange={setTab}
          options={[
            { value: 'log', label: 'Log' },
            { value: 'config', label: 'Configurazione generata' },
          ]}
        />
      )}
      <Panel flush>{q.data ? <LogText text={q.data.text} follow={tab === 'log'} /> : <Loading />}</Panel>
    </Page>
  )
}
export function LogText({ text, follow }: { text: string; follow?: boolean }) {
  const ref = useRef<HTMLPreElement>(null)
  useEffect(() => {
    const e = ref.current
    if (follow && e && e.scrollHeight - e.scrollTop - e.clientHeight < 400) e.scrollTop = e.scrollHeight
  }, [text, follow])
  useEffect(() => {
    if (follow && ref.current) ref.current.scrollTop = ref.current.scrollHeight
  }, [follow])
  return (
    <pre ref={ref} className="max-h-[70dvh] overflow-auto px-5 py-4 font-[ui-monospace,Consolas,monospace] text-[12.5px] leading-relaxed whitespace-pre-wrap">
      {text || 'Ancora niente.'}
    </pre>
  )
}
