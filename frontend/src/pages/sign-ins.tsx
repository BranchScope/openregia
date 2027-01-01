import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link2, Pencil, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { ago, day } from '@/lib/format'
import { rich, t } from '@/lib/i18n'
import { useStatus } from '@/lib/station'
import type { Role } from '@/lib/types'
import { leave, useProblem } from '@/lib/ways'
import { Button, CopyText, Empty, Field, FormDialog, IconButton, Input, Loading, Notice, Panel, Section, Select, Switch, Table, Tag, confirm, useAction } from '@/ui'

interface SignIn {
  id: number
  name: string
  issuer: string
  client_id: string
  has_secret: boolean
  new_secret: string
  role_id: number
  domain: string
  trusts_email: boolean
  is_enabled: boolean
}
interface Identity {
  id: number
  sign_in_id: number
  name: string
  email: string
  created_at: string
  last_used: string | null
}

const GOOGLE = 'https://accounts.google.com'
// What the address looks like, and where the two codes are found.
const KINDS: Record<string, { name: string; issuer: string; where: string }> = {
  google: { name: 'Google', issuer: GOOGLE, where: 'https://console.cloud.google.com/auth/clients' },
  keycloak: { name: 'Keycloak', issuer: 'https://login.example.com/realms/radio', where: 'https://www.keycloak.org/docs/latest/server_admin/#_oidc_clients' },
  authentik: { name: 'Authentik', issuer: 'https://login.example.com/application/o/radio/', where: 'https://docs.goauthentik.io/add-secure-apps/providers/oauth2/create-oauth2-provider/' },
  other: { name: '', issuer: 'https://login.example.com', where: '' },
}
const kindOf = (w: Partial<SignIn>) => (!w.id || w.issuer === GOOGLE ? 'google' : 'other')

/** For administrators: the services with which people sign in. */
export function SignIns({ roles }: { roles: Role[] }) {
  const qc = useQueryClient()
  const { run } = useAction()
  const q = useQuery({ queryKey: ['sign-ins'], queryFn: () => api.get<{ list: SignIn[] | null; back: string }>('/sign-ins') })
  const [w, setW] = useState<Partial<SignIn> | null>(null)
  const again = () => {
    void q.refetch()
    void qc.invalidateQueries({ queryKey: ['status'] })
  }
  const list = q.data?.list ?? []
  return (
    <Panel
      flush
      title={t('sign_in_with_another_account')}
      actions={
        <Button small icon={<Plus className="size-4" />} onClick={() => setW({ is_enabled: true })}>
          {t('add_a_service')}
        </Button>
      }
    >
      {!q.data ? (
        <Loading />
      ) : !list.length ? (
        <Empty title={t('everyone_signs_in_with_a_password')}>{t('people_can_use_the_account_they')}</Empty>
      ) : (
        <Table head={[t('service'), t('new_people'), '']}>
          {list.map((x) => (
            <tr key={x.id} className="row-hover">
              <td>
                <p className="flex items-center gap-2 font-semibold">
                  {x.name} {!x.is_enabled && <Tag>{t('off')}</Tag>}
                </p>
                <p className="text-note text-muted">{x.issuer}</p>
              </td>
              <td className="text-muted">{[roles.find((r) => r.id === x.role_id)?.name ?? t('they_dont_get_in'), x.role_id && x.domain].filter(Boolean).join(', ')}</td>
              <td className="w-0 whitespace-nowrap">
                <IconButton label={t('edit_name', { name: x.name })} onClick={() => setW(x)}>
                  <Pencil className="size-4" />
                </IconButton>
                <IconButton
                  label={t('delete_name', { name: x.name })}
                  onClick={async () => {
                    if (await confirm({ title: t('delete_name_question', { name: x.name }), body: t('whoever_signs_in_this_way_needs'), action: t('delete'), danger: true })) await run('d', () => api.del(`/sign-ins/${x.id}`).then(again))
                  }}
                >
                  <Trash2 className="size-4" />
                </IconButton>
              </td>
            </tr>
          ))}
        </Table>
      )}
      {w && <Form w={w} back={q.data?.back ?? ''} roles={roles.filter((r) => !r.is_super)} onClose={() => setW(null)} again={again} />}
    </Panel>
  )
}

