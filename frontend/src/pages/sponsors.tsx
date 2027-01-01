import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, BadgeEuro, ChartColumn, Link2, MoreVertical, Pencil, Plus, Trash2, Upload, X } from 'lucide-react'
import { useRef, useState } from 'react'
import { Link } from 'react-router'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { clock, country, isoDay } from '@/lib/format'
import { useMe, useStation } from '@/lib/station'
import type { Campaign, CampaignVersion, Media } from '@/lib/types'
import { uploadFiles } from '@/lib/upload'
import { Button, Dialog, Empty, ErrorBox, Field, FilePick, Fold, FormDialog, IconButton, Input, LinkButton, Loading, Menu, Meter, Notice, NumberInput, Page, Panel, Select, Switch, Tag, Textarea, confirm, useAction, useForm } from '@/ui'
import { Cities } from '@/ui/cities'
import { SongPicker, mediaTitle } from '@/ui/song-picker'
import { PlanFields, ReportView, SponsorAsks, SponsorDoor, period, when } from '@/ui/sponsor'
import { AUDIO } from './music'

const EMPTY: Partial<Campaign> = { name: '', sector: '', start_date: '', end_date: '', days: [], start_time: 0, end_time: 0, per_day: 6, spots: [], files: [], versions: [], notes: '', is_enabled: true }

