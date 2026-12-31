import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '@/lib/api'
import { t } from '@/lib/i18n'
import { Button, Dialog, Field, Input, Loading, Notice, Select, Switch, Tag, Textarea, toast } from '.'

interface Phone {
  is_enabled: boolean
  number: string
  server: string
  transport: string
  user: string
  login: string
  password: string
  blocked: string[]
  refuse_anon: boolean
  set: boolean
  up: boolean
  error: string
  code: number
  ready: boolean
}

/** The number that brings people here: what the provider gave, and whether it works. */
export function PhoneDialog({ base, onClose }: { base: string; onClose: () => void }) {
  const qc = useQueryClient()
  const q = useQuery({ queryKey: ['phone', base], queryFn: () => api.get<Phone>(base + '/phone'), refetchInterval: 5000 })
  const [set, setSet] = useState<Partial<Phone>>({})
  const [busy, setBusy] = useState(false)
  const now = q.data
  const title = (
    <span className="flex items-center gap-2">
      {t('phone_line')}
      <Tag tone="amber">{t('beta')}</Tag>
    </span>
  )
  if (!now)
    return (
      <Dialog open title={title} onClose={onClose}>
        {q.error ? <Notice tone="lamp">{q.error.message}</Notice> : <Loading />}
      </Dialog>
    )
  const f = { ...now, ...set }
  const put = (o: Partial<Phone>) => setSet((x) => ({ ...x, ...o }))
  const save = async () => {
    setBusy(true)
    try {
      const { set: _set, up: _up, error: _error, code: _code, ready: _ready, ...body } = f
      const p = await api.put<Phone>(base + '/phone', body)
      qc.setQueryData(['phone', base], p)
      setSet({})
      toast(t('saved'))
    } catch (e: any) {
      toast(e.message, 'error')
    }
    setBusy(false)
  }
  return (
    <Dialog
      open
      title={title}
      onClose={onClose}
      footer={
        <Button variant="primary" busy={busy} disabled={!Object.keys(set).length} onClick={() => void save()}>
          {t('save')}
        </Button>
      }
    >
      <div className="grid gap-5">
        <Notice tone="amber">{t('phone_is_a_trial')}</Notice>
        <p className="max-w-[68ch] text-sm text-muted">{t('phone_line_explained')}</p>
        {!now.ready && <Notice tone="amber">{t('phone_needs_the_line_with_the_server')}</Notice>}
        {now.is_enabled && (now.up ? <Notice tone="brand">{t('the_number_works')}</Notice> : now.error && <Notice tone="lamp">{[401, 403, 404, 407].includes(now.code) ? t('the_provider_refuses_the_password') : now.code ? t('the_provider_says_no', { why: now.error }) : t('the_provider_does_not_answer', { why: now.error })}</Notice>)}
        <Switch checked={f.is_enabled} onChange={(is_enabled) => put({ is_enabled })} label={t('answer_the_phone_number')} />
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('server_of_the_provider')} help={t('server_of_the_provider_help')}>
            <Input value={f.server} spellCheck={false} autoCapitalize="none" placeholder="sip.example.com" onChange={(e) => put({ server: e.target.value })} />
          </Field>
          <Field label={t('how_it_talks_to_the_provider')} help={t('how_it_talks_to_the_provider_help')}>
            <Select value={f.transport} onChange={(e) => put({ transport: e.target.value })}>
              <option value="udp">UDP</option>
              <option value="tcp">TCP</option>
              <option value="tls">TLS</option>
            </Select>
          </Field>
          <Field label={t('username')} help={t('username_from_the_provider_help')}>
            <Input value={f.user} spellCheck={false} autoCapitalize="none" autoComplete="off" onChange={(e) => put({ user: e.target.value })} />
          </Field>
          <Field label={t('password')} help={now.set ? t('leave_empty_to_keep_the_password') : undefined}>
            <Input type="password" autoComplete="new-password" value={f.password} onChange={(e) => put({ password: e.target.value })} />
          </Field>
          <Field label={t('another_name_for_the_password')} help={t('another_name_for_the_password_help')}>
            <Input value={f.login} spellCheck={false} autoCapitalize="none" autoComplete="off" onChange={(e) => put({ login: e.target.value })} />
          </Field>
          <Field label={t('number_to_say_on_air')} help={t('number_to_say_on_air_help')}>
            <Input value={f.number} type="tel" autoComplete="off" onChange={(e) => put({ number: e.target.value })} />
          </Field>
        </div>
        <Switch checked={f.refuse_anon} onChange={(refuse_anon) => put({ refuse_anon })} label={t('refuse_hidden_numbers')} />
        <Field label={t('blocked_numbers')} help={t('blocked_numbers_help')}>
          <Textarea value={f.blocked.join('\n')} onChange={(e) => put({ blocked: e.target.value.split('\n') })} />
        </Field>
      </div>
    </Dialog>
  )
}
