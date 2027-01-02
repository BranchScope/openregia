import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Copy, Download, KeyRound, MoreVertical, RefreshCw, Trash2 } from 'lucide-react'
import { api } from '@/lib/api'
import { date } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { Button, Checkbox, Dialog, Field, FormDialog, Input, Loading, Menu, Notice, Section, btn, copy, toast } from '@/ui'

/** The key that seals the secrets of the server, and the ways to open them if it gets lost. Administrators only. */
export interface KeyState {
  id: string
  made: string
  code_at: string | null
  password_at: string | null
  hint: string
  locked: { kind: string; id: number; station_id: number; name: string }[]
}
export const useKeys = (enabled: boolean) => useQuery({ queryKey: ['keys'], enabled, queryFn: () => api.get<KeyState>('/keys') })

type Asked = 'code' | 'password' | 'remove' | 'change' | 'file' | 'unlock' | 'give-up'

export function KeyPanel() {
  const qc = useQueryClient()
  const q = useKeys(true)
  const [ask, setAsk] = useState<Asked | null>(null)
  const [code, setCode] = useState('')
  const k = q.data
  if (!k) return <Loading rows={3} />
  const again = () => Promise.all([qc.invalidateQueries({ queryKey: ['keys'] }), qc.invalidateQueries({ queryKey: ['me'] })])
  return (
    <Section title={t('keys_and_passwords_of_the_radio')} intro={t('they_are_sealed_in_the_database')}>
      {k.locked.length > 0 && (
        <Notice tone="lamp">
          <p className="font-semibold">{plural(k.locked.length, 'n_secrets_are_locked')}</p>
          <p>{t('they_come_from_another_server')}</p>
          <ul className="my-2 list-inside list-disc">
            {k.locked.map((l) => (
              <li key={l.kind + l.id}>
                {KINDS[l.kind] ?? l.kind}
                {l.name && ': ' + l.name}
              </li>
            ))}
          </ul>
          <div className="flex flex-wrap gap-2">
            <Button variant="primary" onClick={() => setAsk('unlock')}>
              {t('open_them')}
            </Button>
            <Button onClick={() => setAsk('give-up')}>{t('i_cant_open_them')}</Button>
          </div>
        </Notice>
      )}
      {!k.code_at && !k.password_at && <Notice>{t('make_a_recovery_code_now')}</Notice>}
      <Row title={t('recovery_code')} text={k.code_at ? t('made_on_date', { date: date(k.code_at) }) : t('not_made_yet')}>
        <Button variant={k.code_at ? 'soft' : 'primary'} icon={<KeyRound className="size-4" />} onClick={() => setAsk('code')}>
          {k.code_at ? t('make_a_new_one') : t('make_the_code')}
        </Button>
      </Row>
      <Row title={t('backup_password')} text={k.password_at ? t('chosen_on_date', { date: date(k.password_at) }) : t('optional_another_way_to_open')}>
        <Button onClick={() => setAsk('password')}>{k.password_at ? t('change') : t('choose')}</Button>
      </Row>
      <Row title={t('key_of_this_server')} text={t('number_id_made_on_date', { id: k.id, date: date(k.made) })}>
        <Menu
          label={t('actions_for_the_key')}
          icon={<MoreVertical className="size-4" />}
          items={[
            { label: t('download_the_key'), icon: <Download />, onClick: () => setAsk('file') },
            { label: t('change_the_key'), icon: <RefreshCw />, onClick: () => setAsk('change') },
            !!k.password_at && { label: t('remove_the_backup_password'), icon: <Trash2 />, danger: true, onClick: () => setAsk('remove') },
          ]}
        />
      </Row>
      {ask && (
        <Ask
          what={ask}
          state={k}
          onClose={() => setAsk(null)}
          done={async (c) => {
            setAsk(null)
            if (c) setCode(c)
            await again()
          }}
        />
      )}
      {code && <CodeOnce code={code} onClose={() => setCode('')} />}
    </Section>
  )
}

const KINDS: Record<string, string> = {
  live_videos: t('live_video'),
  bot_accounts: t('telegram_and_discord_calls'),
  webhooks: t('integrations'),
  relays: t('relays'),
  smart_homes: t('smart_home'),
  deck_keys: t('deck_keys'),
  storage_locations: t('storage'),
  users: t('two_step_verification'),
  smtp: t('email_server'),
  turn: t('relay_for_the_guests'),
  telegram: t('remote_control_on_telegram'),
}

const Row = ({ title, text, children }: { title: string; text: string; children: React.ReactNode }) => (
  <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2">
    <div className="min-w-0">
      <p className="font-semibold">{title}</p>
      <p className="text-note text-muted">{text}</p>
    </div>
    {children}
  </div>
)