export function SponsorsPage() {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const q = useQuery({ queryKey: [s.id, 'campaigns'], refetchInterval: 60_000, queryFn: () => api.get<Campaign[]>(s.base + '/campaigns') })
  const [edit, setEdit] = useState<Partial<Campaign> | null>(null)
  const [report, setReport] = useState<Campaign | null>(null)
  const [door, setDoor] = useState<Campaign | null>(null)
  const can = s.can('playlists')
  const again = () => Promise.all(['campaigns', 'queue'].map((k) => qc.invalidateQueries({ queryKey: [s.id, k] })))
  const today = isoDay(new Date())
  return (
    <Page
      title={t('sponsors')}
      intro={t('sponsors_intro')}
      actions={
        <>
          {s.can('profile') && (
            <LinkButton to={s.link('ad-sales')} icon={<BadgeEuro className="size-4" />}>
              {t('ad_breaks_to_sell')}
            </LinkButton>
          )}
          {s.can('profile') && (
            <LinkButton to={s.link('numbers')} icon={<ChartColumn className="size-4" />}>
              {t('the_page_for_new_sponsors')}
            </LinkButton>
          )}
          {can && (
            <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit(EMPTY)}>
              {t('new_sponsor')}
            </Button>
          )}
        </>
      }
    >
      {can && <SponsorAsks />}
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {!q.data ? (
        <Loading />
      ) : !q.data.length ? (
        <Panel>
          <Empty
            title={t('no_sponsors_yet')}
            icon={<BadgeEuro />}
            action={
              can && (
                <Button variant="primary" onClick={() => setEdit(EMPTY)}>
                  {t('new_sponsor')}
                </Button>
              )
            }
          >
            {t('add_the_recordings_and_choose')}
          </Empty>
        </Panel>
      ) : (
        <ul className="grid gap-4 lg:grid-cols-2">
          {q.data.map((x) => {
            const over = !!x.end_date && x.end_date < today
            const soon = !!x.start_date && x.start_date > today
            const on = x.is_enabled && !over && !soon && !!x.files.length
            return (
              <li key={x.id} className="grid content-start gap-3 rounded-panel bg-surface p-5">
                <div className="flex items-start gap-2">
                  <div className="min-w-0 flex-1">
                    <p className="text-lg leading-tight font-bold break-words">{x.name}</p>
                    <p className="text-sm text-muted">{[x.sector, period(x)].filter(Boolean).join(', ')}</p>
                    {!!x.versions?.length && <p className="text-sm text-muted">{t('another_ad_in_names', { names: x.versions.map((v) => v.name).join(', ') })}</p>}
                  </div>
                  {!x.is_enabled ? <Tag>{t('off')}</Tag> : over ? <Tag>{t('finished')}</Tag> : soon ? <Tag>{t('not_started_yet')}</Tag> : !x.files.length ? <Tag tone="amber">{t('no_recordings')}</Tag> : <Tag tone="ok">{t('active')}</Tag>}
                  <Menu
                    label={t('actions_for_name', { name: x.name })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: t('report'), icon: <ChartColumn />, onClick: () => setReport(x) },
                      can && { label: t('their_own_page'), icon: <Link2 />, onClick: () => setDoor(x) },
                      can && { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(x) },
                      can && {
                        label: t('delete'),
                        icon: <Trash2 />,
                        danger: true,
                        onClick: async () => {
                          if (await confirm({ title: t('delete_name_question', { name: x.name }), body: t('the_files_stay_in_your_music'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/campaigns/${x.id}`).then(again), t('sponsor_deleted'))
                        },
                      },
                    ]}
                  />
                </div>
                <p className="text-sm">{when(x)}</p>
                {on && <Meter value={x.today} max={x.per_day} progress label={t('played_n_of_max_today', { n: x.today, max: x.per_day })} />}
                <button type="button" className="-my-1 justify-self-start py-1 text-sm font-semibold underline underline-offset-4" onClick={() => setReport(x)}>
                  {plural(x.total, 'n_times_on_air')}
                </button>
              </li>
            )
          })}
        </ul>
      )}
      {edit && <SponsorForm x={edit} sectors={[...new Set((q.data ?? []).map((c) => c.sector).filter(Boolean))]} onClose={() => setEdit(null)} onSaved={again} />}
      {door && <SponsorDoor x={door} onClose={() => setDoor(null)} />}
      {report && <Report x={report} onClose={() => setReport(null)} />}
    </Page>
  )
}

function SponsorForm({ x, sectors, onClose, onSaved }: { x: Partial<Campaign>; sectors: string[]; onClose: () => void; onSaved: () => unknown }) {
  const s = useStation()
  const f = useForm(x)
  const [files, setFiles] = useState(x.files ?? [])
  const [areas, setAreas] = useState(x.versions ?? [])
  return (
      <FormDialog
        open
        size="lg"
        title={x.id ? t('edit_title', { title: x.name! }) : t('new_sponsor')}
        action={x.id ? t('save') : t('add_the_sponsor')}
        onClose={onClose}
        onSubmit={async () => {
          const body = { ...f.v, spots: files.map((m) => m.id), versions: areas.map(({ files, ...v }) => ({ ...v, spots: (files ?? []).map((m) => m.id) })) }
          await (x.id ? api.put(`${s.base}/campaigns/${x.id}`, body) : api.post(s.base + '/campaigns', body))
          await onSaved()
          onClose()
        }}
      >
        <Field label={t('name')}>
          <Input autoFocus required {...f.text('name')} />
        </Field>
        <Recordings title={t('recordings_to_play')} note={t('with_more_than_one_they_take_turns')} value={files} onChange={setFiles} />
        <PlanFields value={f.v as Campaign} onChange={(p) => f.setV((o) => ({ ...o, ...p }))} />
        <Fold title={t('sector_areas_and_notes')} open={!!(x.sector || x.notes || areas.length)}>
          <Field label={t('sector')} help={t('two_sponsors_of_the_same_sector')}>
            <Input list="sectors" {...f.text('sector')} />
          </Field>
          <datalist id="sectors">
            {sectors.map((y) => (
              <option key={y} value={y} />
            ))}
          </datalist>
          <Areas value={areas} onChange={setAreas} />
          <Field label={t('notes')} help={t('only_you_see_them')}>
            <Textarea rows={2} {...f.text('notes')} />
          </Field>
        </Fold>
        <Switch {...f.flag('is_enabled')} label={t('active')} />
      </FormDialog>
  )
}

type Recording = Campaign['files'][number]

/** The recordings of a sponsor, in their order. */
function Recordings({ title, note, value, onChange }: { title: string; note?: string; value: Recording[]; onChange: (l: Recording[]) => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const [pick, setPick] = useState(false)
  const [left, setLeft] = useState(0)
  const now = useRef(value)
  now.current = value
  const add = (m: Recording) => now.current.some((y) => y.id === m.id) || onChange((now.current = [...now.current, m]))
  const move = (i: number, d: number) => {
    const l = [...value]
    ;[l[i], l[i + d]] = [l[i + d], l[i]]
    onChange(l)
  }
  const upload = (list: File[]) => {
    setLeft((n) => n + list.length)
    const done = (r: { media: Media }) => {
      setLeft((n) => Math.max(0, n - 1))
      add({ id: r.media.id, title: mediaTitle(r.media), length: r.media.length })
      void qc.invalidateQueries({ queryKey: [s.id, 'media'] })
    }
    uploadFiles(list.map((file) => ({ file, params: { dir: t('sponsors') } })), s.base + '/media/upload', done)
  }
  return (
    <>
        <div className="grid gap-2">
        <span className="text-sm font-semibold">{title}</span>
        {!!value.length && (
          <ul className="rounded-ctl border border-line">
            {value.map((m, i) => (
              <li key={m.id} className="flex items-center gap-2 border-b border-line/60 py-1 pr-1 pl-3 last:border-0">
                <span className="min-w-0 flex-1 truncate text-sm font-semibold">{m.title}</span>
                <span className="num text-sm text-muted">{clock(m.length)}</span>
                {value.length > 1 && (
                  <>
                    <IconButton type="button" label={t('move_up')} disabled={!i} onClick={() => move(i, -1)}>
                      <ArrowUp className="size-4" />
                    </IconButton>
                    <IconButton type="button" label={t('move_down')} disabled={i === value.length - 1} onClick={() => move(i, 1)}>
                      <ArrowDown className="size-4" />
                    </IconButton>
                  </>
                )}
                <IconButton type="button" label={t('remove_name', { name: m.title })} onClick={() => onChange(value.filter((y) => y.id !== m.id))}>
                  <Trash2 className="size-4" />
                </IconButton>
              </li>
            ))}
          </ul>
        )}
        <div className="flex flex-wrap gap-2">
          <FilePick accept={AUDIO} multiple onFiles={upload}>
            <Upload className="size-4" />
            {left ? t('uploading') : t('upload_recordings')}
          </FilePick>
          <Button type="button" onClick={() => setPick(true)}>
            {t('choose_from_your_music')}
          </Button>
        </div>
        {note && value.length > 1 && <p className="text-note text-muted">{note}</p>}
      </div>
      {pick && <SongPicker title={t('choose_from_your_music')} onClose={() => setPick(false)} actions={[{ label: t('add'), run: (m) => void add({ id: m.id, title: mediaTitle(m), length: m.length }) }]} />}
    </>
  )
}

/** Every country once: the codes of those that changed name lead to the one of today. */
const COUNTRIES = () => {
  const az = [...'ABCDEFGHIJKLMNOPQRSTUVWXYZ']
  const not = ['EU', 'EZ', 'UN', 'XA', 'XB', 'ZZ', 'QO']
  return az
    .flatMap((a) => az.map((b) => a + b))
    .filter((c) => !not.includes(c) && country(c) !== c && Intl.getCanonicalLocales('und-' + c)[0] === 'und-' + c)
    .map((c) => ({ code: c, name: country(c) }))
    .sort((a, b) => a.name.localeCompare(b.name))
}

/** Who listens from some places hears another recording. */
function Areas({ value, onChange }: { value: CampaignVersion[]; onChange: (l: CampaignVersion[]) => void }) {
  const s = useStation()
  const me = useMe().data
  const [all] = useState(COUNTRIES)
  const can = useQuery({ queryKey: [s.id, 'areas'], queryFn: () => api.get<{ installed: boolean; same: string[] }>(s.base + '/areas') }).data
  const set = (i: number, v: Partial<CampaignVersion>) => onChange(value.map((o, k) => (k === i ? { ...o, ...v } : o)))
  return (
    <div className="grid gap-3">
      <div>
        <p className="text-sm font-semibold">{t('a_different_ad_for_some_areas')}</p>
        <p className="text-note text-muted">{t('who_listens_from_there_hears_it')}</p>
      </div>
      {!!value.length && can && !can.installed && (
        <Notice tone="lamp">
          {t('the_map_of_addresses_is_missing')}{' '}
          {me?.global.includes('settings') && (
            <Link className="font-semibold underline underline-offset-4" to="/system/settings">
              {t('download_it_from_the_settings')}
            </Link>
          )}
        </Notice>
      )}
      {value.map((v, i) => (
        <fieldset key={i} className="grid gap-4 rounded-panel border border-line p-4">
          <div className="flex items-end gap-2">
            <Field label={t('name_of_the_area')} className="flex-1">
              <Input required maxLength={80} placeholder={t('such_as_milan')} value={v.name} onChange={(e) => set(i, { name: e.target.value })} />
            </Field>
            <IconButton type="button" label={t('remove_name', { name: v.name })} onClick={() => onChange(value.filter((_, k) => k !== i))}>
              <Trash2 className="size-4" />
            </IconButton>
          </div>
          <Cities title={t('around_these_cities')} most={20} value={v.places ?? []} onChange={(places) => set(i, { places, name: v.name || places[0]?.name || '' })} />
          {!!v.places?.length && (
            <Field label={t('how_far_from_them')} className="max-w-48">
              <NumberInput unit="km" min={5} max={2000} value={v.km} onValue={(km) => set(i, { km: km ?? 50 })} />
            </Field>
          )}
          <div className="grid gap-2">
            <Field label={t('or_in_these_countries')} className="max-w-80">
              <Select value="" onChange={(e) => e.target.value && set(i, { countries: [...(v.countries ?? []), e.target.value], name: v.name || country(e.target.value) })}>
                <option value="">{t('choose_a_country')}</option>
                {all
                  .filter((c) => !v.countries?.includes(c.code))
                  .map((c) => (
                    <option key={c.code} value={c.code}>
                      {c.name}
                    </option>
                  ))}
              </Select>
            </Field>
            {!!v.countries?.length && (
              <ul className="flex flex-wrap gap-2">
                {v.countries.map((c) => (
                  <li key={c} className="flex items-center gap-1 rounded-full bg-sunken py-0.5 pr-0.5 pl-3 text-sm font-semibold">
                    {country(c)}
                    <IconButton type="button" label={t('remove_name', { name: country(c) })} onClick={() => set(i, { countries: v.countries!.filter((x) => x !== c) })}>
                      <X className="size-4" />
                    </IconButton>
                  </li>
                ))}
              </ul>
            )}
          </div>
          <Recordings title={t('what_they_hear')} note={t('with_more_than_one_they_take_turns')} value={v.files ?? []} onChange={(files) => set(i, { files })} />
        </fieldset>
      ))}
      <div>
        <Button type="button" icon={<Plus className="size-4" />} onClick={() => onChange([...value, { name: '', places: [], km: 50, countries: [], spots: [], files: [] }])}>
          {t('add_an_area')}
        </Button>
      </div>
      {!!value.length && <p className="text-note text-muted">{t('make_the_recordings_as_long_as_the_first')}</p>}
      {!!value.length && !!can?.same.length && <p className="text-note text-muted">{t('on_names_everybody_hears_the_same', { names: can.same.join(', ') })}</p>}
    </div>
  )
}

/** When it went on air and how many people were listening, to hand to the sponsor. */
function Report({ x, onClose }: { x: Campaign; onClose: () => void }) {
  const s = useStation()
  return (
    <Dialog open onClose={onClose} size="lg" title={t('report_for_name', { name: x.name })}>
      <ReportView csv path={`${s.base}/campaigns/${x.id}/report`} tz={s.overview?.station.timezone} />
    </Dialog>
  )
}
