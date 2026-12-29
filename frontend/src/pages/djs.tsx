import { useQuery, useQueryClient } from '@tanstack/react-query'
import { AudioLines, Download, MoreVertical, Pause, Pencil, Play, Plus, Trash2, Upload, UserRound } from 'lucide-react'
import { useState } from 'react'
import { api, qs } from '@/lib/api'
import { bytes, dateTime, span } from '@/lib/format'
import { preview, usePreview } from '@/lib/player'
import { useNow, useStation } from '@/lib/station'
import type { LiveSession, Streamer } from '@/lib/types'
import { Art, Button, CopyText, Empty, ErrorBox, Field, FilePick, FormDialog, IconButton, Input, LinkButton, Loading, Menu, Notice, Page, Pager, Panel, Switch, Table, Tag, Textarea, confirm, toast, useAction, useForm } from '@/ui'
import { ScheduleEditor, slotText } from '@/ui/schedule-editor'

export function DjsPage() {
  const s = useStation()
  const qc = useQueryClient()
  const now = useNow(10_000)
  const { run } = useAction()
  const q = useQuery({ queryKey: [s.id, 'streamers'], queryFn: () => api.get<Streamer[]>(s.base + '/streamers') })
  const [edit, setEdit] = useState<Partial<Streamer> | null>(null)
  const can = s.can('streamers')
  const again = () => {
    for (const k of ['streamers', 'calendar', 'health']) void qc.invalidateQueries({ queryKey: [s.id, k] })
  }
  const live = s.overview?.live
  const short = s.overview?.station.short_name
  return (
    <Page
      title="DJ e registrazioni"
      intro="Ogni DJ ha le sue credenziali. Quando si collega, la programmazione lascia il posto alla diretta e poi riprende da sola."
      actions={
        <>
          {s.can('studio') && <LinkButton to={s.link('studio')}>Vai in diretta dal browser</LinkButton>}
          {can && (
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({})}>
              Nuovo DJ
            </Button>
          )}
        </>
      }
    >
      {s.overview && !s.overview.station.enable_streamers && (
        <Notice tone="amber" action={s.can('profile') && <LinkButton small to={s.link('impostazioni')}>Apri le impostazioni</LinkButton>}>
          Le dirette sono disattivate per questa stazione: i DJ non possono collegarsi.
        </Notice>
      )}
      {live && (
        <Notice tone="lamp">
          <strong>{live.name} è in diretta</strong> da {span((now - new Date(live.started_at).getTime()) / 1000)}
          {live.client && `, con ${live.client}`}. {live.recording && 'La diretta viene registrata.'}
        </Notice>
      )}
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      <Panel flush>
        {q.isLoading ? (
          <Loading />
        ) : !q.data?.length ? (
          <Empty title="Nessun DJ" icon={<UserRound />}>
            Crea le credenziali per chi trasmetterà con BUTT, Mixxx, SAM Broadcaster o un altro programma. Dal browser si può andare in diretta senza installare nulla.
          </Empty>
        ) : (
          <Table head={['DJ', { label: 'Quando può collegarsi', className: 'max-md:hidden' }, 'Stato', '']}>
            {q.data.map((d) => {
              const blocked = d.blocked_until && new Date(d.blocked_until).getTime() > now
              return (
                <tr key={d.id} className="row-hover">
                  <td>
                    <div className="flex items-center gap-3">
                      <Art src={d.art_updated_at ? `/api/public/${short}/streamer-art/${d.id}?v=${d.art_updated_at}` : undefined} name={d.display_name || d.username} className="size-10 rounded-full" />
                      <div>
                        <p className="font-semibold">{d.display_name || d.username}</p>
                        <p className="text-[13px] text-muted">{d.username}</p>
                      </div>
                    </div>
                  </td>
                  <td className="max-w-80 text-muted max-md:hidden">{d.enforce_schedule ? d.schedule?.length ? d.schedule.map((x, i) => <div key={i}>{slotText(x)}</div>) : 'Mai: manca una fascia oraria' : 'Quando vuole'}</td>
                  <td>{live?.streamer_id === d.id ? <Tag tone="lamp">In diretta</Tag> : !d.is_active ? <Tag>Disattivato</Tag> : blocked ? <Tag tone="amber">Bloccato fino alle {new Date(d.blocked_until!).toLocaleTimeString('it-IT', { hour: '2-digit', minute: '2-digit' })}</Tag> : <Tag tone="ok">Attivo</Tag>}</td>
                  <td className="text-right">
                    {can && (
                      <Menu
                        label={`Azioni per ${d.display_name || d.username}`}
                        icon={<MoreVertical className="size-4" />}
                        items={[
                          { label: 'Modifica', icon: <Pencil />, onClick: () => setEdit(d) },
                          {
                            label: 'Elimina',
                            icon: <Trash2 />,
                            danger: true,
                            onClick: async () => {
                              if (await confirm({ title: `Eliminare ${d.display_name || d.username}?`, body: 'Non potrà più collegarsi. Le registrazioni delle sue dirette restano.', action: 'Elimina', danger: true })) await run('d', () => api.del(`${s.base}/streamers/${d.id}`).then(again), 'DJ eliminato')
                            },
                          },
                        ]}
                      />
                    )}
                  </td>
                </tr>
              )
            })}
          </Table>
        )}
      </Panel>
      <Connect />
      {s.can('reports') && <Recordings />}
      {edit && <DjForm d={edit} onClose={() => setEdit(null)} again={again} />}
    </Page>
  )
}

