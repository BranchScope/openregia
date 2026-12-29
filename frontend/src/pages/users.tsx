import { useQuery, useQueryClient } from '@tanstack/react-query'
import { MoreVertical, Pencil, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { day, plural } from '@/lib/format'
import { useMe } from '@/lib/station'
import type { Role, User } from '@/lib/types'
import { Button, Checkbox, ErrorBox, Field, FormDialog, Input, Loading, Menu, Notice, Page, Panel, Select, Switch, Table, Tag, confirm, toast, useAction } from '@/ui'

type Perms = { global: [string, string][]; station: [string, string][] }
// Ruoli tipici: riempiono le caselle, poi si ritoccano.
const TEMPLATES: Record<string, string[]> = {
  'Solo diretta': ['view', 'studio'],
  'Redazione musicale': ['view', 'reports', 'media', 'playlists', 'studio'],
  'Responsabile della stazione': ['view', 'reports', 'logs', 'profile', 'broadcast', 'streamers', 'mounts', 'relays', 'media', 'playlists', 'webhooks', 'podcasts', 'studio'],
  'Solo consultazione': ['view', 'reports'],
}

export function UsersPage() {
  const qc = useQueryClient()
  const me = useMe().data!
  const { run } = useAction()
  const users = useQuery({ queryKey: ['users'], queryFn: () => api.get<User[]>('/users') })
  const roles = useQuery({ queryKey: ['roles'], queryFn: () => api.get<Role[]>('/roles') })
  const perms = useQuery({ queryKey: ['permissions'], staleTime: Infinity, queryFn: () => api.get<Perms>('/permissions') })
  const [u, setU] = useState<Partial<User> | null>(null)
  const [r, setR] = useState<Partial<Role> | null>(null)
  const again = () => {
    void qc.invalidateQueries({ queryKey: ['users'] })
    void qc.invalidateQueries({ queryKey: ['roles'] })
    void qc.invalidateQueries({ queryKey: ['me'] })
  }
  const what = (x: Role) => {
    if (x.is_super) return 'Può fare tutto'
    const st = (x.stations ?? []).map((p) => `${me.stations.find((s) => s.id === p.station_id)?.name ?? `Stazione ${p.station_id}`}: ${plural(p.actions.length, 'permesso', 'permessi')}`)
    const gl = x.global?.length ? [`Sistema: ${plural(x.global.length, 'permesso', 'permessi')}`] : []
    return [...gl, ...st].join(', ') || 'Nessun permesso'
  }
  return (
    <Page title="Utenti e ruoli" intro="Un ruolo raccoglie dei permessi; a ogni persona assegni uno o più ruoli. I DJ che trasmettono con un programma non hanno bisogno di un utente: si creano nella stazione.">
      {users.error && <ErrorBox error={users.error} />}
      <Panel
        flush
        title="Utenti"
        actions={
          <Button small icon={<Plus className="size-4" />} onClick={() => setU({})}>
            Nuovo utente
          </Button>
        }
      >
        {!users.data ? (
          <Loading />
        ) : (
          <Table head={['Persona', 'Ruoli', { label: 'Accesso', className: 'max-md:hidden' }, { label: 'Creato', className: 'max-md:hidden' }, '']}>
            {users.data.map((x) => (
              <tr key={x.id} className="row-hover">
                <td>
                  <p className="font-semibold">{x.name || x.email}</p>
                  {x.name && <p className="text-[13px] text-muted">{x.email}</p>}
                </td>
                <td>
                  <span className="flex flex-wrap gap-1.5">
                    {(x.roles ?? []).map((y) => (
                      <Tag key={y.id} tone={y.is_super ? 'brand' : undefined}>
                        {y.name}
                      </Tag>
                    ))}
                    {!x.roles?.length && <span className="text-muted">Nessuno: non vede niente</span>}
                  </span>
                </td>
                <td className="max-md:hidden">{x.two_factor ? 'Password e codice' : 'Password'}</td>
                <td className="text-muted max-md:hidden">{day(x.created_at)}</td>
                <td className="text-right">
                  <Menu
                    label={`Azioni per ${x.name || x.email}`}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: 'Modifica', icon: <Pencil />, onClick: () => setU(x) },
                      x.id !== me.user.id && {
                        label: 'Elimina',
                        icon: <Trash2 />,
                        danger: true,
                        onClick: async () => {
                          if (await confirm({ title: `Eliminare ${x.name || x.email}?`, body: 'Non potrà più entrare. Quello che ha fatto resta nel registro.', action: 'Elimina', danger: true })) await run('d', () => api.del(`/users/${x.id}`).then(again), 'Utente eliminato')
                        },
                      },
                    ]}
                  />
                </td>
              </tr>
            ))}
          </Table>
        )}
      </Panel>
      <Panel
        flush
        title="Ruoli"
        actions={
          <Button small icon={<Plus className="size-4" />} onClick={() => setR({})}>
            Nuovo ruolo
          </Button>
        }
      >
        {!roles.data ? (
          <Loading />
        ) : (
          <Table head={['Ruolo', 'Cosa può fare', 'Assegnato a', '']}>
            {roles.data.map((x) => (
              <tr key={x.id} className="row-hover">
                <td className="font-semibold">{x.name}</td>
                <td className="text-muted">{what(x)}</td>
                <td>{plural(x.user_count, 'persona', 'persone')}</td>
                <td className="text-right">
                  {!x.is_super && (
                    <Menu
                      label={`Azioni per ${x.name}`}
                      icon={<MoreVertical className="size-4" />}
                      items={[
                        { label: 'Modifica', icon: <Pencil />, onClick: () => setR(x) },
                        {
                          label: 'Elimina',
                          icon: <Trash2 />,
                          danger: true,
                          onClick: async () => {
                            if (await confirm({ title: `Eliminare il ruolo ${x.name}?`, body: x.user_count ? `${plural(x.user_count, 'persona perde', 'persone perdono')} questi permessi.` : undefined, action: 'Elimina', danger: true })) await run('d', () => api.del(`/roles/${x.id}`).then(again), 'Ruolo eliminato')
                          },
                        },
                      ]}
                    />
                  )}
                </td>
              </tr>
            ))}
          </Table>
        )}
      </Panel>
      {u && roles.data && <UserForm u={u} roles={roles.data} onClose={() => setU(null)} again={again} />}
      {r && perms.data && <RoleForm r={r} perms={perms.data} onClose={() => setR(null)} again={again} />}
    </Page>
  )
}

