import { useQuery } from '@tanstack/react-query'
import { Check, Download, Search } from 'lucide-react'
import { useState } from 'react'
import { api, qs } from '@/lib/api'
import { plural, rich, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import { Button, Choice, Empty, Input, Loading, Notice, Page, Panel, Section, Sections, Table, btn, useAction } from '@/ui'
import { usePeriod } from '@/ui/period'

type Form = 'authors' | 'producers' | 'soundexchange' | 'tracks' | 'plays'
interface Credit {
  id: number
  title: string
  artist: string
  composer: string
  label: string
  isrc: string
  plays: number
}
interface Missing {
  tracks: number
  without_composer: number
  without_recording: number
  total: number
  rows: Credit[]
  lookup: { running: boolean; done: number; total: number; found: number; error: string }
}

/** The lists for the collecting societies, and what is missing in them. */
export function RoyaltiesPage() {
  const s = useStation()
  const [p, picker] = usePeriod('last-month')
  const [form, setForm] = useState<Form>('authors')
  const { run, busy } = useAction()
  const url = `${s.base}/reports/royalties/missing${qs({ ...p })}`
  const q = useQuery({ queryKey: [s.id, 'credits', p], queryFn: () => api.get<Missing>(url), refetchInterval: (x) => (x.state.data?.lookup.running ? 4000 : false) })
  const m = q.data
  const look = m?.lookup
  const lacking = m && (form === 'authors' ? m.without_composer : form === 'plays' || form === 'tracks' ? m.total : m.without_recording)
  return (
    <Page title={t('royalty_report')} intro={t('what_you_played_as_the_societies')}>
      {picker}
      <Sections>
        <Section title={t('who_do_you_hand_it_to')}>
          <Choice
            value={form}
            onChange={setForm}
            options={[
              { value: 'authors', label: t('who_wrote_the_music'), help: 'SIAE, SACEM, GEMA, SGAE, PRS, SPA, ZAiKS, BUMA…' },
              { value: 'producers', label: t('who_recorded_it'), help: 'SCF, Nuovo IMAIE, PPL, GVL, SCPP, AGEDI, SENA…' },
              { value: 'soundexchange', label: 'SoundExchange', help: t('the_text_format_required') },
              { value: 'tracks', label: t('list_of_tracks'), help: t('one_row_per_track_with_plays') },
              { value: 'plays', label: t('list_of_plays'), help: t('one_row_for_every_time') },
            ]}
          />
          {!!lacking && <Notice tone="amber">{plural(lacking, 'n_tracks_lack_something')}</Notice>}
          {m && !lacking && m.tracks > 0 && (
            <p className="flex items-center gap-2 font-semibold">
              <Check className="size-5 text-ok" /> {t('nothing_is_missing_you_can_hand_it_over')}
            </p>
          )}
          <a className={btn('primary') + ' justify-self-start'} href={`/api${s.base}/reports/royalties${qs({ ...p, format: form })}`}>
            <Download className="size-4" />
            {t('download')}
          </a>
        </Section>
      </Sections>
      {!m ? (
        <Loading rows={6} />
      ) : !m.tracks ? (
        <Empty title={t('nothing_in_this_period')}>{t('the_station_didnt_broadcast_on_these')}</Empty>
      ) : (
        m.total > 0 && (
          <Panel flush title={t('what_is_missing')}>
            <div className="grid justify-items-start gap-3 px-5 pb-4 text-sm">
              <p className="max-w-3xl text-muted">{rich('musicbrainz_an_open_encyclopedia', { a: (x) => <a className="font-semibold underline" href="https://musicbrainz.org" target="_blank" rel="noreferrer">{x}</a> })}</p>
              {look?.running ? (
                <p role="status" className="grid w-full max-w-md gap-1">
                  <progress className="h-3 w-full accent-brand" value={look.done} max={look.total} />
                  <span>{t('looked_up_done_of_total_found', { done: look.done, total: look.total, found: look.found })}</span>
                </p>
              ) : (
                s.can('media') && (
                  <Button icon={<Search className="size-4" />} busy={busy === 'look'} onClick={() => run('look', () => api.post(url).then(() => q.refetch()))}>
                    {t('look_for_what_is_missing')}
                  </Button>
                )
              )}
              {look && !look.running && look.done > 0 && <p>{look.error || t('looked_up_done_of_total_found', { done: look.done, total: look.total, found: look.found })}</p>}
            </div>
            <Table head={[t('track'), { label: t('plays'), className: 'text-right' }, t('composer'), t('label_record_company'), 'ISRC']}>
              {m.rows.map((r) => (
                <Row key={`${r.id}${r.composer}${r.label}${r.isrc}`} r={r} base={s.base} can={s.can('media')} />
              ))}
            </Table>
          </Panel>
        )
      )}
    </Page>
  )
}

function Row({ r, base, can }: { r: Credit; base: string; can: boolean }) {
  const { run } = useAction()
  const cell = (k: 'composer' | 'label' | 'isrc', label: string) => (
    <td>
      <Input
        aria-label={`${label}: ${r.title}`}
        disabled={!can}
        defaultValue={r[k]}
        className={k === 'isrc' ? 'min-w-36' : 'min-w-44'}
        onBlur={(e) => {
          const v = e.target.value.trim()
          if (v !== r[k]) void run(k, () => api.put(`${base}/media/${r.id}`, { [k]: v }).then(() => void (r[k] = v)), t('saved'))
        }}
      />
    </td>
  )
  return (
    <tr>
      <td>
        <p className="font-semibold">{r.title || t('untitled')}</p>
        <p className="text-note text-muted">{r.artist}</p>
      </td>
      <td className="num text-right">{r.plays}</td>
      {cell('composer', t('composer'))}
      {cell('label', t('label_record_company'))}
      {cell('isrc', 'ISRC')}
    </tr>
  )
}