function DjForm({ d, onClose, again }: { d: Partial<Streamer>; onClose: () => void; again: () => void }) {
  const s = useStation()
  const f = useForm<Partial<Streamer>>({ username: '', display_name: '', comments: '', is_active: true, enforce_schedule: false, schedule: [], ...d, password: '' })
  const [pic, setPic] = useState<File | null>(null)
  return (
    <FormDialog
      open
      size="lg"
      title={d.id ? `Modifica ${d.display_name || d.username}` : 'Nuovo DJ'}
      onClose={onClose}
      onSubmit={async () => {
        const r = d.id ? await api.put(`${s.base}/streamers/${d.id}`, f.v) : await api.post(s.base + '/streamers', f.v)
        if (pic) await api.upload(`${s.base}/streamers/${r.id}/art`, pic).catch((e) => toast(e.message, 'error'))
        again()
        onClose()
      }}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="Nome in onda" help="Quello che leggono gli ascoltatori.">
          <Input autoFocus {...f.text('display_name')} />
        </Field>
        <Field label="Nome utente">
          <Input required autoComplete="off" {...f.text('username')} />
        </Field>
        <Field label="Password" help={d.id ? 'Lascia vuoto per non cambiarla.' : 'Almeno 6 caratteri, senza virgole né due punti.'}>
          <Input type="password" autoComplete="new-password" required={!d.id} {...f.text('password')} />
        </Field>
        <div className="grid content-start gap-1.5">
          <span className="text-sm font-semibold">Foto</span>
          <span className="justify-self-start">
            <FilePick accept="image/*" onFiles={(x) => setPic(x[0])}>
              <Upload className="size-4" />
              {pic ? pic.name.slice(0, 24) : d.art_updated_at ? 'Cambia foto' : 'Scegli una foto'}
            </FilePick>
          </span>
        </div>
      </div>
      <Switch {...f.flag('is_active')} label="Può collegarsi" />
      <Switch {...f.flag('enforce_schedule')} label="Solo negli orari stabiliti" help="Fuori orario il collegamento viene rifiutato, e a fine fascia la diretta si chiude." />
      <div className="grid gap-2">
        <p className="text-sm font-semibold">Orari</p>
        <p className="text-[13px] text-muted">Compaiono nel palinsesto, anche se il collegamento è libero.</p>
        <ScheduleEditor dj value={f.v.schedule ?? []} onChange={(x) => f.set('schedule', x)} />
      </div>
      <Field label="Note">
        <Textarea {...f.text('comments')} />
      </Field>
    </FormDialog>
  )
}

