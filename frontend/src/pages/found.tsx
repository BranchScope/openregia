import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Download, ExternalLink, Plus, Search, Trash2, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { api } from '@/lib/api'
import { ASKED, COUNTRIES, DIRECTORIES, LANGUAGES, SEEN, inEnglish } from '@/lib/directories'
import type { Ask, Directory } from '@/lib/directories'
import { country, date, dateTime, isoDay } from '@/lib/format'
import { locale, rich, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import { textId } from '@/lib/text-id'
import { Button, CopyText, ErrorBox, Field, Fold, IconButton, Input, Loading, Notice, NumberInput, Page, Section, Select, Switch, Tag, Textarea, btn, toast, useAction, useForm } from '@/ui'

interface Wave {
  kind: 'fm' | 'dab'
  ecc: string
  mhz?: number
  pi?: string
  eid?: string
  sid?: string
  sc?: string
}
interface Card {
  city: string
  country: string
  languages: string[]
  genres: string[]
  about: string
  sent: Record<string, string>
  tell: boolean
  cars: boolean
  waves: Wave[]
  name: string
  slogan: string
  short: string
  page: string
  site: string
  streams: { url: string; format: string; bitrate: number }[]
  logo: number
  socials: string[]
  secure: boolean
  car_file: string
  waves_now: { name: string; bearer: string }[]
}
interface Entry {
  id: string
  name: string
  url: string
  home: string
  logo: string
  country: string
  works: boolean
  checked: string | null
  wrong: { what: keyof typeof WRONG | 'off'; here?: string }[]
}

const WRONG = { address: textId('there_address'), http: textId('there_http'), name: textId('there_name'), logo: textId('there_logo'), old_logo: textId('there_old_logo'), no_logo: textId('there_no_logo'), page: textId('there_page'), no_page: textId('there_no_page') }

const day = (iso: string) => date(new Date(iso + 'T12:00:00'), { day: 'numeric', month: 'long', year: 'numeric' })
const language = (code: string) => new Intl.DisplayNames(locale, { type: 'language' }).of(code) ?? code

/** What the directories of radio stations ask, and whether what they have is right. */
export function FoundPage() {
  const s = useStation()
  const key = [s.id, 'found']
  const qc = useQueryClient()
  const q = useQuery({ queryKey: key, queryFn: () => api.get<Card>(s.base + '/found') })
  const d = q.data
  const save = async (v: Partial<Card>) => qc.setQueryData(key, await api.put<Card>(s.base + '/found', v))
  const to = (path: string) => (x: string) => (
    <Link className="font-semibold underline" to={path}>
      {x}
    </Link>
  )
  return (
    <Page title={t('be_found')} intro={t('be_found_intro')}>
      {q.error && !d && <ErrorBox error={q.error} retry={q.refetch} />}
      {!d ? (
        !q.error && <Loading rows={10} />
      ) : (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-8">
          {!d.secure && <Notice tone="amber">{rich('directories_want_a_public_address', { a: to('/system') })}</Notice>}
          {!d.streams.length && <Notice tone="amber">{rich('directories_want_mp3_or_aac', { a: to(s.link('audio')) })}</Notice>}
          <Section title={t('your_answers')} intro={t('your_answers_intro')}>
            <Answers d={d} save={save} />
          </Section>
          <Section
            title={t('the_directories')}
            intro={
              <>
                {t('the_directories_intro')} {t('seen_on_day', { day: day(SEEN) })}
              </>
            }
          >
            <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
              {DIRECTORIES.map((x) => (
                <Fold
                  key={x.id}
                  title={x.name}
                  note={
                    d.sent[x.id] ? (
                      <span className="inline-flex items-center gap-1 text-ok">
                        <Check className="size-4" />
                        {t('sent_on_day', { day: day(d.sent[x.id]) })}
                      </span>
                    ) : (
                      t('not_sent_to_them')
                    )
                  }
                >
                  <One x={x} d={d} save={save} />
                </Fold>
              ))}
              <Fold title={t('without_a_form')} note="Apple Music, Siri, Google, Android Auto">
                <ul className="grid list-disc gap-2 pl-5 text-sm">
                  <li>{t('apple_has_no_form')}</li>
                  <li>{t('google_has_no_form')}</li>
                  {s.can('webhooks') && <li>{rich('alexa_has_its_own_page', { a: to(s.link('integrations/alexa')) })}</li>}
                </ul>
              </Fold>
            </div>
          </Section>
          <Section title={t('is_it_right_there')} intro={t('is_it_right_there_intro')}>
            <Look d={d} />
            <Switch checked={d.tell} disabled={!s.can('profile')} onChange={(tell) => void save({ tell }).then(() => toast(t('saved')))} label={t('let_the_directories_correct_themselves')} help={t('let_the_directories_correct_themselves_help')} />
          </Section>
          <Section title={t('in_the_cars')} intro={t('in_the_cars_intro')}>
            <Cars d={d} save={save} />
          </Section>
        </div>
      )}
    </Page>
  )
}

type Save = (v: Partial<Card>) => Promise<unknown>

function Answers({ d, save }: { d: Card; save: Save }) {
  const s = useStation()
  const can = s.can('profile')
  const { run, busy } = useAction()
  const f = useForm({ city: d.city, country: d.country, languages: d.languages, genres: d.genres.join(', '), about: d.about })
  const names = LANGUAGES.map((c) => [c, language(c)] as const).sort((a, b) => a[1].localeCompare(b[1], locale))
  const lands = COUNTRIES.map((c) => [c, country(c)] as const).sort((a, b) => a[1].localeCompare(b[1], locale))
  return (
    <form
      className="grid gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        void run('save', () => save({ ...f.v, genres: f.v.genres.split(',') }), t('saved'))
      }}
    >
      <div className="grid gap-5 sm:grid-cols-2">
        <Field label={t('city')}>
          <Input maxLength={80} disabled={!can} {...f.text('city')} />
        </Field>
        <Field label={t('country')}>
          <Select disabled={!can} {...f.text('country')}>
            <option value="">{t('choose')}</option>
            {lands.map(([c, n]) => (
              <option key={c} value={c}>
                {n}
              </option>
            ))}
          </Select>
        </Field>
      </div>
      <div className="grid gap-2">
        <Field label={t('languages_spoken_on_air')} help={t('the_most_spoken_first')}>
          <Select disabled={!can || f.v.languages.length >= 5} value="" onChange={(e) => e.target.value && f.set('languages', [...f.v.languages, e.target.value])}>
            <option value="">{t('add_a_language')}</option>
            {names.filter(([c]) => !f.v.languages.includes(c)).map(([c, n]) => (
              <option key={c} value={c}>
                {n}
              </option>
            ))}
          </Select>
        </Field>
        {!!f.v.languages.length && (
          <ul className="flex flex-wrap gap-2">
            {f.v.languages.map((c) => (
              <li key={c} className="flex items-center gap-1 rounded-full bg-sunken pl-3 text-note font-semibold">
                {language(c)}
                {can && (
                  <IconButton type="button" className="size-8" label={t('remove') + ': ' + language(c)} onClick={() => f.set('languages', f.v.languages.filter((x) => x !== c))}>
                    <X className="size-4" />
                  </IconButton>
                )}
              </li>
            ))}
          </ul>
        )}
      </div>
      <Field label={t('genres')} help={t('genres_for_directories_help')}>
        <Input maxLength={200} disabled={!can} placeholder="Pop, Rock, Local news" {...f.text('genres')} />
      </Field>
      <Field label={t('a_longer_description')} help={t('a_longer_description_help')}>
        <Textarea rows={4} maxLength={1000} disabled={!can} placeholder={d.short} {...f.text('about')} />
      </Field>
      {can && (
        <Button type="submit" variant="primary" className="justify-self-start" busy={busy === 'save'}>
          {t('save')}
        </Button>
      )}
      <p className="text-sm text-muted">{rich('name_and_logo_come_from', { a: (x) => <Link className="font-semibold underline" to={s.link('settings')}>{x}</Link>, b: (x) => <Link className="font-semibold underline" to={s.link('public-page')}>{x}</Link> })}</p>
    </form>
  )
}

