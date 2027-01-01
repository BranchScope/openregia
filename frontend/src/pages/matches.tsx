import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Eye, EyeOff, MoreVertical, Pencil, Plus, QrCode, RefreshCw, Trash2, Trophy } from 'lucide-react'
import { useEffect, useReducer, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { dateTime } from '@/lib/format'
import { t } from '@/lib/i18n'
import { Keeper, usual } from '@/lib/match'
import type { Match, Period, Sport } from '@/lib/match'
import { desk } from '@/lib/mixer'
import type { Pad } from '@/lib/mixer'
import { useStation } from '@/lib/station'
import { Button, Dialog, Empty, ErrorBox, Field, FormDialog, IconButton, Input, Loading, Menu, NumberInput, Page, Panel, Segmented, Select, Switch, Tag, confirm, cx, useAction, useForm } from '@/ui'
import { MatchBoard } from '@/ui/match-board'
import { PhoneLink } from '@/ui/qr'

const useMatches = () => {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'matches'], queryFn: () => api.get<Match[]>(s.base + '/matches') })
}
const useAgain = () => {
  const s = useStation()
  const qc = useQueryClient()
  return () => qc.invalidateQueries({ queryKey: [s.id, 'matches'] })
}

/** The matches that the station tells, and their results. */
export function MatchesPage() {
  const s = useStation()
  const q = useMatches()
  const [edit, setEdit] = useState<Partial<Match> | null>(null)
  const [link, setLink] = useState<Match | null>(null)
  const list = [...(q.data ?? [])].sort((a, b) => Number(b.is_on) - Number(a.is_on) || b.id - a.id)
  const on = list.find((m) => m.is_on)
  const can = s.can('studio')
  return (
    <Page
      title={t('live_sports')}
      intro={t('score_clock_and_scorers_everywhere')}
      actions={
        can && (
          <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit({ sport: 'football', page: true, video: true, ...usual('football') })}>
            {t('new_match')}
          </Button>
        )
      }
    >
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {!q.data ? (
        <Loading />
      ) : !list.length ? (
        <Panel>
          <Empty title={t('no_matches_yet')} icon={<Trophy />}>
            {t('write_the_two_teams_and_keep_the_score')}
          </Empty>
        </Panel>
      ) : (
        <div className="grid items-start gap-5 xl:grid-cols-2">
          {on && can && !on.over_at && (
            <Panel title={t('the_score')}>
              <Kept m={on} />
            </Panel>
          )}
          <Panel title={t('matches')} className={cx(!(on && can && !on.over_at) && 'xl:col-span-2')}>
            <ul className="-my-3 divide-y divide-line/60">
              {list.map((m) => (
                <Row key={m.id} m={m} can={can} edit={() => setEdit(m)} link={() => setLink(m)} />
              ))}
            </ul>
          </Panel>
        </div>
      )}
      {link && (
        <Dialog open size="sm" title={t('link_for_who_keeps_the_score')} onClose={() => setLink(null)}>
          <PhoneLink url={`${location.origin}/${s.overview?.station.short_name}/match#${link.key}`} label={t('whoever_opens_it_keeps_the_score_of', { name: `${link.home} – ${link.away}` })} />
        </Dialog>
      )}
      {edit && <MatchForm x={edit} onClose={() => setEdit(null)} />}
    </Page>
  )
}