function UserForm({ u, roles, onClose, again }: { u: Partial<User>; roles: Role[]; onClose: () => void; again: () => void }) {
  const me = useMe().data!
  const [name, setName] = useState(u.name ?? '')
  const [email, setEmail] = useState(u.email ?? '')
  const [password, setPassword] = useState('')
  const [ids, setIds] = useState<number[]>((u.roles ?? []).map((r) => r.id))
  const [no2fa, setNo2fa] = useState(false)
  return (
    <FormDialog
      open
      title={u.id ? `Modifica ${u.name || u.email}` : 'Nuovo utente'}
      action={u.id ? 'Salva' : 'Crea l’utente'}
      onClose={onClose}
      onSubmit={async () => {
        const b = { name, email, password, role_ids: ids, disable_2fa: no2fa }
        await (u.id ? api.put(`/users/${u.id}`, b) : api.post('/users', b))
        toast(u.id ? 'Utente aggiornato' : 'Utente creato')
        again()
        onClose()
      }}
    >
      <Field label="Nome">
        <Input autoFocus value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field label="Email">
        <Input type="email" required value={email} onChange={(e) => setEmail(e.target.value)} />
      </Field>
      <Field label={u.id ? 'Nuova password' : 'Password'} help={u.id ? 'Vuota: resta quella di prima. Se la cambi, viene scollegato ovunque.' : 'Almeno 8 caratteri. Potrà cambiarla dal proprio profilo.'}>
        <Input type="password" autoComplete="new-password" minLength={8} required={!u.id} value={password} onChange={(e) => setPassword(e.target.value)} />
      </Field>
      <fieldset className="grid gap-2">
        <legend className="mb-2 text-sm font-semibold">Ruoli</legend>
        {roles.map((r) => (
          <Checkbox key={r.id} label={r.name} disabled={r.is_super && !me.user.is_admin} checked={ids.includes(r.id)} onChange={(v) => setIds(v ? [...ids, r.id] : ids.filter((x) => x !== r.id))} />
        ))}
      </fieldset>
      {!ids.length && <Notice tone="neutral">Senza ruoli può entrare ma non vede nessuna stazione.</Notice>}
      {u.two_factor && <Switch checked={no2fa} onChange={setNo2fa} label="Disattiva la verifica in due passaggi" help="Se ha perso il telefono." />}
    </FormDialog>
  )
}

