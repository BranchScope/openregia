import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, KeyRound, MoreVertical, Plug, RefreshCw, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { api } from '@/lib/api'
import { rich, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { Platform, SocialAccount, Visibility } from '@/lib/types'
import { Button, CopyText, Dialog, Empty, ErrorBox, Field, FormDialog, Input, Loading, Menu, Panel, Select, btn, confirm, toast, useAction, useForm } from '@/ui'
import { PLATFORM } from '@/ui/publish'
import { visibilities } from './posts'

const GUIDE = 'https://github.com/BranchScope/openregia/blob/main/docs/posts.md'
const Out = ({ to, children }: { to: string; children: ReactNode }) => (
  <a href={to} target="_blank" rel="noopener noreferrer" className="font-semibold underline">
    {children}
  </a>
)

/** Where the station publishes. Every key is its own, and it stays sealed on this server. */
export function Accounts() {
  const s = useStation()
  const qc = useQueryClient()
  const { busy, run } = useAction()
  const q = useQuery({ queryKey: [s.id, 'posts', 'accounts'], queryFn: () => api.get<SocialAccount[]>(s.base + '/social') })
  const [open, setOpen] = useState<{ kind: Platform; x?: SocialAccount } | null>(null)
  const can = s.can('webhooks')
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'posts'] })
  if (!q.data) return q.error ? <ErrorBox error={q.error} retry={q.refetch} /> : <Loading />
  const add = can && (
    <>
      {(Object.keys(PLATFORM) as Platform[]).map((kind) => (
        <Button key={kind} icon={<Plug className="size-4" />} onClick={() => setOpen({ kind })}>
          {t('connect_name', { name: PLATFORM[kind] })}
        </Button>
      ))}
    </>
  )
  return (
    <>
      {!q.data.length ? (
        <Panel>
          <Empty title={t('no_social_accounts_yet')} icon={<Plug />} action={add}>
            {can ? t('connect_where_you_publish') : t('ask_who_manages_the_integrations')}
          </Empty>
        </Panel>
      ) : (
        <>
          <ul className="grid gap-4 lg:grid-cols-2">
            {q.data.map((x) => (
              <li key={x.id} className="grid content-start gap-3 rounded-panel bg-surface p-5">
                <div className="flex items-start gap-3">
                  <div className="min-w-0 flex-1">
                    <p className="font-bold">{PLATFORM[x.kind]}</p>
                    <p className="text-sm wrap-anywhere text-muted">{x.link ? <Out to={x.link}>{x.name}</Out> : x.name}</p>
                  </div>
                  {can && (
                    <Menu
                      label={t('actions_for_name', { name: x.name })}
                      icon={<MoreVertical className="size-4" />}
                      items={[
                        { label: t('check_that_it_works'), icon: <RefreshCw />, onClick: () => void run('check', () => api.post(`${s.base}/social/${x.id}/check`).then(again), t('account_works')) },
                        { label: t('connect_it_again'), icon: <KeyRound />, onClick: () => setOpen({ kind: x.kind, x }) },
                        {
                          label: t('delete'),
                          icon: <Trash2 />,
                          danger: true,
                          onClick: async () => {
                            if (await confirm({ title: t('forget_this_account', { name: x.name }), body: t('the_key_is_deleted_posts_stay'), action: t('delete'), danger: true })) await run('del', () => api.del(`${s.base}/social/${x.id}`).then(again), t('deleted'))
                          },
                        },
                      ]}
                    />
                  )}
                </div>
                {x.error && (
                  <div className="grid gap-2 rounded-ctl bg-lamp-soft px-4 py-3 text-sm">
                    <p>{x.error}</p>
                    {can && (
                      <Button small className="justify-self-start" onClick={() => setOpen({ kind: x.kind, x })}>
                        {t('connect_it_again')}
                      </Button>
                    )}
                  </div>
                )}
                {x.kind !== 'telegram' && (
                  <Field label={t('who_sees_it_usually')}>
                    <Select value={x.visibility} disabled={!can || busy === 'see' + x.id} onChange={(e) => void run('see' + x.id, () => api.put(`${s.base}/social/${x.id}`, { visibility: e.target.value as Visibility }).then(again), t('saved'))}>
                      {visibilities(x.kind).map((v) => (
                        <option key={v.value} value={v.value}>
                          {v.label}
                        </option>
                      ))}
                    </Select>
                  </Field>
                )}
              </li>
            ))}
          </ul>
          {can && <div className="flex flex-wrap gap-2">{add}</div>}
        </>
      )}
      {open && (open.kind === 'youtube' ? <YouTube x={open.x} onClose={() => setOpen(null)} onDone={again} /> : <WithKey kind={open.kind} x={open.x} onClose={() => setOpen(null)} onDone={again} />)}
    </>
  )
}

const Steps = ({ children }: { children: ReactNode }) => <ol className="grid list-decimal gap-2 pl-5 text-sm leading-relaxed">{children}</ol>