function Row({ m, can, edit, link }: { m: Match; can: boolean; edit: () => void; link: () => void }) {
  const s = useStation()
  const again = useAgain()
  const { run, busy } = useAction()
  const name = `${m.home} – ${m.away}`
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-2 py-3">
      <div className="min-w-0 flex-1 basis-52">
        <p className="flex flex-wrap items-center gap-x-2 gap-y-1 font-semibold break-words">
          <span>{m.home}</span>
          <span className="num rounded-ctl bg-sunken px-2 whitespace-nowrap">{m.score || '–'}</span>
          <span>{m.away}</span>
          {m.is_on && !m.over_at && <Tag tone="lamp">{t('people_see_it')}</Tag>}
        </p>
        <p className="num text-note text-muted">{[t(m.sport === 'other' ? 'another_sport' : m.sport), dateTime(m.over_at ?? m.created_at), m.over_at && t('final_score')].filter(Boolean).join(' · ')}</p>
      </div>
      {can && (
        <div className="flex flex-wrap items-center gap-2">
          {!m.over_at && (
            <Button small icon={<QrCode className="size-4" />} onClick={link}>
              {t('link_for_a_friend')}
            </Button>
          )}
          <Button small variant={m.is_on ? undefined : 'primary'} busy={busy === 'on'} icon={m.is_on ? <EyeOff className="size-4" /> : <Eye className="size-4" />} onClick={() => void run('on', () => api.put(`${s.base}/matches/${m.id}`, { is_on: !m.is_on }).then(again))}>
            {m.is_on ? t('take_it_off') : t('show_the_match')}
          </Button>
          <Menu
            label={t('actions_for_name', { name })}
            icon={<MoreVertical className="size-4" />}
            items={[
              { label: t('edit'), icon: <Pencil />, onClick: edit },
              {
                label: t('make_a_new_link'),
                icon: <RefreshCw />,
                onClick: async () => {
                  if (await confirm({ title: t('make_a_new_link'), body: t('the_link_you_sent_stops_working'), action: t('make_a_new_link') })) await run('link', () => api.post(`${s.base}/matches/${m.id}/link`).then(again), t('saved'))
                },
              },
              {
                label: t('delete'),
                icon: <Trash2 />,
                danger: true,
                onClick: async () => {
                  if (await confirm({ title: t('delete_name_question', { name }), body: t('its_result_goes_too'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/matches/${m.id}`).then(again))
                },
              },
            ]}
          />
        </div>
      )}
    </li>
  )
}

/** The buttons for one match, which keep working while the line is down. */
function Kept({ m }: { m: Match }) {
  const s = useStation()
  const qc = useQueryClient()
  const [, draw] = useReducer((n: number) => n + 1, 0)
  const ref = useRef<Keeper | null>(null)
  const news = useQuery({ queryKey: [s.id, 'matches', 'news', m.id], queryFn: () => (void ref.current?.sync(), Date.now()) }) // the server says that something happened
  useEffect(() => {
    const k = new Keeper((ops, _, signal) => (ops.length ? api.post(`${s.base}/matches/${m.id}/steps`, { ops }, signal) : api.get(`${s.base}/matches/${m.id}/steps`, signal)), `openregia-desk-match-${m.id}`)
    k.onchange = draw
    ref.current = k
    draw()
    return () => k.close()
  }, [m.id, s.base])
  void news
  const k = ref.current
  useJingle(k, qc.getQueryData<Match[]>([s.id, 'matches'])?.find((x) => x.id === m.id)?.pad_id ?? m.pad_id)
  return k?.match ? <MatchBoard k={k} /> : <Loading />
}

/** Plays the jingle of a goal from this desk, when it is the one that is on air. */
function useJingle(k: Keeper | null, pad: number) {
  const s = useStation()
  const known = useRef<Set<string> | null>(null)
  const pads = useQuery({ queryKey: [s.id, 'pads'], enabled: !!pad, queryFn: () => api.get<Pad[]>(s.base + '/studio/pads') })
  const steps = k?.match ? k.all().filter((x) => x.kind === 'score') : null
  useEffect(() => {
    if (!steps) return
    const fresh = known.current ? steps.filter((x) => !known.current!.has(x.op) && k!.now() - Date.parse(x.at) < 15_000) : []
    known.current = new Set(steps.map((x) => x.op))
    const p = pads.data?.find((x) => x.id === pad)
    if (fresh.length && p && desk.mixer?.state === 'live') void desk.mixer.press(p)
  }, [steps?.length]) // eslint-disable-line
}

/** In the Studio: the match that people see. */
export function StudioMatch() {
  const s = useStation()
  const m = useMatches().data?.find((x) => x.is_on && !x.over_at)
  if (!m || !s.can('studio')) return null
  return (
    <Panel title={t('live_sports')}>
      <Kept m={m} />
    </Panel>
  )
}

function MatchForm({ x, onClose }: { x: Partial<Match>; onClose: () => void }) {
  const s = useStation()
  const again = useAgain()
  const f = useForm({ sport: (x.sport ?? 'football') as Sport, home: x.home ?? '', away: x.away ?? '', periods: x.periods ?? [], timed: x.timed ?? true, down: x.down ?? false, pad_id: x.pad_id ?? 0, page: x.page ?? true, video: x.video ?? true })
  const pads = useQuery({ queryKey: [s.id, 'pads'], queryFn: () => api.get<Pad[]>(s.base + '/studio/pads') })
  const v = f.v
  const period = (i: number, p: Partial<Period>) => f.set('periods', v.periods.map((y, j) => (j === i ? { ...y, ...p } : y)))
  const save = async () => {
    await (x.id ? api.put(`${s.base}/matches/${x.id}`, v) : api.post(s.base + '/matches', v))
    await again()
    onClose()
  }
  return (
    <FormDialog open title={x.id ? t('edit_the_match') : t('new_match')} onClose={onClose} onSubmit={save}>
      <div className="grid justify-items-start gap-1.5">
        <p className="text-sm font-semibold">{t('sport')}</p>
        <Segmented
          label={t('sport')}
          value={v.sport}
          onChange={(sport) => {
            const u = usual(sport)
            f.set('sport', sport)
            f.set('periods', u.periods)
            f.set('timed', u.timed)
            f.set('down', u.down)
          }}
          options={[
            { value: 'football', label: t('football') },
            { value: 'basketball', label: t('basketball') },
            { value: 'volleyball', label: t('volleyball') },
            { value: 'other', label: t('another_sport') },
          ]}
        />
      </div>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={t('home_team')}>
          <Input required maxLength={30} {...f.text('home')} />
        </Field>
        <Field label={t('away_team')}>
          <Input required maxLength={30} {...f.text('away')} />
        </Field>
      </div>
      <fieldset className="grid gap-2">
        <legend className="mb-1.5 text-sm font-semibold">{t('periods')}</legend>
        {v.periods.map((p, i) => (
          <div key={i} className="flex items-center gap-2">
            <Input aria-label={t('name_of_period_n', { n: i + 1 })} required maxLength={30} className="min-w-0 flex-1" value={p.name} onChange={(e) => period(i, { name: e.target.value })} />
            {v.timed && !p.apart && <NumberInput aria-label={t('minutes_of_name', { name: p.name })} className="w-32 shrink-0" min={0} max={180} value={p.minutes} onValue={(n) => period(i, { minutes: n ?? 0 })} unit={t('minutes')} />}
            <IconButton label={t('remove_name', { name: p.name })} disabled={v.periods.length < 2} onClick={() => f.set('periods', v.periods.filter((_, j) => j !== i))}>
              <Trash2 className="size-4" />
            </IconButton>
          </div>
        ))}
        <Button small className="justify-self-start" icon={<Plus className="size-4" />} onClick={() => f.set('periods', [...v.periods, { name: '', minutes: v.periods.at(-1)?.minutes ?? 0, apart: false }])}>
          {t('add_a_period')}
        </Button>
      </fieldset>
      {v.sport !== 'volleyball' && <Switch {...f.flag('timed')} label={t('it_has_a_clock')} />}
      {v.sport !== 'volleyball' && v.timed && <Switch {...f.flag('down')} label={t('the_clock_goes_down_to_zero')} />}
      <Field label={t('jingle_when_somebody_scores')} help={t('it_starts_from_the_studio_of_who_is_live')}>
        <Select value={v.pad_id} onChange={(e) => f.set('pad_id', Number(e.target.value))}>
          <option value={0}>{t('none')}</option>
          {(pads.data ?? []).map((p) => (
            <option key={p.id} value={p.id}>
              {p.label || p.title}
            </option>
          ))}
        </Select>
      </Field>
      <Switch {...f.flag('page')} label={t('show_it_on_the_public_page')} />
      <Switch {...f.flag('video')} label={t('show_it_in_the_live_video')} />
    </FormDialog>
  )
}