const answer = (d: Card, a: Ask): string[] => {
  const one = (x: string) => (x ? [x] : [])
  switch (a) {
    case 'name':
      return one(d.name)
    case 'stream':
      return one(d.streams[0]?.url ?? '')
    case 'site':
      return one(d.site)
    case 'city':
      return one(d.city)
    case 'country':
      return d.country ? [inEnglish('region', d.country)] : []
    case 'language':
      return d.languages.length ? [d.languages.map((l) => inEnglish('language', l)).join(', ')] : []
    case 'genre':
      return d.genres.length ? [d.genres.join(', ')] : []
    case 'slogan':
      return one(d.slogan)
    case 'about':
      return one(d.about || d.short)
    case 'socials':
      return d.socials
    case 'logo_url':
      return d.logo ? [new URL(`/api/public/${d.page.split('/').pop() || ''}/logo/512x512.png`, d.page || location.origin).href] : []
  }
}

function One({ x, d, save }: { x: Directory; d: Card; save: Save }) {
  const s = useStation()
  const { run, busy } = useAction()
  const can = s.can('profile')
  const sent = (v: string) => run('sent', () => save({ sent: { ...d.sent, [x.id]: v } }))
  const side = Math.max(0, ...x.logos.map((l) => Math.min(...l.split('x').map(Number))))
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
      <p className="text-sm">{t(x.what)}</p>
      <dl className="grid grid-cols-[minmax(0,1fr)] gap-x-4 gap-y-2 text-sm sm:grid-cols-[9rem_minmax(0,1fr)] sm:items-center">
        {x.asks.map((a) => {
          const l = answer(d, a)
          return (
            <div key={a} className="contents">
              <dt className="text-muted">{t(ASKED[a])}</dt>
              <dd className="mb-2 grid min-w-0 grid-cols-[minmax(0,1fr)] justify-items-start gap-1 sm:mb-0">{l.length ? l.map((v) => <CopyText key={v} text={v} label={t('copy_the_answer', { what: t(ASKED[a]) })} />) : <Tag tone="amber">{a === 'slogan' || a === 'socials' ? t('you_can_leave_it_out') : t('it_is_missing')}</Tag>}</dd>
            </div>
          )
        })}
        {!!x.logos.length && (
          <div className="contents">
            <dt className="text-muted">{t('logo')}</dt>
            <dd className="grid justify-items-start gap-2">
              {d.logo ? (
                <span className="flex flex-wrap gap-2">
                  {x.logos.map((l) => (
                    <a key={l} className={btn('soft', true)} href={`/api${s.base}/found/logo?size=${l}${x.clear ? '&clear=1' : ''}`} download>
                      <Download className="size-4" />
                      {l.replace('x', ' × ')}
                    </a>
                  ))}
                </span>
              ) : (
                <Tag tone="amber">{t('it_is_missing')}</Tag>
              )}
            </dd>
          </div>
        )}
      </dl>
      {d.logo > 0 && d.logo < side && <p className="text-note text-amber">{t('your_logo_is_small', { n: d.logo, side })}</p>}
      <ul className="grid list-disc gap-1 pl-5 text-note text-muted">
        {x.notes.map((n) => (
          <li key={n}>{t(n)}</li>
        ))}
      </ul>
      <div className="flex flex-wrap gap-2">
        <a className={btn('primary')} href={x.url} target="_blank" rel="noreferrer">
          <ExternalLink className="size-4" />
          {t('open_site_name', { name: x.name })}
        </a>
        {can &&
          (d.sent[x.id] ? (
            <Button busy={busy === 'sent'} onClick={() => sent('')}>
              {t('it_was_not_sent')}
            </Button>
          ) : (
            <Button icon={<Check className="size-4" />} busy={busy === 'sent'} onClick={() => sent(isoDay(new Date()))}>
              {t('i_have_sent_it')}
            </Button>
          ))}
      </div>
    </div>
  )
}

