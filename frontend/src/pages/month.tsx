import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link2, Link2Off, Mail, Printer, RefreshCw, Send, Share } from 'lucide-react'
import { useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { api, qs } from '@/lib/api'
import { dateTime, listed } from '@/lib/format'
import { LANGUAGES, plural, t } from '@/lib/i18n'
import { useMe, useStation } from '@/lib/station'
import { Button, CopyText, Dialog, ErrorBox, Field, FormDialog, IconButton, Input, Loading, Names, Notice, Select, Switch, confirm, cx, useAction, useForm } from '@/ui'
import { MonthPaper, monthName } from './month-paper'
import type { SponsorMonth, StationMonth } from './month-paper'

interface Sent {
  id: number
  campaign_id: number
  dest: string
  sent_at: string | null
  tries: number
  error: string
}
interface Post {
  enabled: boolean
  mails: string[]
  telegram: boolean
  locale: string
  link: string
  sponsors: { id: number; name: string; mail: string; link: string }[]
  sent: Sent[]
  mail_ready: boolean
  bot: string
}

/** The month on one page: the station's, or the one of a sponsor, and who receives them. */
export function MonthView() {
  const s = useStation()
  const qc = useQueryClient()
  const { busy, run } = useAction()
  const [params, set] = useSearchParams()
  const [edit, setEdit] = useState<'who' | 'send'>()
  const [share, setShare] = useState(false)
  const edits = s.can('profile')
  const sponsor = params.get('sponsor') ?? ''
  const q = useQuery({ queryKey: [s.id, 'month', params.get('m')], placeholderData: keepPreviousData, queryFn: () => api.get<{ months: string[]; page: StationMonth }>(`${s.base}/reports/month${qs({ m: params.get('m') })}`) })
  const month = params.get('m') ?? q.data?.page.month
  const sponsors = useQuery({ queryKey: [s.id, 'campaigns'], queryFn: () => api.get<{ id: number; name: string }[]>(s.base + '/campaigns') }).data ?? []
  const theirs = useQuery({ queryKey: [s.id, 'month', month, 'sponsor', sponsor], enabled: !!sponsor && !!month, queryFn: () => api.get<SponsorMonth>(`${s.base}/reports/month/sponsors/${sponsor}${qs({ m: month })}`) })
  const post = useQuery({
    queryKey: [s.id, 'month', month, 'post'],
    enabled: edits && !!month,
    queryFn: () => api.get<Post>(`${s.base}/reports/month/post${qs({ m: month })}`),
    refetchInterval: (x) => (x.state.data?.sent.some((y) => !y.sent_at && !y.tries) ? 2000 : false),
  }).data
  const pick = (k: string, v: string) =>
    set(
      (o) => {
        if (v) o.set(k, v)
        else o.delete(k)
        return o
      },
      { replace: true },
    )
  const error = q.error ?? (sponsor ? theirs.error : null)
  const page = sponsor ? theirs.data : q.data?.page
  const st = s.overview?.station
  const send = async (post: Post) => {
    const to = [plural(post.mails.length, 'n_addresses'), post.telegram && 'Telegram', ...post.sponsors.filter((x) => x.mail).map((x) => x.name)].filter((x): x is string => !!x)
    if (!post.mails.length) to.shift()
    if (!to.length) return setEdit('send')
    if (await confirm({ title: t('send_month_now', { month: monthName(month!) }), body: t('it_goes_to_everybody_again', { who: listed(to) }), action: t('send') })) await run('send', () => api.post(s.base + '/reports/month/send', { month }).then(() => qc.invalidateQueries({ queryKey: [s.id, 'month', month, 'post'] })), t('the_month_is_leaving'))
  }
  return (
    <div className="grid max-w-5xl gap-5">
      <div className="flex flex-wrap items-end gap-3">
        <Field label={t('month')}>
          <Select value={month ?? ''} onChange={(e) => pick('m', e.target.value)}>
            {q.data?.months.map((m) => (
              <option key={m} value={m}>
                {monthName(m)}
              </option>
            ))}
          </Select>
        </Field>
        {sponsors.length > 0 && (
          <Field label={t('written_for')} className="min-w-0">
            <Select value={sponsor} onChange={(e) => pick('sponsor', e.target.value)}>
              <option value="">{t('the_station')}</option>
              {sponsors.map((x) => (
                <option key={x.id} value={x.id}>
                  {x.name}
                </option>
              ))}
            </Select>
          </Field>
        )}
        <div className="flex flex-wrap gap-2 sm:ml-auto">
          <Button icon={<Printer className="size-4" />} onClick={() => print()}>
            {t('print_or_save_as_pdf')}
          </Button>
          {edits && (
            <>
              <Button icon={<Link2 className="size-4" />} disabled={!post} onClick={() => setShare(true)}>
                {t('share_the_link')}
              </Button>
              <Button icon={<Mail className="size-4" />} disabled={!post} onClick={() => setEdit('who')}>
                {t('who_receives_it')}
              </Button>
              <Button variant="primary" icon={<Send className="size-4" />} busy={busy === 'send'} disabled={!post || !q.data?.page.over} title={q.data?.page.over ? undefined : t('this_month_is_not_over')} onClick={() => send(post!)}>
                {t('send_it_now')}
              </Button>
            </>
          )}
        </div>
      </div>
      {post && <Deliveries p={post} />}
      {error ? <ErrorBox error={error} retry={sponsor ? theirs.refetch : q.refetch} /> : !page ? <Loading rows={12} /> : <div className={cx('transition-opacity', q.isPlaceholderData && 'opacity-60')}><MonthPaper m={page} name={st?.name ?? ''} logo={st?.branding.logo ? `/api/public/${st.short_name}/branding/logo?v=${st.branding.logo}` : ''} link={s.link} /></div>}
      {edit && post && (
        <Receivers
          p={post}
          sending={edit === 'send'}
          onClose={() => setEdit(undefined)}
          onSaved={async () => {
            await qc.invalidateQueries({ queryKey: [s.id, 'month'] })
            const now = qc.getQueryData<Post>([s.id, 'month', month, 'post'])
            if (edit === 'send' && now && (now.telegram || now.mails.length || now.sponsors.some((x) => x.mail))) setTimeout(() => send(now))
          }}
        />
      )}
      {share && post && <ShareMonths p={post} of={post.sponsors.find((x) => String(x.id) === sponsor)} onClose={() => setShare(false)} />}
    </div>
  )
}

/** The link that opens these pages without an account: the station's, or the one of the sponsor they are written for. */
function ShareMonths({ p, of, onClose }: { p: Post; of?: Post['sponsors'][number]; onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const at = `${s.base}/reports/month${of ? '/sponsors/' + of.id : ''}/link`
  const change = (on: boolean) => run('link', () => (on ? api.post(at) : api.del(at)).then(() => qc.invalidateQueries({ queryKey: [s.id, 'month'] })))
  const link = of ? of.link : p.link
  const url = link && new URL(link, location.origin).href // without an address in the settings it has no domain
  return (
    <Dialog
      open
      onClose={onClose}
      title={of ? `${t('share_the_link')}: ${of.name}` : t('share_the_link')}
      footer={
        url &&
        !!navigator.share && (
          <Button variant="primary" icon={<Share className="size-4" />} onClick={() => void navigator.share({ url }).catch(() => undefined)}>
            {t('share')}
          </Button>
        )
      }
    >
      <PrivateLink help={of ? t('who_has_the_link_sees_the_ads_of_name', { name: of.name }) : t('who_has_the_link_sees_the_months')} url={url} onMake={() => change(true)} onClose={() => change(false)} />
    </Dialog>
  )
}

/** Whether it leaves by itself, and where this one already arrived. */
function Deliveries({ p }: { p: Post }) {
  const s = useStation()
  const name = (x: Sent) => (x.campaign_id ? (p.sponsors.find((y) => y.id === x.campaign_id)?.name ?? x.dest) : x.dest.startsWith('telegram ') ? 'Telegram' : x.dest)
  const arrived = p.sent.filter((x) => x.sent_at)
  const waiting = p.sent.filter((x) => !x.sent_at)
  return (
    <div className="grid gap-2 text-sm" role="status">
      <p className="text-muted">{p.enabled ? t('the_month_leaves_by_itself') : t('the_month_does_not_leave_by_itself')}</p>
      {arrived.length > 0 && <p>{t('sent_to_on', { who: listed([...new Set(arrived.map(name))]), time: dateTime(arrived[arrived.length - 1].sent_at!, s.overview?.station.timezone) })}</p>}
      {waiting.map((x) => (
        <p key={x.id} className={cx(x.error && 'text-lamp')}>
          {x.error ? t('not_sent_to', { who: name(x), error: x.error }) : t('sending_to', { who: name(x) })}
        </p>
      ))}
    </div>
  )
}

function Receivers({ p, sending, onClose, onSaved }: { p: Post; sending: boolean; onClose: () => void; onSaved: () => Promise<unknown> }) {
  const s = useStation()
  const me = useMe().data
  const f = useForm({ enabled: p.enabled, mails: p.mails, telegram: p.telegram, locale: p.locale })
  const [mails, setMails] = useState<Record<number, string>>(Object.fromEntries(p.sponsors.map((x) => [x.id, x.mail])))
  const save = () => api.put(s.base + '/reports/month/post', { ...f.v, sponsors: p.sponsors.map((x) => ({ id: x.id, mail: mails[x.id] ?? '' })) }).then(onSaved)

  const needsMail = !p.mail_ready && (f.v.mails.length > 0 || Object.values(mails).some(Boolean))
  return (
    <FormDialog open size="lg" title={t('who_receives_it')} action={sending ? t('save_and_send') : undefined} onClose={onClose} onSubmit={() => save().then(onClose)}>
      {sending && <p className="text-sm text-muted">{t('say_first_who_receives_it')}</p>}
      <Switch checked={f.v.enabled} onChange={(v) => f.set('enabled', v)} label={t('send_it_by_itself')} help={t('on_the_first_morning_of_the_month')} />
      {needsMail && (
        <Notice
          tone="amber"
          action={
            me?.global.includes('settings') ? (
              <Link className="font-semibold underline underline-offset-2" to="/system">
                {t('open_the_settings')}
              </Link>
            ) : undefined
          }
        >
          {t('first_set_up_the_email_server')}
        </Notice>
      )}
      <Field label={t('email_addresses')} help={t('write_an_address_and_press_enter')}>
        <Names value={f.v.mails} onChange={(v) => f.set('mails', v)} add={t('add_an_address')} />
      </Field>
      <Switch checked={f.v.telegram} onChange={(v) => f.set('telegram', v)} disabled={!p.bot && !f.v.telegram} label={t('also_on_telegram')} help={p.bot ? t('to_the_chats_of_the_remote_control') : t('the_remote_control_is_off')} />
      <Field label={t('language')} className="max-w-64">
        <Select value={f.v.locale} onChange={(e) => f.set('locale', e.target.value)}>
          <option value="">{t('the_language_of_the_server')}</option>
          {LANGUAGES.map((l) => (
            <option key={l.code} value={l.code}>
              {l.name}
            </option>
          ))}
        </Select>
      </Field>
      {p.sponsors.length > 0 && (
        <fieldset className="grid gap-4 border-t border-line pt-5">
          <legend className="float-left w-full font-bold">{t('sponsors')}</legend>
          <p className="-mt-4 text-note text-muted">{t('each_sponsor_sees_only_their_own')}</p>
          {p.sponsors.map((x) => (
            <Field key={x.id} label={x.name}>
              <Input type="email" placeholder={t('email_of_the_sponsor')} value={mails[x.id] ?? ''} onChange={(e) => setMails((o) => ({ ...o, [x.id]: e.target.value }))} />
            </Field>
          ))}
        </fieldset>
      )}
    </FormDialog>
  )
}

export function PrivateLink({ url, help, onMake, onClose }: { url: string; help: string; onMake: () => unknown; onClose: () => unknown }) {
  return (
    <div className="grid gap-3">
      <p className="text-sm text-muted">{help}</p>
      {url ? (
        <div className="flex min-w-0 items-center gap-1">
          <CopyText text={url} label={t('copy_the_private_link')} />
          <IconButton type="button" label={t('make_a_new_link')} onClick={async () => (await confirm({ title: t('make_a_new_link'), body: t('the_link_before_stops_working'), action: t('make_a_new_link') })) && onMake()}>
            <RefreshCw className="size-4" />
          </IconButton>
          <IconButton type="button" label={t('close_the_link')} onClick={async () => (await confirm({ title: t('close_the_link'), body: t('nobody_opens_it_any_more'), action: t('close_the_link'), danger: true })) && onClose()}>
            <Link2Off className="size-4" />
          </IconButton>
        </div>
      ) : (
        <Button type="button" className="justify-self-start" icon={<Link2 className="size-4" />} onClick={onMake}>
          {t('make_a_private_link')}
        </Button>
      )}
    </div>
  )
}
