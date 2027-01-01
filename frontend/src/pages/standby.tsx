import { useQuery, useQueryClient } from '@tanstack/react-query'
import { RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { locale, plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { ago } from '@/lib/format'
import { Button, CopyText, ErrorBox, Field, FormDialog, Input, Loading, Notice, NumberInput, Page, Section, Sections, Tag, Textarea, confirm, useAction, useForm } from '@/ui'
import { BackpackOfMain, BackpackPage, type Bag, type BagPeer } from './backpack'

interface State {
  bag?: Bag
  main: string
  address: string
  wait: number
  every: number
  copied: string | null
  error: string
  dns_name: string
  dns_ip: string
  main_ip: string
  dns_error: string
  answers: boolean
  since: string
  active: boolean
  forced: boolean
  copying: boolean
  has_dns: boolean
  share?: Share
}
interface Share {
  on: boolean
  beyond: number
  countries: string[]
}
interface Peer {
  address: string
  version: string
  seen: string | null
  copied: string | null
  share?: Share
}
type View = { role: 'main'; paired: boolean; peer: Peer; version: string; there: number; ready: boolean; backpack: BagPeer | null } | { role: 'standby'; state: State; now: string }

/** The second server, seen from the main one or from itself. */
export function StandbyPage() {
  const q = useQuery({ queryKey: ['standby'], queryFn: () => api.get<View>('/standby'), refetchInterval: 4000 })
  const again = useAgain()
  if (q.data?.role === 'standby' && q.data.state.bag)
    return (
      <Page title={t('the_radio_in_the_backpack')}>
        <BackpackPage s={{ ...q.data.state, bag: q.data.state.bag }} now={q.data.now} again={again} />
      </Page>
    )
  return (
    <Page title={t('standby_server')} intro={t('a_second_openregia_on_another_machine')}>
      {q.error && <ErrorBox error={q.error} />}
      {!q.data ? <Loading rows={6} /> : q.data.role === 'main' ? <Main v={q.data} /> : <Standby s={q.data.state} />}
    </Page>
  )
}

function useAgain() {
  const qc = useQueryClient()
  return () => qc.invalidateQueries({ queryKey: ['standby'] })
}

const old = (d: string | null, min: number) => !d || Date.now() - +new Date(d) > min * 60_000

function Main({ v }: { v: Extract<View, { role: 'main' }> }) {
  const again = useAgain()
  const { run, busy } = useAction()
  const [code, setCode] = useState('')
  const [join, setJoin] = useState(false)
  const [sharing, setSharing] = useState(false)
  const p = v.peer
  const create = async () => {
    if (v.paired && !(await confirm({ title: t('create_a_new_code_question'), body: t('the_standby_server_paired_now_stops'), action: t('create_the_code') }))) return
    await run('code', async () => {
      setCode((await api.post<{ code: string }>('/standby/code', { address: location.origin })).code)
      await again()
    })
  }
  return (
    <>
      <Sections>
        {p.seen && (
          <Section title={t('paired_server')}>
            <div className="flex flex-wrap items-center gap-2">
              {old(p.seen, 20) ? <Tag tone="lamp">{t('hasnt_been_heard_from')}</Tag> : p.copied ? <Tag tone="brand">{t('ready_to_take_over')}</Tag> : <Tag>{t('copying_everything_for_the_first_time')}</Tag>}
            </div>
            <dl className="grid max-w-xl grid-cols-[max-content_1fr] gap-x-6 gap-y-1.5 text-sm">
              <dt className="text-muted">{t('address')}</dt>
              <dd>{p.address || t('not_set')}</dd>
              <dt className="text-muted">{t('last_heard_from')}</dt>
              <dd>{ago(p.seen)}</dd>
              <dt className="text-muted">{t('last_copy')}</dt>
              <dd>{p.copied ? ago(p.copied) : t('not_yet')}</dd>
            </dl>
            {p.version !== v.version && <Notice tone="lamp">{t('it_has_version_there_this_server', { there: p.version, here: v.version })}</Notice>}
          </Section>
        )}
        {p.seen && p.copied && (
          <Section title={t('share_the_listeners')}>
            <p className="max-w-[60ch] text-sm">{t('the_second_server_can_also_carry')}</p>
            {p.share?.on ? (
              <>
                <div className="flex flex-wrap items-center gap-2">
                  {v.ready ? <Tag tone="brand">{plural(v.there, 'n_listen_from_there')}</Tag> : <Tag tone="lamp">{t('it_is_not_ready_yet_everybody')}</Tag>}
                </div>
                <ul className="list-disc pl-5 text-sm">
                  {p.share.beyond > 0 && <li>{t('beyond_n_listeners_here_the_next', { n: p.share.beyond })}</li>}
                  {p.share.countries.length > 0 && <li>{t('whoever_listens_from_these_countries_goes', { countries: p.share.countries.map(country).join(', ') })}</li>}
                </ul>
              </>
            ) : null}
            <Button className="justify-self-start" onClick={() => setSharing(true)}>
              {p.share?.on ? t('edit') : t('share_the_listeners')}
            </Button>
          </Section>
        )}
        <Section title={t('how_to_add_it')}>
          <ol className="grid max-w-[68ch] list-decimal gap-2 pl-5 text-sm">
            <li>{t('install_openregia_on_another_machine_better')}</li>
            <li>{t('create_the_code_here')}</li>
            <li>{t('on_the_other_machine')}</li>
          </ol>
          {code ? (
            <div className="grid gap-2">
              <CopyText text={code} label={t('copy_the_code')} />
              <p className="max-w-[60ch] text-note text-muted">{t('it_gives_access_to_everything')}</p>
            </div>
          ) : (
            <div className="flex flex-wrap gap-2">
              <Button variant={v.paired ? 'soft' : 'primary'} busy={busy === 'code'} onClick={() => void create()}>
                {v.paired ? t('create_a_new_code') : t('create_the_code')}
              </Button>
              {v.paired && (
                <Button
                  variant="danger"
                  onClick={async () => {
                    if (await confirm({ title: t('unpair_the_standby_server_question'), body: t('it_stops_copying_and_can_no'), action: t('unpair'), danger: true })) await run('un', () => api.del('/standby/code').then(again))
                  }}
                >
                  {t('unpair')}
                </Button>
              )}
            </div>
          )}
        </Section>
        <BackpackOfMain b={v.backpack} version={v.version} again={again} />
        <Section title={t('is_this_the_second_server')}>
          <p className="max-w-[60ch] text-sm">{t('if_this_is_the_machine')}</p>
          <Button className="justify-self-start" onClick={() => setJoin(true)}>
            {t('make_this_the_standby_server')}
          </Button>
        </Section>
      </Sections>
      {join && <JoinForm onClose={() => setJoin(false)} />}
      {sharing && <ShareForm x={p.share} onClose={() => setSharing(false)} again={again} />}
    </>
  )
}

export function JoinForm({ setup, onClose }: { setup?: string; onClose: () => void }) {
  const f = useForm({ code: '', address: location.origin, setup: setup ?? '' })
  return (
    <FormDialog
      open
      title={t('standby_server')}
      action={t('pair_the_servers')}
      onClose={onClose}
      onSubmit={async () => {
        if (setup === undefined && !(await confirm({ title: t('replace_everything_on_this_server'), body: t('stations_music_and_accounts'), action: t('replace_everything'), danger: true }))) return
        await api.post('/standby/join', f.v)
        location.href = '/login'
      }}
    >
      <Field label={t('code_created_on_the_main_server')} help={t('on_the_main_server_system_standby')}>
        <Textarea autoFocus required rows={3} spellCheck={false} autoComplete="off" {...f.text('code')} />
      </Field>
      {!f.v.code.includes('#backpack-') && (
        <Field label={t('address_of_this_server')} help={t('players_open_this_address')}>
          <Input type="url" required {...f.text('address')} />
        </Field>
      )}
    </FormDialog>
  )
}

const lines = (l: string[]) => l.join('\n')
const unlines = (s: string) => s.split(/[\n,]+/).map((x) => x.trim())
const country = (c: string) => new Intl.DisplayNames([locale], { type: 'region' }).of(c) ?? c

function ShareForm({ x, onClose, again }: { x?: Share; onClose: () => void; again: () => unknown }) {
  const f = useForm<Share>({ on: true, beyond: x?.beyond ?? 0, countries: x?.countries ?? [] })
  const put = (share: Share) => api.put('/standby', { share }).then(again).then(onClose)
  return (
    <FormDialog
      open
      title={t('share_the_listeners')}
      onClose={onClose}
      onSubmit={() => put({ ...f.v, countries: f.v.countries.filter(Boolean) })}
      extra={
        x?.on && (
          <Button variant="danger" onClick={() => void put({ ...f.v, on: false })}>
            {t('stop_sharing_the_listeners')}
          </Button>
        )
      }
    >
      <Field label={t('from_how_many_listeners_on')} help={t('with_this_many_listeners_here_the')}>
        <NumberInput min={0} value={f.v.beyond} onValue={(n) => f.set('beyond', n ?? 0)} />
      </Field>
      <Field label={t('from_which_countries')} help={t('two_letter_codes_for_example_us')}>
        <Textarea value={lines(f.v.countries)} onChange={(e) => f.set('countries', unlines(e.target.value.toUpperCase()))} />
      </Field>
      <p className="text-sm text-muted">{t('the_automatic_quality_stays_on_the')}</p>
    </FormDialog>
  )
}

function Standby({ s }: { s: State }) {
  const again = useAgain()
  const { run, busy } = useAction()
  const [edit, setEdit] = useState(false)
  const act = (what: string, done?: string) => run(what, () => api.post(`/standby/${what}`).then(again), done)
  return (
    <>
      <Sections>
        <Section title={t('now')}>
          <div className="flex flex-wrap items-center gap-2">
            {s.active ? <Tag tone="lamp">{t('on_air_in_place')}</Tag> : <Tag tone="brand">{t('waiting')}</Tag>}
            {s.answers ? <Tag>{t('the_main_server_answers')}</Tag> : <Tag tone="lamp">{t('the_main_server_doesnt_answer')}</Tag>}
          </div>
          <dl className="grid max-w-xl grid-cols-[max-content_1fr] gap-x-6 gap-y-1.5 text-sm">
            <dt className="text-muted">{t('main_server')}</dt>
            <dd>
              <a className="font-semibold text-brand-ink hover:underline" href={s.main} target="_blank" rel="noreferrer">
                {s.main}
              </a>
            </dd>
            <dt className="text-muted">{t('last_copy')}</dt>
            <dd>{s.copying ? t('in_progress') : s.copied ? ago(s.copied) : t('not_yet')}</dd>
            {s.share?.on && !s.active && (
              <>
                <dt className="text-muted">{t('listeners')}</dt>
                <dd>{t('it_carries_the_addresses_of_the')}</dd>
              </>
            )}
          </dl>
          {s.error && <Notice tone="lamp">{t('the_last_copy_failed_error', { error: s.error })}</Notice>}
          {s.dns_error && <Notice tone="lamp">{t('the_dns_record_wasnt_changed_error', { error: s.dns_error })}</Notice>}
          <p className="max-w-[60ch] text-sm text-muted">
            {s.active ? t('what_happens_now_tracks_played_statistics') : t('changes_are_made_on_the_main')}
          </p>
          <div className="flex flex-wrap gap-2">
            {!s.active && (
              <Button icon={<RefreshCw className="size-4" />} busy={busy === 'copy' || s.copying} disabled={!s.answers} onClick={() => void act('copy')}>
                {t('copy_now')}
              </Button>
            )}
            {s.active ? (
              <Button onClick={() => void act('off')}>{t('go_off_the_air')}</Button>
            ) : (
              <Button
                disabled={!s.copied}
                onClick={async () => {
                  if (await confirm({ title: t('go_on_air_from_here_question'), body: t('use_it_for_maintenance'), action: t('go_on_air') })) await act('on')
                }}
              >
                {t('go_on_air_from_here')}
              </Button>
            )}
          </div>
        </Section>
        <Section title={t('how_it_takes_over')}>
          <dl className="grid max-w-xl grid-cols-[max-content_1fr] gap-x-6 gap-y-1.5 text-sm">
            <dt className="text-muted">{t('address_of_this_server')}</dt>
            <dd>{s.address || t('not_set')}</dd>
            <dt className="text-muted">{t('goes_on_air_after')}</dt>
            <dd>{t('n_seconds_without_an_answer', { n: s.wait })}</dd>
            <dt className="text-muted">{t('copies_everything_every')}</dt>
            <dd>{plural(s.every, 'n_minutes')}</dd>
            <dt className="text-muted">{t('domain')}</dt>
            <dd>{s.has_dns ? t('name_is_moved_here_with_cloudflare', { name: s.dns_name }) : t('stays_on_the_main_server')}</dd>
          </dl>
          {!s.has_dns && <p className="max-w-[60ch] text-sm text-muted">{t('without_the_domain_only_pages_already')}</p>}
          <Button className="justify-self-start" onClick={() => setEdit(true)}>
            {t('edit')}
          </Button>
        </Section>
        <Section title={t('make_it_the_main_server')}>
          <p className="max-w-[60ch] text-sm">{t('if_the_other_server_is_gone')}</p>
          <Button
            variant="danger"
            className="justify-self-start"
            onClick={async () => {
              if (await confirm({ title: t('make_this_the_main_server'), body: t('it_stops_copying_from_the_other'), action: t('make_it_the_main_server'), danger: true })) await act('promote', t('this_is_now_the_main_server'))
            }}
          >
            {t('make_it_the_main_server')}
          </Button>
        </Section>
      </Sections>
      {edit && <EditForm s={s} onClose={() => setEdit(false)} again={again} />}
    </>
  )
}

function EditForm({ s, onClose, again }: { s: State; onClose: () => void; again: () => void }) {
  const f = useForm({ address: s.address, wait: s.wait, every: s.every, dns_name: s.dns_name, dns_ip: s.dns_ip, dns_token: '' })
  return (
    <FormDialog open size="lg" title={t('how_it_takes_over')} onClose={onClose} onSubmit={() => api.put('/standby', f.v).then(again).then(onClose)}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('address_of_this_server')} className="sm:col-span-2">
          <Input type="url" {...f.text('address')} />
        </Field>
        <Field label={t('goes_on_air_after')} help={t('without_an_answer_from_the_main')}>
          <NumberInput unit={t('seconds_lowercase')} {...f.num('wait')} />
        </Field>
        <Field label={t('copies_everything_every')}>
          <NumberInput unit="min" {...f.num('every')} />
        </Field>
        <Field label={t('domain_to_move_with_cloudflare')} help={t('the_one_listeners_use_empty')}>
          <Input placeholder="radio.example.com" {...f.text('dns_name')} />
        </Field>
        <Field label={t('ip_address_of_this_server')} help={t('empty_found_automatically')}>
          <Input {...f.text('dns_ip')} />
        </Field>
        {f.v.dns_name && (
          <Field label={t('cloudflare_api_key')} help={`${t('create_it_on_cloudflare')} ${s.has_dns ? t('empty_the_previous_one_is_kept') : ''}`} className="sm:col-span-2">
            <Input type="password" autoComplete="new-password" required={!s.has_dns} {...f.text('dns_token')} />
          </Field>
        )}
      </div>
    </FormDialog>
  )
}