function Look({ d }: { d: Card }) {
  const s = useStation()
  const { run, busy } = useAction()
  const [name, setName] = useState(d.name)
  const [r, setR] = useState<{ ours: Entry[]; others: Entry[]; more: boolean; asked: string } | null>(null)
  useEffect(() => setName(d.name), [d.name])
  const link = (e: Entry) => 'https://www.radio-browser.info/history/' + encodeURIComponent(e.id)
  const row = (e: Entry, inside?: ReactNode) => (
    <li key={e.id} className="grid gap-2 border-t border-line/60 py-3 first:border-0">
      <p className="flex flex-wrap items-center gap-2 font-semibold wrap-anywhere">
        {e.name} {e.country && <span className="text-note font-normal text-muted">{country(e.country)}</span>}
        <a className="inline-flex items-center gap-1 text-note font-semibold underline" href={link(e)} target="_blank" rel="noreferrer">
          {t('see_it_there')}
          <ExternalLink className="size-3.5" />
        </a>
      </p>
      <p className="text-note text-muted wrap-anywhere">{e.url}</p>
      {inside}
    </li>
  )
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
      <form
        className="flex flex-wrap items-end gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          void run('look', async () => setR({ ...(await api.post<{ ours: Entry[]; others: Entry[]; more: boolean }>(s.base + '/found/check', { name })), asked: name }))
        }}
      >
        <Field label={t('the_name_to_look_for')} className="min-w-52 flex-1">
          <Input required maxLength={80} value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Button type="submit" icon={<Search className="size-4" />} busy={busy === 'look'} disabled={!s.can('profile')}>
          {t('look_in_radio_browser')}
        </Button>
      </form>
      <div role="status" className="grid grid-cols-[minmax(0,1fr)] gap-4">
        {r && !r.ours.length && <p className="text-sm font-semibold">{t('your_station_is_not_there', { name: r.asked })}</p>}
        {r && !!r.ours.length && (
          <ul>
            {r.ours.map((e) =>
              row(
                e,
                e.wrong.length ? (
                  <ul className="grid gap-1.5">
                    {e.wrong.map((w) => (
                      <li key={w.what} className="flex items-start gap-2 text-sm wrap-anywhere">
                        <span className="mt-2 size-2 shrink-0 rounded-full bg-amber" />
                        <span>{w.what === 'off' ? (e.checked ? t('there_it_was_silent_on', { when: dateTime(e.checked) }) : t('there_it_was_silent')) : t(WRONG[w.what], { here: w.here ?? '', there: w.what === 'page' ? e.home : w.what === 'name' ? e.name : w.what.includes('logo') ? e.logo : e.url })}</span>
                      </li>
                    ))}
                  </ul>
                ) : (
                  <p className="flex items-center gap-2 text-sm font-semibold text-ok">
                    <Check className="size-4" />
                    {t('there_everything_is_right')}
                  </p>
                ),
              ),
            )}
          </ul>
        )}
        {r?.ours.some((e) => e.wrong.length) && <p className="text-sm text-muted">{t('how_to_correct_it_there')}</p>}
        {!!r?.others.length && (
          <Fold title={t('others_with_this_name')} note={String(r.others.length)}>
            <p className="text-sm text-muted">{t('others_with_this_name_help')}</p>
            <ul>{r.others.map((e) => row(e))}</ul>
          </Fold>
        )}
        {r?.more && <p className="text-note text-muted">{t('many_have_this_name')}</p>}
      </div>
    </div>
  )
}

