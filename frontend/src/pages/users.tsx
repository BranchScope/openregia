import { useQuery, useQueryClient } from '@tanstack/react-query'
import { MoreVertical, Pencil, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { day } from '@/lib/format'
import { useMe } from '@/lib/station'
import type { Role, User } from '@/lib/types'
import { Button, Checkbox, ErrorBox, Field, FormDialog, Input, Loading, Menu, Notice, Page, Panel, Select, Switch, Table, Tag, confirm, toast, useAction } from '@/ui'

type Perms = { global: [string, string][]; station: [string, string][] }
// Typical roles: they fill in the boxes, which can then be adjusted.
const TEMPLATES: Record<string, string[]> = {
  [t('Live shows only')]: ['view', 'studio'],
  [t('Music editor')]: ['view', 'reports', 'media', 'playlists', 'studio'],
  [t('Station manager')]: ['view', 'reports', 'logs', 'profile', 'broadcast', 'streamers', 'mounts', 'relays', 'media', 'playlists', 'webhooks', 'podcasts', 'studio'],
  [t('View only')]: ['view', 'reports'],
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
    if (x.is_super) return t('Can do everything')
    const st = (x.stations ?? []).map((p) => `${me.stations.find((s) => s.id === p.station_id)?.name ?? t('Station {station_id}', { station_id: p.station_id })}: ${plural(p.actions.length, '{n} permission', '{n} permissions')}`)
    const gl = x.global?.length ? [t('System: {count}', { count: plural(x.global.length, '{n} permission', '{n} permissions') })] : []
    return [...gl, ...st].join(', ') || t('No permissions')
  }
  return (
    <Page title={t('Users and roles')} intro={t("A role is a set of permissions; you give each person one or more roles. DJs who broadcast with a program don't need a user: create them in the station.")}>
      {users.error && <ErrorBox error={users.error} />}
      <Panel
        flush
        title={t('Users')}
        actions={
          <Button small icon={<Plus className="size-4" />} onClick={() => setU({})}>
            {t('New user')}
          </Button>
        }
      >
        {!users.data ? (
          <Loading />
        ) : (
          <Table head={[t('Person'), t('Roles'), { label: t('Sign-in'), className: 'max-md:hidden' }, { label: t('Created'), className: 'max-md:hidden' }, '']}>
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
                    {!x.roles?.length && <span className="text-muted">{t('None: sees nothing')}</span>}
                  </span>
                </td>
                <td className="max-md:hidden">{x.two_factor ? t('Password and code') : t('Password')}</td>
                <td className="text-muted max-md:hidden">{day(x.created_at)}</td>
                <td className="text-right">
                  <Menu
                    label={t('Actions for {email}', { email: x.name || x.email })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: t('Edit'), icon: <Pencil />, onClick: () => setU(x) },
                      x.id !== me.user.id && {
                        label: t('Delete'),
                        icon: <Trash2 />,
                        danger: true,
                        onClick: async () => {
                          if (await confirm({ title: t('Delete {email}?', { email: x.name || x.email }), body: t("They won't be able to sign in any more. What they did stays in the log."), action: t('Delete'), danger: true })) await run('d', () => api.del(`/users/${x.id}`).then(again), t('User deleted'))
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
        title={t('Roles')}
        actions={
          <Button small icon={<Plus className="size-4" />} onClick={() => setR({})}>
            {t('New role')}
          </Button>
        }
      >
        {!roles.data ? (
          <Loading />
        ) : (
          <Table head={[t('Role'), t('What it can do'), t('Given to'), '']}>
            {roles.data.map((x) => (
              <tr key={x.id} className="row-hover">
                <td className="font-semibold">{x.name}</td>
                <td className="text-muted">{what(x)}</td>
                <td>{plural(x.user_count, '{n} person', '{n} people')}</td>
                <td className="text-right">
                  {!x.is_super && (
                    <Menu
                      label={t('Actions for {name}', { name: x.name })}
                      icon={<MoreVertical className="size-4" />}
                      items={[
                        { label: t('Edit'), icon: <Pencil />, onClick: () => setR(x) },
                        {
                          label: t('Delete'),
                          icon: <Trash2 />,
                          danger: true,
                          onClick: async () => {
                            if (await confirm({ title: t('Delete the role {name}?', { name: x.name }), body: x.user_count ? t('{count} these permissions.', { count: plural(x.user_count, '{n} person loses', '{n} people lose') }) : undefined, action: t('Delete'), danger: true })) await run('d', () => api.del(`/roles/${x.id}`).then(again), t('Role deleted'))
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
      title={u.id ? t('Edit {email}', { email: u.name || u.email }) : t('New user')}
      action={u.id ? t('Save') : t('Create the user')}
      onClose={onClose}
      onSubmit={async () => {
        const b = { name, email, password, role_ids: ids, disable_2fa: no2fa }
        await (u.id ? api.put(`/users/${u.id}`, b) : api.post('/users', b))
        toast(u.id ? t('User updated') : t('User created'))
        again()
        onClose()
      }}
    >
      <Field label={t('Name')}>
        <Input autoFocus value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field label={t('Email')}>
        <Input type="email" required value={email} onChange={(e) => setEmail(e.target.value)} />
      </Field>
      <Field label={u.id ? t('New password') : t('Password')} help={u.id ? t("Empty: the previous one is kept. If you change it, they're signed out everywhere.") : t('At least 8 characters. They can change it from their profile.')}>
        <Input type="password" autoComplete="new-password" minLength={8} required={!u.id} value={password} onChange={(e) => setPassword(e.target.value)} />
      </Field>
      <fieldset className="grid gap-2">
        <legend className="mb-2 text-sm font-semibold">{t('Roles')}</legend>
        {roles.map((r) => (
          <Checkbox key={r.id} label={r.name} disabled={r.is_super && !me.user.is_admin} checked={ids.includes(r.id)} onChange={(v) => setIds(v ? [...ids, r.id] : ids.filter((x) => x !== r.id))} />
        ))}
      </fieldset>
      {!ids.length && <Notice tone="neutral">{t("Without roles they can sign in but don't see any station.")}</Notice>}
      {u.two_factor && <Switch checked={no2fa} onChange={setNo2fa} label={t('Turn off two-step verification')} help={t('If they lost their phone.')} />}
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
    // Without "view" the other permissions are useless, so this keeps things consistent.
    const next = on ? [...new Set([...cur, 'view', a])] : a === 'view' ? [] : cur.filter((x) => x !== a)
    setSt({ ...st, [id]: next })
  }
  return (
    <FormDialog
      open
      size="lg"
      title={r.id ? t('Edit {name}', { name: r.name }) : t('New role')}
      action={r.id ? t('Save') : t('Create the role')}
      onClose={onClose}
      onSubmit={async () => {
        const b = { name, global, stations: Object.entries(st).filter(([, a]) => a.length).map(([id, actions]) => ({ station_id: Number(id), actions })) }
        await (r.id ? api.put(`/roles/${r.id}`, b) : api.post('/roles', b))
        toast(t('Role saved'))
        again()
        onClose()
      }}
    >
      <Field label={t('Role name')}>
        <Input autoFocus required placeholder={t('Editorial team')} value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <div className="grid gap-2">
        <p className="text-sm font-semibold">{t('In the stations')}</p>
        {me.stations.map((s) => (
          <details key={s.id} open={open === s.id} onToggle={(e) => (e.currentTarget as HTMLDetailsElement).open && setOpen(s.id)} className="rounded-ctl border border-line">
            <summary className="flex cursor-pointer items-center justify-between gap-3 px-4 py-2.5 text-sm">
              <span className="font-semibold">{s.name}</span>
              <span className="text-muted">{st[s.id]?.length ? plural(st[s.id].length, '{n} permission', '{n} permissions') : t('No access')}</span>
            </summary>
            <div className="grid gap-3 border-t border-line p-4">
              <Select aria-label={t('Start from a template for {name}', { name: s.name })} value="" onChange={(e) => e.target.value && setSt({ ...st, [s.id]: TEMPLATES[e.target.value] })}>
                <option value="">{t('Start from a template…')}</option>
                {Object.keys(TEMPLATES).map((name) => (
                  <option key={name}>{name}</option>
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
        <legend className="mb-2 text-sm font-semibold">{t('Across the whole system')}</legend>
        {perms.global.map(([k, l]) => (
          <Checkbox key={k} label={l} disabled={!me.global.includes(k)} checked={global.includes(k)} onChange={(v) => setGlobal(v ? [...global, k] : global.filter((x) => x !== k))} />
        ))}
      </fieldset>
    </FormDialog>
  )
}
