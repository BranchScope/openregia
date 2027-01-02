import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Clock, Copy, MoreVertical, Pencil, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useOpen } from '@/lib/open'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { day } from '@/lib/format'
import { useMe } from '@/lib/station'
import type { Role, Span, User } from '@/lib/types'
import { Button, Checkbox, Dialog, ErrorBox, Field, FormDialog, Input, Loading, Menu, Notice, Page, Panel, Select, Switch, Table, Tag, confirm, copy, toast, useAction } from '@/ui'
import { SpanPicker, spanText } from '@/ui/span'
import { WhoComesIn } from './who-comes-in'

type Perms = { global: [string, string][]; station: [string, string][] }
// Typical roles: they fill in the boxes, which can then be adjusted.
const TEMPLATES: Record<string, string[]> = {
  [t('live_shows_only')]: ['view', 'studio'],
  [t('music_editor')]: ['view', 'reports', 'media', 'playlists', 'studio'],
  [t('station_manager')]: ['view', 'reports', 'logs', 'profile', 'broadcast', 'streamers', 'mounts', 'relays', 'media', 'playlists', 'webhooks', 'podcasts', 'studio', 'room'],
  [t('only_the_listeners_room')]: ['room'],
  [t('view_only')]: ['view', 'reports'],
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
  const [fresh, setFresh] = useState<Fresh | null>(null)
  useOpen(users.data, setU)
  const again = () => {
    void qc.invalidateQueries({ queryKey: ['users'] })
    void qc.invalidateQueries({ queryKey: ['roles'] })
    void qc.invalidateQueries({ queryKey: ['me'] })
  }
  const what = (x: Role) => {
    if (x.is_super) return t('can_do_everything')
    const st = (x.stations ?? []).map((p) => `${me.stations.find((s) => s.id === p.station_id)?.name ?? t('station_station_id', { station_id: p.station_id })}: ${plural(p.actions.length, 'n_permissions')}`)
    const gl = x.global?.length ? [t('system_count', { count: plural(x.global.length, 'n_permissions') })] : []
    return [...gl, ...st].join(', ') || t('no_permissions')
  }
  return (
    <Page title={t('users_and_roles')} intro={t('a_role_is_a_set')}>
      {users.error && <ErrorBox error={users.error} />}
      <Panel
        flush
        title={t('users')}
        actions={
          <Button small icon={<Plus className="size-4" />} onClick={() => setU({})}>
            {t('new_user')}
          </Button>
        }
      >
        {!users.data ? (
          <Loading />
        ) : (
          <Table head={[t('person'), t('roles'), { label: t('sign_in_noun'), className: 'max-md:hidden' }, { label: t('created'), className: 'max-md:hidden' }, '']}>
            {users.data.map((x) => (
              <tr key={x.id} className="row-hover">
                <td>
                  <p className="font-semibold">{x.name || x.email}</p>
                  {x.name && <p className="text-note text-muted">{x.email}</p>}
                </td>
                <td>
                  <span className="flex flex-wrap gap-1.5">
                    {(x.roles ?? []).map((y) => (
                      <Tag key={y.id} tone={y.is_super ? 'brand' : undefined} title={spanText(x.access?.[y.id] ?? {}) || undefined}>
                        {y.name}
                        {x.access?.[y.id] && <Clock className="size-3" aria-label={spanText(x.access[y.id])} />}
                      </Tag>
                    ))}
                    {!x.roles?.length && <span className="text-muted">{t('none_sees_nothing')}</span>}
                  </span>
                </td>
                <td className="max-md:hidden">{x.two_factor ? t('password_and_code') : t('password')}</td>
                <td className="text-muted max-md:hidden">{day(x.created_at)}</td>
                <td className="text-right">
                  <Menu
                    label={t('actions_for_email', { email: x.name || x.email })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: t('edit'), icon: <Pencil />, onClick: () => setU(x) },
                      x.id !== me.user.id && {
                        label: t('delete'),
                        icon: <Trash2 />,
                        danger: true,
                        onClick: async () => {
                          if (await confirm({ title: t('delete_email', { email: x.name || x.email }), body: t('they_wont_be_able_to_sign'), action: t('delete'), danger: true })) await run('d', () => api.del(`/users/${x.id}`).then(again), t('user_deleted'))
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
        title={t('roles')}
        actions={
          <Button small icon={<Plus className="size-4" />} onClick={() => setR({})}>
            {t('new_role')}
          </Button>
        }
      >
        {!roles.data ? (
          <Loading />
        ) : (
          <Table head={[t('role'), t('what_it_can_do'), t('given_to'), '']}>
            {roles.data.map((x) => (
              <tr key={x.id} className="row-hover">
                <td className="font-semibold">{x.name}</td>
                <td className="text-muted">{what(x)}</td>
                <td>{plural(x.user_count, 'n_people')}</td>
                <td className="text-right">
                  {!x.is_super && (
                    <Menu
                      label={t('actions_for_name', { name: x.name })}
                      icon={<MoreVertical className="size-4" />}
                      items={[
                        { label: t('edit'), icon: <Pencil />, onClick: () => setR(x) },
                        {
                          label: t('delete'),
                          icon: <Trash2 />,
                          danger: true,
                          onClick: async () => {
                            if (await confirm({ title: t('delete_the_role_name', { name: x.name }), body: x.user_count ? t('count_these_permissions', { count: plural(x.user_count, 'n_people_lose') }) : undefined, action: t('delete'), danger: true })) await run('d', () => api.del(`/roles/${x.id}`).then(again), t('role_deleted'))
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
      <WhoComesIn />
      {u && roles.data && <UserForm u={u} roles={roles.data} perms={perms.data} onClose={() => setU(null)} again={again} onNew={setFresh} />}
      {fresh && <HowToSignIn {...fresh} onClose={() => setFresh(null)} />}
      {r && perms.data && <RoleForm r={r} perms={perms.data} onClose={() => setR(null)} again={again} />}
    </Page>
  )
}

type Fresh = { name: string; email: string; password: string }

/** What somebody who was just added needs, in one message. The password is known only now. */
function HowToSignIn({ name, email, password, onClose }: Fresh & { onClose: () => void }) {
  const rows = [
    [t('address'), location.origin + '/login'],
    [t('email'), email],
    [t('password'), password],
  ]
  return (
    <Dialog
      open
      size="sm"
      title={t('how_name_signs_in', { name: name || email })}
      onClose={onClose}
      footer={
        <Button variant="primary" icon={<Copy className="size-4" />} onClick={() => void copy(rows.map((x) => x.join(': ')).join('\n')).then(() => toast(t('copied')))}>
          {t('copy_it_all')}
        </Button>
      }
    >
      <div className="grid gap-4 text-sm">
        <p className="text-muted">{t('send_this_now_the_password_is_not_shown_again')}</p>
        <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2">
          {rows.map(([k, v]) => (
            <div key={k} className="contents">
              <dt className="text-muted">{k}</dt>
              <dd className="font-semibold break-all">{v}</dd>
            </div>
          ))}
        </dl>
      </div>
    </Dialog>
  )
}

function UserForm({ u, roles, perms, onClose, again, onNew }: { u: Partial<User>; roles: Role[]; perms?: Perms; onClose: () => void; again: () => void; onNew: (x: Fresh) => void }) {
  const me = useMe().data!
  const [name, setName] = useState(u.name ?? '')
  const [email, setEmail] = useState(u.email ?? '')
  const [password, setPassword] = useState('')
  const [ids, setIds] = useState<number[]>((u.roles ?? []).map((r) => r.id))
  const [access, setAccess] = useState<Record<number, Span>>(u.access ?? {})
  const [no2fa, setNo2fa] = useState(false)
  const [role, setRole] = useState(false)
  return (
    <>
      <FormDialog
        open
        title={u.id ? t('edit_email', { email: u.name || u.email }) : t('new_user')}
        action={u.id ? t('save') : t('create_the_user')}
        onClose={onClose}
        onSubmit={async () => {
          const b = { name, email, password, role_ids: ids, access: Object.fromEntries(ids.filter((id) => access[id]?.from || access[id]?.until).map((id) => [id, access[id]])), disable_2fa: no2fa }
          await (u.id ? api.put(`/users/${u.id}`, b) : api.post('/users', b))
          toast(u.id ? t('user_updated') : t('user_created'))
          again()
          onClose()
          if (!u.id) onNew({ name, email, password })
        }}
      >
        <Field label={t('name')}>
          <Input autoFocus value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field label={t('email')}>
          <Input type="email" required value={email} onChange={(e) => setEmail(e.target.value)} />
        </Field>
        <Field label={u.id ? t('new_password') : t('password')} help={u.id ? t('empty_the_previous_one_is_kept_if_you') : t('at_least_8_characters_they_can')}>
          <Input autoComplete="off" spellCheck={false} minLength={8} required={!u.id} value={password} onChange={(e) => setPassword(e.target.value)} />
        </Field>
        <fieldset className="grid gap-2">
          <legend className="mb-2 text-sm font-semibold">{t('roles')}</legend>
          {roles.map((r) => (
            <div key={r.id} className="grid gap-2">
              <Checkbox label={r.name} disabled={r.is_super && !me.user.is_admin} checked={ids.includes(r.id)} onChange={(v) => setIds(v ? [...ids, r.id] : ids.filter((x) => x !== r.id))} />
              {ids.includes(r.id) && (
                <div className="border-l-2 border-line pl-4">
                  <SpanPicker label={t('when_name_counts', { name: r.name })} value={access[r.id] ?? {}} onChange={(x) => setAccess({ ...access, [r.id]: x })} />
                </div>
              )}
            </div>
          ))}
          {perms && (
            <Button small className="justify-self-start" icon={<Plus className="size-4" />} onClick={() => setRole(true)}>
              {t('new_role')}
            </Button>
          )}
        </fieldset>
        {!ids.length && <Notice tone="neutral">{t('without_roles_they_can_sign')}</Notice>}
        {u.two_factor && <Switch checked={no2fa} onChange={setNo2fa} label={t('turn_off_two_step_verification')} help={t('if_they_lost_their_phone')} />}
      </FormDialog>
      {role && perms && <RoleForm r={{}} perms={perms} onClose={() => setRole(false)} again={again} onNew={(x) => setIds([...ids, x.id])} />}
    </>
  )
}

function RoleForm({ r, perms, onClose, again, onNew }: { r: Partial<Role>; perms: Perms; onClose: () => void; again: () => void; onNew?: (x: Role) => void }) {
  const me = useMe().data!
  const [name, setName] = useState(r.name ?? '')
  const [global, setGlobal] = useState<string[]>(r.global ?? [])
  const [st, setSt] = useState<Record<number, string[]>>(() => Object.fromEntries((r.stations ?? []).map((p) => [p.station_id, p.actions])))
  const [open, setOpen] = useState<number | null>(me.stations.length === 1 ? me.stations[0].id : null)
  const flip = (id: number, a: string, on: boolean) => {
    const cur = st[id] ?? []
    // Without "view" the other permissions are useless, so this keeps things consistent.
    const next = on ? [...new Set([...cur, ...(a === 'room' ? [] : ['view']), a])] : cur.filter((x) => x !== a && (a !== 'view' || x === 'room')) // the listeners' room can do without
    setSt({ ...st, [id]: next })
  }
  return (
    <FormDialog
      open
      size="lg"
      title={r.id ? t('edit_name', { name: r.name }) : t('new_role')}
      action={r.id ? t('save') : t('create_the_role')}
      onClose={onClose}
      onSubmit={async () => {
        const b = { name, global, stations: Object.entries(st).filter(([, a]) => a.length).map(([id, actions]) => ({ station_id: Number(id), actions })) }
        const x = await (r.id ? api.put<Role>(`/roles/${r.id}`, b) : api.post<Role>('/roles', b))
        toast(t('role_saved'))
        onNew?.(x)
        again()
        onClose()
      }}
    >
      <Field label={t('role_name')}>
        <Input autoFocus required placeholder={t('editorial_team')} value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <div className="grid gap-2">
        <p className="text-sm font-semibold">{t('in_the_stations')}</p>
        {me.stations.map((s) => (
          <details key={s.id} open={open === s.id} onToggle={(e) => (e.currentTarget as HTMLDetailsElement).open && setOpen(s.id)} className="rounded-ctl border border-line">
            <summary className="flex cursor-pointer items-center justify-between gap-3 px-4 py-2.5 text-sm">
              <span className="font-semibold">{s.name}</span>
              <span className="text-muted">{st[s.id]?.length ? plural(st[s.id].length, 'n_permissions') : t('no_access')}</span>
            </summary>
            <div className="grid gap-3 border-t border-line p-4">
              <Select aria-label={t('start_from_a_template_for_name', { name: s.name })} value="" onChange={(e) => e.target.value && setSt({ ...st, [s.id]: TEMPLATES[e.target.value] })}>
                <option value="">{t('start_from_a_template')}</option>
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
        <legend className="mb-2 text-sm font-semibold">{t('across_the_whole_system')}</legend>
        {perms.global.map(([k, l]) => (
          <Checkbox key={k} label={l} disabled={!me.global.includes(k)} checked={global.includes(k)} onChange={(v) => setGlobal(v ? [...global, k] : global.filter((x) => x !== k))} />
        ))}
      </fieldset>
    </FormDialog>
  )
}