function Form({ w, back, roles, onClose, again }: { w: Partial<SignIn>; back: string; roles: Role[]; onClose: () => void; again: () => void }) {
  const [kind, setKind] = useState(kindOf(w))
  const [v, setV] = useState<Partial<SignIn>>({ name: KINDS.google.name, issuer: GOOGLE, client_id: '', role_id: 0, domain: '', trusts_email: false, ...w, new_secret: '' })
  const set = (x: Partial<SignIn>) => setV({ ...v, ...x })
  const text = (k: 'name' | 'issuer' | 'client_id' | 'new_secret' | 'domain') => ({ value: v[k] ?? '', onChange: (e: { target: { value: string } }) => set({ [k]: e.target.value }) })
  const k = KINDS[kind]
  return (
    <FormDialog
      open
      title={w.id ? t('edit_name', { name: w.name! }) : t('add_a_service')}
      onClose={onClose}
      onSubmit={async () => {
        await (w.id ? api.put(`/sign-ins/${w.id}`, v) : api.post('/sign-ins', v))
        again()
        onClose()
      }}
    >
      {!w.id && (
        <Field label={t('service')}>
          <Select
            value={kind}
            onChange={(e) => {
              setKind(e.target.value)
              set({ name: KINDS[e.target.value].name, issuer: e.target.value === 'google' ? GOOGLE : '' })
            }}
          >
            {Object.entries(KINDS).map(([id, x]) => (
              <option key={id} value={id}>
                {x.name || t('another_with_openid_connect')}
              </option>
            ))}
          </Select>
        </Field>
      )}
      <Notice tone={back ? 'neutral' : 'amber'}>
        {back ? (
          <div className="grid gap-2">
            <p>
              {k.where
                ? rich('register_openregia_there_and_give_it', {
                    a: (x) => (
                      <a className="font-semibold underline" href={k.where} target="_blank" rel="noreferrer">
                        {x}
                      </a>
                    ),
                  })
                : t('register_openregia_in_that_service_and')}
            </p>
            <CopyText text={back} />
          </div>
        ) : (
          t('first_write_the_public_address_in')
        )}
      </Notice>
      {kind !== 'google' && (
        <>
          <Field label={t('name')} help={t('it_is_on_the_button_of')}>
            <Input required {...text('name')} />
          </Field>
          <Field label={t('address_of_the_service')} help={t('the_one_it_calls_issuer')}>
            <Input type="url" required placeholder={k.issuer} {...text('issuer')} />
          </Field>
        </>
      )}
      <Field label={t('client_id')}>
        <Input required autoComplete="off" {...text('client_id')} />
      </Field>
      <Field label={t('client_secret')} help={w.has_secret ? t('leave_it_empty_to_keep') : undefined}>
        <Input type="password" autoComplete="new-password" {...text('new_secret')} />
      </Field>
      <Field label={t('whoever_isnt_here_yet')} help={t('whoever_has_the_same_email_address')}>
        <Select value={v.role_id} onChange={(e) => set({ role_id: Number(e.target.value) })}>
          <option value={0}>{t('doesnt_get_in')}</option>
          {roles.map((r) => (
            <option key={r.id} value={r.id}>
              {t('gets_in_with_the_role_role', { role: r.name })}
            </option>
          ))}
        </Select>
      </Field>
      {!!v.role_id && (
        <Field label={t('only_from_this_domain')} help={kind === 'google' ? t('the_one_of_your_company_on') : t('leave_empty_for_everyone_who_has')}>
          <Input required={kind === 'google'} placeholder="radio.example" {...text('domain')} />
        </Field>
      )}
      {kind !== 'google' && <Switch checked={!!v.trusts_email} onChange={(trusts_email) => set({ trusts_email })} label={t('its_email_addresses_are_right')} help={t('turn_it_on_only_if_people')} />}
      <Switch checked={!!v.is_enabled} onChange={(is_enabled) => set({ is_enabled })} label={t('on')} />
    </FormDialog>
  )
}

/** For everyone: the accounts of other services that open this one. */
export function Linked() {
  const ways = useStatus().data?.ways ?? []
  const problem = useProblem()
  const { run, busy } = useAction()
  const q = useQuery({ queryKey: ['identities'], enabled: ways.length > 0, queryFn: () => api.get<Identity[] | null>('/me/identities') })
  const mine = q.data ?? []
  if (!ways.length) return null
  return (
    <Section title={t('other_accounts')} intro={t('sign_in_here_with_an_account')}>
      {problem && <Notice tone="lamp">{problem}</Notice>}
      {mine.length > 0 && (
        <ul className="grid gap-2">
          {mine.map((i) => (
            <li key={i.id} className="flex items-center gap-3 rounded-ctl border border-line px-4 py-2.5 text-sm">
              <Link2 className="size-5 text-muted" />
              <span className="min-w-0 flex-1">
                <span className="font-semibold">{i.name}</span>
                <span className="block truncate text-note text-muted">{[i.email, i.last_used ? t('used_when', { when: ago(i.last_used) }) : t('created_on_date', { date: day(i.created_at) })].filter(Boolean).join(', ')}</span>
              </span>
              <IconButton
                label={t('unlink_name', { name: i.name })}
                onClick={async () => {
                  if (await confirm({ title: t('unlink_name_question', { name: i.name }), body: t('from_now_on_you_sign_in'), action: t('unlink'), danger: true }))
                    await run('u', () => api.del(`/me/identities/${i.id}`).then(() => q.refetch()))
                }}
              >
                <Trash2 className="size-4" />
              </IconButton>
            </li>
          ))}
        </ul>
      )}
      <div className="flex flex-wrap gap-2">
        {ways
          .filter((w) => !mine.some((i) => i.sign_in_id === w.id))
          .map((w) => (
            <Button key={w.id} icon={<Plus className="size-4" />} busy={busy === `w${w.id}`} onClick={() => run(`w${w.id}`, () => leave(`/me/identities/${w.id}`))}>
              {t('link_name', { name: w.name })}
            </Button>
          ))}
      </div>
    </Section>
  )
}
