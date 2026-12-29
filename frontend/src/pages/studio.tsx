import { useQueryClient } from '@tanstack/react-query'
import { Mic, Square, Trash2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { api, qs } from '@/lib/api'
import { ago, clock } from '@/lib/format'
import { mixerSupported } from '@/lib/mixer'
import { useMessages, useNow, useStation } from '@/lib/station'
import { Button, Dialog, Empty, Field, FormDialog, IconButton, Input, Notice, Page, Panel, Select, cx, toast } from '@/ui'
import { Console } from '@/ui/console'
import { SongPicker, mediaTitle } from '@/ui/song-picker'

export function StudioPage() {
  const s = useStation()
  const o = s.overview
  const [voice, setVoice] = useState(false)
  return (
    <Page
      wide
      title="Studio"
      intro="Vai in diretta dal browser con microfono e musica. La programmazione si ferma da sola e riprende quando chiudi."
      actions={
        s.can('media') && (
          <Button icon={<Mic className="size-4" />} onClick={() => setVoice(true)}>
            Registra un intervento
          </Button>
        )
      }
    >
      {o && !o.status.running && <Notice tone="amber">La stazione è spenta: accendila dalla panoramica prima di andare in diretta.</Notice>}
      <div className="grid items-start gap-5 2xl:grid-cols-[1fr_22rem]">
        <Console
          url={`${location.origin}/api${s.base}/studio/live`}
          library={(add, close) => (
            <SongPicker
              title="Aggiungi al piatto"
              onClose={close}
              actions={[{ label: 'Aggiungi', run: (m) => add({ id: String(m.id), title: mediaTitle(m), artist: m.artist, src: `/api${s.base}/media/${m.id}/audio`, length: m.length }) }]}
            />
          )}
        />
        <Messages compact />
      </div>
      {voice && <VoiceDialog onClose={() => setVoice(false)} />}
    </Page>
  )
}

export function Messages({ compact }: { compact?: boolean }) {
  const s = useStation()
  const qc = useQueryClient()
  const q = useMessages()
  const rows = q.data?.rows ?? []
  // Aperta la pagina, i messaggi contano come letti; restano evidenziati finché non si esce.
  const fresh = useRef(new Set<number>())
  for (const m of rows) if (!m.is_read) fresh.current.add(m.id)
  useEffect(() => {
    if (q.data?.unread) void api.post(s.base + '/messages/read').then(() => qc.invalidateQueries({ queryKey: [s.id, 'messages'] }))
  }, [q.data?.unread]) // eslint-disable-line
  const on = s.overview?.station.enable_messages
  return (
    <Panel title="Messaggi degli ascoltatori" flush>
      {!rows.length ? (
        <Empty title={on ? 'Nessun messaggio' : 'I messaggi sono disattivati'}>{on ? 'Quando qualcuno scrive dalla pagina pubblica, il messaggio compare qui subito.' : 'Attivali nelle impostazioni della stazione: gli ascoltatori potranno scrivere allo studio dalla pagina pubblica.'}</Empty>
      ) : (
        <ul className={cx('overflow-y-auto', compact && 'max-h-[36rem]')}>
          {rows.map((m) => (
            <li key={m.id} className={cx('flex items-start gap-3 border-b border-line/60 px-5 py-3 last:border-0', fresh.current.has(m.id) && 'bg-brand-soft/60')}>
              <div className="min-w-0 flex-1">
                <p className="text-sm">
                  <strong>{m.name || 'Anonimo'}</strong> <span className="text-[13px] text-muted">{ago(m.created_at)}</span>
                </p>
                <p className="text-sm leading-relaxed break-words">{m.text}</p>
              </div>
              <IconButton label="Elimina il messaggio" onClick={() => void api.del(`${s.base}/messages/${m.id}`).then(() => qc.invalidateQueries({ queryKey: [s.id, 'messages'] }))}>
                <Trash2 className="size-4" />
              </IconButton>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  )
}

/** Registra la voce, riascoltala, poi mandala in onda o tienila tra i brani. */
function VoiceDialog({ onClose }: { onClose: () => void }) {
  const s = useStation()
  const now = useNow(200)
  const [rec, setRec] = useState<MediaRecorder | null>(null)
  const [start, setStart] = useState(0)
  const [blob, setBlob] = useState<Blob | null>(null)
  const [url, setUrl] = useState('')
  const [title, setTitle] = useState('')
  const [when, setWhen] = useState('')
  const live = useRef<MediaRecorder | null>(null)
  useEffect(
    () => () => {
      live.current?.stream.getTracks().forEach((t) => t.stop())
    },
    [],
  )
  useEffect(() => {
    if (!blob) return
    const u = URL.createObjectURL(blob)
    setUrl(u)
    return () => URL.revokeObjectURL(u)
  }, [blob])
  if (!mixerSupported())
    return (
      <Dialog open onClose={onClose} title="Registra un intervento" size="sm">
        <Notice tone="amber">Il browser concede il microfono solo su pagine sicure: apri il gestionale con https:// oppure con http://localhost.</Notice>
      </Dialog>
    )
  const go = async () => {
    try {
      const st = await navigator.mediaDevices.getUserMedia({ audio: true })
      const r = new MediaRecorder(st)
      const parts: Blob[] = []
      r.ondataavailable = (e) => parts.push(e.data)
      r.onstop = () => {
        st.getTracks().forEach((t) => t.stop())
        setBlob(new Blob(parts, { type: r.mimeType }))
        setRec(null)
      }
      r.start()
      live.current = r
      setStart(Date.now())
      setBlob(null)
      setRec(r)
    } catch {
      toast('Il microfono non è disponibile o il permesso è stato negato.', 'error')
    }
  }
  return (
    <FormDialog
      open
      size="sm"
      title="Registra un intervento"
      onClose={onClose}
      onSubmit={async () => {
        if (!blob) throw new Error('Prima registra qualcosa')
        await api.upload(`${s.base}/voice${qs({ title, when })}`, blob)
        toast(when ? 'Intervento in coda' : 'Salvato in Musica, cartella Voci')
        onClose()
      }}
    >
      <div className="grid justify-items-center gap-3 rounded-panel bg-sunken py-6">
        {rec ? (
          <Button variant="lamp" icon={<Square className="size-4" />} onClick={() => rec.stop()}>
            Ferma, {clock((now - start) / 1000)}
          </Button>
        ) : (
          <Button variant={blob ? 'soft' : 'primary'} icon={<Mic className="size-4" />} onClick={() => void go()}>
            {blob ? 'Registra di nuovo' : 'Inizia a registrare'}
          </Button>
        )}
        {blob && !rec && <audio controls src={url} className="w-full max-w-xs" />}
      </div>
      <Field label="Titolo">
        <Input value={title} onChange={(e) => setTitle(e.target.value)} placeholder="Saluto del mattino" />
      </Field>
      <Field label="Che cosa ne faccio">
        <Select value={when} onChange={(e) => setWhen(e.target.value)}>
          <option value="">Solo salvarlo tra i brani</option>
          {s.can('broadcast') && <option value="next">In onda dopo questo brano</option>}
          {s.can('broadcast') && <option value="now">In onda subito</option>}
        </Select>
      </Field>
    </FormDialog>
  )
}
