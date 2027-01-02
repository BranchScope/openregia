import { useQueryClient } from '@tanstack/react-query'
import { Download, FileUp } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { api, qs } from '@/lib/api'
import { plural, t } from '@/lib/i18n'
import { useMe, useStation } from '@/lib/station'
import { Button, Checkbox, Empty, Field, FilePick, Notice, Page, Section, Sections, Select, Tag, btn, useAction } from '@/ui'

interface Result {
  from: string
  same: boolean
  applied: boolean
  changes: { part: string; name: string; how: 'added' | 'changed' | 'removed'; fields: { name: string; from: string; to: string }[] }[]
  notes: { part: string; name: string; line: number; text: string }[]
}

/** What the parts of the file are called in the menus. */
const partName = (k: string) =>
  ({
    station: t('the_station'),
    general: t('general'),
    broadcast: t('audio'),
    branding: t('public_page'),
    access: t('who_can_listen'),
    recommend: t('other_stations_on_the_page'),
    video: t('live_video'),
    next_vote: t('choose_the_next_track'),
    meanwhile: t('waiting_music'),
    audition: t('listening_test'),
    host: t('automatic_host'),
    chart: t('weekly_chart'),
    rotation: t('rotation'),
    energy: t('energy_of_the_day'),
    consent: t('what_the_guests_are_asked'),
    pronunciations: t('how_words_are_said'),
    streams: t('streams'),
    automatic_qualities: t('automatic_qualities'),
    relays: t('relays'),
    playlists: t('playlists'),
    djs: 'DJ',
    announcements: t('announcements'),
    clocks: t('clocks_of_the_radio'),
    special_periods: t('special_periods'),
    podcasts: t('podcasts'),
    shows: t('shows'),
    sponsors: t('sponsors'),
    goals: t('goals_and_thanks'),
    studio_buttons: t('buttons_of_the_studio'),
    music_beds: t('music_beds'),
    integrations: t('integrations'),
    live_videos: t('live_video'),
    automations: t('automations'),
  })[k] ?? k