/** Every action on the key asks for the password of the account: who sits at an open computer must not get it. */
function Ask({ what, state, onClose, done }: { what: Asked; state: KeyState; onClose: () => void; done: (code?: string) => Promise<void> }) {
  const [password, setPassword] = useState('')
  const [next, setNext] = useState('')
  const [secret, setSecret] = useState('')
  const w = {
    code: { title: t('make_a_recovery_code'), action: t('make_the_code'), text: state.code_at ? t('the_code_you_have_stops_working') : t('it_opens_everything_if_the_server_is_lost') },
    password: { title: t('backup_password'), action: t('save'), text: t('choose_it_long_it_opens_every_backup') },
    remove: { title: t('remove_the_backup_password'), action: t('remove'), text: t('backups_already_made_still_open_with_it') },
    change: { title: t('change_the_key'), action: t('change_the_key'), text: t('do_it_if_somebody_may_have_seen_it') },
    file: { title: t('download_the_key'), action: t('download'), text: t('who_has_this_file_opens_everything') },
    unlock: { title: t('open_the_locked_secrets'), action: t('open'), text: state.hint === 'password' ? t('type_the_backup_password_of_the_old_server') : t('type_the_recovery_code_or_password') },
    'give-up': { title: t('start_over_without_them'), action: t('start_over'), text: t('the_locked_secrets_are_erased') },
  }[what]
  const go = async () => {
    switch (what) {
      case 'code':
      case 'change':
        return done((await api.post<{ code: string }>('/keys/' + what, { password })).code)
      case 'password':
      case 'remove':
        await api.put('/keys/password', { password, new: next })
        toast(next ? t('password_saved') : t('password_removed'))
        return done()
      case 'file': {
        const r = await fetch('/api/keys/file', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-OpenRegia': '1' }, body: JSON.stringify({ password }) })
        if (!r.ok) throw new Error((await r.json().catch(() => null))?.error ?? r.statusText)
        const a = document.createElement('a')
        a.href = URL.createObjectURL(await r.blob())
        a.download = 'openregia.key'
        a.click()
        setTimeout(() => URL.revokeObjectURL(a.href), 10_000)
        return done()
      }
      case 'unlock':
        await api.post('/keys/unlock', { secret })
        toast(t('everything_is_open_again'))
        return done()
      case 'give-up':
        await api.post('/keys/give-up', { password })
        return done()
    }
  }
  return (
    <FormDialog open size="sm" title={w.title} action={w.action} danger={what === 'give-up' || what === 'remove'} onClose={onClose} onSubmit={go}>
      <p className="text-sm">{w.text}</p>
      {what === 'unlock' ? (
        <Field label={t('code_password_or_key')}>
          <Input autoFocus required autoComplete="off" spellCheck={false} value={secret} onChange={(e) => setSecret(e.target.value)} />
        </Field>
      ) : (
        <>
          {what === 'password' && (
            <Field label={t('new_backup_password')} help={t('at_least_n_characters', { n: 12 })}>
              <Input autoFocus type="password" required minLength={12} autoComplete="new-password" value={next} onChange={(e) => setNext(e.target.value)} />
            </Field>
          )}
          <Field label={t('password_of_your_account')}>
            <Input autoFocus={what !== 'password'} type="password" required autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} />
          </Field>
        </>
      )}
    </FormDialog>
  )
}

/** The code is shown once: the window closes only after somebody says that it is in a safe place. */
function CodeOnce({ code, onClose }: { code: string; onClose: () => void }) {
  const [safe, setSafe] = useState(false)
  const text = `OpenRegia, ${location.host}\r\n${t('recovery_code')}: ${code}\r\n${date(new Date())}\r\n`
  return (
    <Dialog
      open
      onClose={() => safe && onClose()}
      title={t('recovery_code')}
      footer={
        <Button variant="primary" disabled={!safe} onClick={onClose}>
          {t('done')}
        </Button>
      }
    >
      <div className="grid gap-4">
        <p className="text-sm">{t('write_it_down_now_nobody_can_show_it_again')}</p>
        <p className="num rounded-ctl bg-sunken p-4 text-center text-lg font-semibold tracking-wide break-words select-all">{code}</p>
        <div className="flex flex-wrap items-center gap-2">
          <Button icon={<Copy className="size-4" />} onClick={() => copy(code).then(() => toast(t('copied')))}>
            {t('copy')}
          </Button>
          <a className={btn('soft')} download="openregia-recovery-code.txt" href={`data:text/plain;charset=utf-8,${encodeURIComponent(text)}`}>
            <Download className="size-4" />
            {t('download')}
          </a>
        </div>
        <Checkbox checked={safe} onChange={setSafe} label={t('i_put_it_away_from_this_server')} />
      </div>
    </Dialog>
  )
}