function RoleForm({ r, perms, onClose, again }: { r: Partial<Role>; perms: Perms; onClose: () => void; again: () => void }) {
  const me = useMe().data!
  const [name, setName] = useState(r.name ?? '')
  const [global, setGlobal] = useState<string[]>(r.global ?? [])
  const [st, setSt] = useState<Record<number, string[]>>(() => Object.fromEntries((r.stations ?? []).map((p) => [p.station_id, p.actions])))
  const [open, setOpen] = useState<number | null>(me.stations.length === 1 ? me.stations[0].id : null)
  const flip = (id: number, a: string, on: boolean) => {
    const cur = st[id] ?? []
    // Senza "vedere" gli altri permessi non servono a niente: si tiene in ordine da solo.
    const next = on ? [...new Set([...cur, 'view', a])] : a === 'view' ? [] : cur.filter((x) => x !== a)
    setSt({ ...st, [id]: next })
  }
  return (
    <FormDialog
      open
      size="lg"
      title={r.id ? `Modifica ${r.name}` : 'Nuovo ruolo'}
      action={r.id ? 'Salva' : 'Crea il ruolo'}
      onClose={onClose}
      onSubmit={async () => {
        const b = { name, global, stations: Object.entries(st).filter(([, a]) => a.length).map(([id, actions]) => ({ station_id: Number(id), actions })) }
        await (r.id ? api.put(`/roles/${r.id}`, b) : api.post('/roles', b))
        toast('Ruolo salvato')
        again()
        onClose()
      }}
    >
      <Field label="Nome del ruolo">
        <Input autoFocus required placeholder="Redazione" value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <div className="grid gap-2">
        <p className="text-sm font-semibold">Nelle stazioni</p>
        {me.stations.map((s) => (
          <details key={s.id} open={open === s.id} onToggle={(e) => (e.currentTarget as HTMLDetailsElement).open && setOpen(s.id)} className="rounded-ctl border border-line">
            <summary className="flex cursor-pointer items-center justify-between gap-3 px-4 py-2.5 text-sm">
              <span className="font-semibold">{s.name}</span>
              <span className="text-muted">{st[s.id]?.length ? plural(st[s.id].length, 'permesso', 'permessi') : 'Nessun accesso'}</span>
            </summary>
            <div className="grid gap-3 border-t border-line p-4">
              <Select aria-label={`Parti da un modello per ${s.name}`} value="" onChange={(e) => e.target.value && setSt({ ...st, [s.id]: TEMPLATES[e.target.value] })}>
                <option value="">Parti da un modello…</option>
                {Object.keys(TEMPLATES).map((t) => (
                  <option key={t}>{t}</option>
                ))}
              </Select>
              <div className="grid gap-2 sm:grid-cols-2">
                {perms.station.map(([k, l]) => (
                  <Checkbox key={k} label={l} checked={!!st[s.id]?.includes(k)} onChange={(v) => flip(s.id, k, v)} />
                ))}
              </div>
            </div>
          </details>
        ))}
      </div>
      <fieldset className="grid gap-2 sm:grid-cols-2">
        <legend className="mb-2 text-sm font-semibold">In tutto il sistema</legend>
        {perms.global.map(([k, l]) => (
          <Checkbox key={k} label={l} disabled={!me.global.includes(k)} checked={global.includes(k)} onChange={(v) => setGlobal(v ? [...global, k] : global.filter((x) => x !== k))} />
        ))}
      </fieldset>
    </FormDialog>
  )
}