const EMPTY: Wave = { kind: 'fm', ecc: '', mhz: 100, pi: '', eid: '', sid: '', sc: '0' }

function Cars({ d, save }: { d: Card; save: Save }) {
  const s = useStation()
  const can = s.can('profile')
  const { run, busy } = useAction()
  const [waves, setWaves] = useState(d.waves)
  useEffect(() => setWaves(d.waves), [d.waves])
  const put = (i: number, v: Partial<Wave>) => setWaves(waves.map((w, k) => (k === i ? { ...w, ...v } : w)))
  const host = new URL(d.car_file, location.origin).hostname
  const code = (i: number, k: 'ecc' | 'pi' | 'eid' | 'sid' | 'sc', label: string, max: number, help?: string) => (
    <Field label={label} help={help}>
      <Input required maxLength={max} autoCapitalize="none" autoComplete="off" spellCheck={false} disabled={!can} value={waves[i][k] ?? ''} onChange={(e) => put(i, { [k]: e.target.value.trim() })} />
    </Field>
  )
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-5">
      <div className="grid gap-2 text-sm">
        <p>{t('only_on_the_internet')}</p>
        <p>{t('what_is_already_there_for_cars')}</p>
      </div>
      <Switch checked={d.cars} disabled={!can} onChange={(cars) => void save({ cars }).then(() => toast(t('saved')))} label={t('the_file_for_the_car_radios')} help={t('the_file_for_the_car_radios_help')} />
      {d.cars && (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
          <p className="text-sm">{t('the_file_is_here')}</p>
          <CopyText text={new URL(d.car_file, location.origin).href} />
          <p className="text-sm text-muted">{t('if_your_website_is_elsewhere')}</p>
          <CopyText text={`<link rel="radioepg" href="${new URL(d.car_file, location.origin).href}">`} />
        </div>
      )}
      <Fold title={t('we_are_on_fm_or_dab_too')} note={d.waves.length ? String(d.waves.length) : undefined} open={!!d.waves.length}>
        <p className="text-sm text-muted">{t('we_are_on_fm_or_dab_too_help')}</p>
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            void run('waves', () => save({ waves: waves.map((w) => (w.kind === 'fm' ? { kind: w.kind, ecc: w.ecc, mhz: w.mhz, pi: w.pi } : { kind: w.kind, ecc: w.ecc, eid: w.eid, sid: w.sid, sc: w.sc })) }), t('saved'))
          }}
        >
          {waves.map((w, i) => (
            <fieldset key={i} className="grid gap-3 rounded-ctl border border-line p-3">
              <legend className="sr-only">{t('frequency_n', { n: i + 1 })}</legend>
              <div className="grid gap-3 sm:grid-cols-3">
                <Field label={t('kind')}>
                  <Select disabled={!can} value={w.kind} onChange={(e) => put(i, { kind: e.target.value as Wave['kind'] })}>
                    <option value="fm">FM</option>
                    <option value="dab">DAB</option>
                  </Select>
                </Field>
                {code(i, 'ecc', t('country_code_ecc'), 2, t('country_code_ecc_help'))}
                {w.kind === 'fm' ? (
                  <>
                    <Field label={t('frequency')}>
                      <NumberInput required min={64} max={108} step={0.01} unit="MHz" disabled={!can} value={w.mhz ?? 100} onValue={(v) => put(i, { mhz: v ?? 0 })} />
                    </Field>
                    {code(i, 'pi', t('pi_code'), 4, t('pi_code_help'))}
                  </>
                ) : (
                  <>
                    {code(i, 'eid', 'EId', 4, t('eid_help'))}
                    {code(i, 'sid', 'SId', 8, t('sid_help'))}
                    {code(i, 'sc', 'SCIdS', 3, t('scids_help'))}
                  </>
                )}
              </div>
              <div className="flex items-start justify-between gap-3">
                {d.waves_now[i] && JSON.stringify(d.waves[i]) === JSON.stringify(w) ? (
                  <div className="grid min-w-0 gap-1">
                    <span className="text-note text-muted">{t('the_name_cars_look_for')}</span>
                    <CopyText text={d.waves_now[i].name} />
                  </div>
                ) : (
                  <span />
                )}
                {can && (
                  <IconButton type="button" label={t('remove') + ': ' + t('frequency_n', { n: i + 1 })} onClick={() => setWaves(waves.filter((_, k) => k !== i))}>
                    <Trash2 className="size-4" />
                  </IconButton>
                )}
              </div>
            </fieldset>
          ))}
          {can && (
            <div className="flex flex-wrap gap-2">
              <Button type="button" icon={<Plus className="size-4" />} disabled={waves.length >= 20} onClick={() => setWaves([...waves, EMPTY])}>
                {t('add_a_frequency')}
              </Button>
              {JSON.stringify(waves) !== JSON.stringify(d.waves) && (
                <Button type="submit" variant="primary" busy={busy === 'waves'}>
                  {t('save')}
                </Button>
              )}
            </div>
          )}
        </form>
        {!!d.waves.length && (
          <ol className="grid grid-cols-[minmax(0,1fr)] list-decimal gap-2 pl-5 text-sm">
            <li>{t('radiodns_step_1', { host })}</li>
            <li>
              {t('radiodns_step_2')}
              <div className="mt-1 grid gap-1">
                <CopyText text={`_radiospi._tcp.${host}. 3600 IN SRV 0 100 443 ${host}.`} />
                <CopyText text={`_radioepg._tcp.${host}. 3600 IN SRV 0 100 80 ${host}.`} />
              </div>
            </li>
          </ol>
        )}
      </Fold>
    </div>
  )
}