/** Telegram and Mastodon: an address and a key. */
function WithKey({ kind, x, onClose, onDone }: { kind: Platform; x?: SocialAccount; onClose: () => void; onDone: () => unknown }) {
  const s = useStation()
  const f = useForm({ place: x?.place ?? '', token: '' })
  const telegram = kind === 'telegram'
  return (
    <FormDialog
      open
      size="lg"
      title={x ? t('connect_name_again', { name: x.name }) : t('connect_name', { name: PLATFORM[kind] })}
      action={t('connect')}
      onClose={onClose}
      onSubmit={async () => {
        const a = await (x ? api.put<SocialAccount>(`${s.base}/social/${x.id}`, { token: f.v.token, visibility: x.visibility }) : api.post<SocialAccount>(s.base + '/social', { kind, ...f.v }))
        toast(t('name_is_connected', { name: a.name }))
        void onDone()
        onClose()
      }}
    >
      {telegram ? (
        <Steps>
          <li>{rich('telegram_step_bot', { a: (y) => <Out to="https://t.me/BotFather">{y}</Out> })}</li>
          <li>{t('telegram_step_admin')}</li>
          <li>{t('telegram_step_write')}</li>
        </Steps>
      ) : (
        <Steps>
          <li>{t('mastodon_step_app')}</li>
          <li>{rich('mastodon_step_scopes', { code: (y) => <code className="text-note">{y}</code> })}</li>
          <li>{t('mastodon_step_write')}</li>
        </Steps>
      )}
      {!x && (
        <Field label={telegram ? t('channel_of_telegram') : t('address_of_your_server')}>
          <Input {...f.text('place')} required placeholder={telegram ? '@myradio' : 'mastodon.social'} autoCapitalize="none" spellCheck={false} />
        </Field>
      )}
      <Field label={telegram ? t('token_of_the_bot') : t('access_token')} help={t('it_stays_sealed_on_this_server')}>
        <Input {...f.text('token')} type="password" required autoComplete="off" />
      </Field>
    </FormDialog>
  )
}

interface Code {
  key: string
  code: string
  url: string
  every: number
  for: number
}

/** YouTube: a project of the station at Google, and a short code written on a page of Google. */
function YouTube({ x, onClose, onDone }: { x?: SocialAccount; onClose: () => void; onDone: () => unknown }) {
  const s = useStation()
  const { busy, run } = useAction()
  const f = useForm({ client_id: '', client_secret: '' })
  const [other, setOther] = useState(!x) // another project
  const [code, setCode] = useState<Code | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    if (!code) return
    let over = false
    let id = 0
    const ask = async () => {
      try {
        const r = await api.post<{ account: SocialAccount | null }>(`${s.base}/social-google/${code.key}`)
        if (over) return
        if (r.account) {
          toast(t('name_is_connected', { name: r.account.name }))
          void onDone()
          return onClose()
        }
      } catch (e: any) {
        if (over) return
        if (e.status) {
          setError(e.message)
          return setCode(null)
        }
      }
      id = window.setTimeout(ask, (code.every + 0.5) * 1000)
    }
    id = window.setTimeout(ask, (code.every + 0.5) * 1000)
    return () => {
      over = true
      clearTimeout(id)
    }
  }, [code]) // eslint-disable-line
  const go = () => {
    setError('')
    void run('code', async () => setCode(await api.post<Code>(s.base + '/social-google', { ...(other ? f.v : {}), account: x?.id ?? 0 })))
  }
  return (
    <Dialog
      open
      size="lg"
      onClose={onClose}
      title={x ? t('connect_name_again', { name: x.name }) : t('connect_name', { name: 'YouTube' })}
      footer={
        code ? (
          <a href={code.url} target="_blank" rel="noopener noreferrer" className={btn('primary')}>
            <ExternalLink className="size-4" />
            {t('open_the_page_of_google')}
          </a>
        ) : (
          <Button variant="primary" busy={busy === 'code'} disabled={other && (!f.v.client_id.trim() || !f.v.client_secret.trim())} onClick={go}>
            {t('go_on')}
          </Button>
        )
      }
    >
      <div className="grid gap-5">
        {error && <ErrorBox error={new Error(error)} />}
        {code ? (
          <div className="grid justify-items-center gap-3 py-4 text-center" aria-live="polite">
            <p>{t('write_this_code_on_the_page_of_google')}</p>
            <p className="font-mono text-4xl font-bold tracking-widest select-all">{code.code}</p>
            <CopyText text={code.code} />
            <p className="max-w-[52ch] text-sm text-muted">{t('choose_the_channel_then_come_back')}</p>
          </div>
        ) : (
          <>
            {!other ? (
              <p>{t('google_same_project')}</p>
            ) : (
              <>
                <p>{rich('google_needs_a_project', { a: (y) => <Out to={GUIDE + '#youtube'}>{y}</Out> })}</p>
                <Steps>
                  <li>{rich('google_step_project', { a: (y) => <Out to="https://console.cloud.google.com/apis/library/youtube.googleapis.com">{y}</Out> })}</li>
                  <li>{t('google_step_consent')}</li>
                  <li>{t('google_step_client')}</li>
                  <li>{t('google_step_copy')}</li>
                </Steps>
                <Field label={t('client_id')}>
                  <Input {...f.text('client_id')} autoComplete="off" spellCheck={false} />
                </Field>
                <Field label={t('client_secret')} help={t('it_stays_sealed_on_this_server')}>
                  <Input {...f.text('client_secret')} type="password" autoComplete="off" />
                </Field>
              </>
            )}
            {x && !other && (
              <Button small variant="plain" className="justify-self-start" onClick={() => setOther(true)}>
                {t('use_another_project')}
              </Button>
            )}
          </>
        )}
      </div>
    </Dialog>
  )
}