function Connect() {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'connection'], queryFn: () => api.get<{ stream_port: string; shoutcast_port: string; mount: string }>(s.base + '/connection') })
  const c = q.data
  if (!c) return null
  const rows: [string, string, string][] = [
    ['Server', location.hostname, location.hostname],
    ['Porta', c.stream_port, c.shoutcast_port],
    ['Punto di innesto (mount)', c.mount, 'non serve'],
    ['Nome utente', 'quello del DJ', 'non serve'],
    ['Password', 'quella del DJ', 'nomeutente:password'],
  ]
  return (
    <Panel title="Collegare un programma" flush>
      <p className="px-5 pb-2 text-sm text-muted">Scegli «Icecast» se il programma lo permette. «Shoutcast v1» serve solo per quelli più vecchi. MP3, AAC, Ogg Vorbis, Opus e FLAC vanno tutti bene.</p>
      <Table head={['Campo', 'Icecast (consigliato)', 'Shoutcast v1']}>
        {rows.map(([k, a, b]) => (
          <tr key={k}>
            <td className="text-muted">{k}</td>
            <td>{/quell/.test(a) ? a : <CopyText text={a} label={`Copia ${k}`} />}</td>
            <td>{/non serve/.test(b) ? <span className="text-muted">{b}</span> : b.includes('password') ? <code className="font-sans text-[13px]">{b}</code> : <CopyText text={b} label={`Copia ${k}`} />}</td>
          </tr>
        ))}
      </Table>
    </Panel>
  )
}

function Recordings() {
  const s = useStation()
  const qc = useQueryClient()
  const pv = usePreview()
  const { run } = useAction()
  const [offset, setOffset] = useState(0)
  const q = useQuery({ queryKey: [s.id, 'broadcasts', offset], queryFn: () => api.get<{ total: number; rows: LiveSession[] }>(`${s.base}/broadcasts${qs({ limit: 20, offset })}`) })
  const can = s.can('streamers')
  const tz = s.overview?.station.timezone
  const rec = s.overview?.station.broadcast.record_streams
  return (
    <Panel title="Dirette passate" flush>
      {!rec && <p className="px-5 pb-2 text-sm text-muted">La registrazione automatica è spenta: si attiva nelle impostazioni audio.</p>}
      {!q.data ? (
        <Loading />
      ) : !q.data.rows.length ? (
        <Empty title="Ancora nessuna diretta" icon={<AudioLines />}>
          Qui trovi chi ha trasmesso, quando e per quanto, con la registrazione da riascoltare.
        </Empty>
      ) : (
        <Table head={['Quando', 'DJ', 'Durata', { label: 'Programma', className: 'max-md:hidden' }, 'Registrazione', '']}>
          {q.data.rows.map((l) => {
            const src = `/api${s.base}/broadcasts/${l.id}/audio`
            const name = l.streamer?.display_name || l.streamer?.username || 'DJ eliminato'
            return (
              <tr key={l.id}>
                <td className="num whitespace-nowrap">{dateTime(l.started_at, tz)}</td>
                <td className="font-medium">{name}</td>
                <td className="num whitespace-nowrap">{l.ended_at ? span((+new Date(l.ended_at) - +new Date(l.started_at)) / 1000) : <Tag tone="lamp">In corso</Tag>}</td>
                <td className="max-w-48 truncate text-muted max-md:hidden">{l.client}</td>
                <td>
                  {l.recording_path && l.ended_at ? (
                    can ? (
                      <span className="flex items-center gap-1">
                        <IconButton label={pv.is(src) ? 'Pausa' : 'Ascolta'} onClick={() => preview.toggle({ src, title: `${name}, ${dateTime(l.started_at, tz)}` })}>
                          {pv.is(src) ? <Pause className="size-4" /> : <Play className="size-4" />}
                        </IconButton>
                        <IconButton label="Scarica" onClick={() => (location.href = src + '?download=1')}>
                          <Download className="size-4" />
                        </IconButton>
                        <span className="num text-[13px] text-muted">{bytes(l.recording_size)}</span>
                      </span>
                    ) : (
                      bytes(l.recording_size)
                    )
                  ) : (
                    <span className="text-muted">no</span>
                  )}
                </td>
                <td className="text-right">
                  {can && l.ended_at && (
                    <IconButton
                      label="Elimina"
                      onClick={async () => {
                        if (await confirm({ title: 'Eliminare questa diretta?', body: l.recording_path ? 'Anche la registrazione viene cancellata. Non si può annullare.' : undefined, action: 'Elimina', danger: true })) await run('d', () => api.del(`${s.base}/broadcasts/${l.id}`).then(() => qc.invalidateQueries({ queryKey: [s.id, 'broadcasts'] })))
                      }}
                    >
                      <Trash2 className="size-4" />
                    </IconButton>
                  )}
                </td>
              </tr>
            )
          })}
        </Table>
      )}
      {q.data && <Pager total={q.data.total} limit={20} offset={offset} onChange={setOffset} />}
    </Panel>
  )
}