/** Every setting of the station in a text: to read, to compare, to bring somewhere else. */
export function StationFilePage() {
  const s = useStation()
  const qc = useQueryClient()
  const others = useMe().data!.stations.filter((x) => x.id !== s.id && x.permissions.includes('profile'))
  const [text, setText] = useState<{ name: string; body: string } | null>(null)
  const [remove, setRemove] = useState(false)
  const [r, setR] = useState<Result | null>(null)
  const { busy, run } = useAction()
  const end = useRef<HTMLDivElement>(null)
  const ask = (body: string, gone: boolean, apply = false) =>
    run(apply ? 'apply' : 'look', async () => setR(await api.upload<Result>(`${s.base}/file${qs({ remove: gone, apply })}`, new Blob([body], { type: 'application/yaml' }))), apply ? t('the_settings_are_in_place') : undefined)
  const open = async (name: string, body: string) => {
    setText({ name, body })
    setRemove(false)
    setR(null)
    await ask(body, false)
  }
  useEffect(() => {
    if (r) end.current?.focus({ preventScroll: true })
  }, [r])
  const many = r?.changes.length ?? 0
  return (
    <Page title={t('the_settings_in_a_file')} intro={t('the_settings_in_a_file_intro')}>
      <Sections>
        <Section title={t('take_them_with_you')} intro={t('what_is_not_in_the_file')}>
          <a className={btn('primary') + ' self-start'} href={`/api${s.base}/file`} download>
            <Download className="size-4" />
            {t('download_the_settings')}
          </a>
        </Section>
        <Section title={t('compare_or_bring_in')} intro={t('first_you_see_what_would_change')}>
          <div className="flex flex-wrap items-end gap-4">
            <FilePick accept=".yaml,.yml,.json,.txt" onFiles={(f) => void f[0].text().then((x) => open(f[0].name, x))}>
              <FileUp className="size-4" />
              {t('choose_the_file')}
            </FilePick>
            {others.length > 0 && (
              <Field label={t('or_copy_another_station')} className="min-w-56">
                <Select
                  value=""
                  onChange={(e) => {
                    const o = others.find((x) => x.uuid === e.target.value)
                    if (o) void run('look', async () => open(o.name, await fetch(`/api/stations/${o.uuid}/file`).then((x) => (x.ok ? x.text() : Promise.reject(new Error(t('something_went_wrong')))))))
                  }}
                >
                  <option value="">{t('choose_a_station')}</option>
                  {others.map((x) => (
                    <option key={x.id} value={x.uuid}>
                      {x.name}
                    </option>
                  ))}
                </Select>
              </Field>
            )}
          </div>
        </Section>
      </Sections>
      {text && (
        <section ref={end} tabIndex={-1} aria-busy={busy === 'look'} className="grid gap-4 border-t border-line pt-6 outline-none">
          <h2 className="text-lg font-bold break-words">{r?.applied ? t('what_changed') : t('what_would_change_with', { name: text.name })}</h2>
          {!r ? (
            <p className="text-sm text-muted" role="status">
              {busy ? t('comparing') : t('it_could_not_be_compared')}
            </p>
          ) : (
            <>
              {!r.applied && <Checkbox checked={remove} onChange={(v) => (setRemove(v), void ask(text.body, v))} label={t('take_away_what_the_file_does_not_have')} />}
              {r.notes.length > 0 && (
                <Notice tone="amber">
                  <p className="font-semibold">{t('to_look_at')}</p>
                  <ul className="mt-1 grid list-disc gap-1 pl-5">
                    {r.notes.slice(0, 60).map((n, i) => (
                      <li key={i} className="break-words">
                        {[partName(n.part), n.name].filter(Boolean).join(' › ')}: {n.text} <span className="text-muted">({t('line_n', { n: n.line })})</span>
                      </li>
                    ))}
                  </ul>
                </Notice>
              )}
              {many ? <Changes list={r.changes} /> : <Empty title={t('nothing_would_change')}>{t('the_station_is_already_like_the_file')}</Empty>}
              {many > 0 && !r.applied && (
                <Button variant="primary" className="justify-self-start" disabled={!!busy} onClick={() => void ask(text.body, remove, true).then((ok) => void (ok && qc.invalidateQueries()))}>
                  {plural(many, 'put_n_changes_in_place')}
                </Button>
              )}
            </>
          )}
        </section>
      )}
    </Page>
  )
}

function Changes({ list }: { list: Result['changes'] }) {
  const parts = [...new Set(list.map((c) => c.part))]
  const how = { added: ['ok', t('new_here')], changed: ['neutral', t('it_changes')], removed: ['lamp', t('it_goes_away')] } as const
  return (
    <div className="grid gap-5">
      {parts.map((p) => (
        <section key={p} className="grid gap-2">
          <h3 className="font-semibold">{partName(p)}</h3>
          <ul className="grid gap-2">
            {list
              .filter((c) => c.part === p)
              .map((c) => (
                <li key={c.name} className="grid min-w-0 gap-2 rounded-panel bg-surface px-4 py-3">
                  {c.name && (
                    <p className="flex flex-wrap items-center gap-2 text-sm font-semibold">
                      <span className="min-w-0 break-words">{c.name}</span>
                      <Tag tone={how[c.how][0]}>{how[c.how][1]}</Tag>
                    </p>
                  )}
                  {c.fields.length > 0 && (
                    <dl className="grid gap-x-4 gap-y-1 text-sm sm:grid-cols-[minmax(8rem,14rem)_1fr]">
                      {c.fields.map((f) => (
                        <div key={f.name} className="contents">
                          <dt className="font-mono text-xs break-words text-muted sm:pt-0.5">{f.name}</dt>
                          <dd className="min-w-0 break-words whitespace-pre-line max-sm:mb-2">
                            <del className="text-muted">{f.from || t('nothing_written')}</del> → <ins className="no-underline">{f.to || t('nothing_written')}</ins>
                          </dd>
                        </div>
                      ))}
                    </dl>
                  )}
                </li>
              ))}
          </ul>
        </section>
      ))}
    </div>
  )
}
