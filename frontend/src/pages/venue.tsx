import { useQueryClient } from '@tanstack/react-query'
import { MonitorPlay, Play, Square, Trash2, Users } from 'lucide-react'
import { Fragment, useState } from 'react'
import { api } from '@/lib/api'
import { dateTime } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import { useVenue } from '@/lib/venue'
import type { VenueNight } from '@/lib/venue'
import { Button, CopyText, Empty, ErrorBox, IconButton, Loading, Page, Panel, Switch, Table, btn, confirm, useAction } from '@/ui'
import { VenueDesk } from '@/ui/venue'

/** An evening with an audience: who is there takes part from the phone, and a screen of the venue shows it. */
export function VenuePage() {
  const s = useStation()
  const qc = useQueryClient()
  const q = useVenue()
  const { run, busy } = useAction()
  const [home, setHome] = useState(false)
  const [write, setWrite] = useState(true)
  const now = q.data?.now
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'venue'] })
  const post = (key: string, body: object = {}) => run(key, () => api.post(`${s.base}/venue/${key}`, body).then(again))
  const end = async () => {
    if (await confirm({ title: t('end_the_evening_question'), body: t('only_the_totals_stay'), action: t('end_the_evening'), danger: true })) await post('close')
  }
  const rules = (
    <>
      <Switch checked={now ? now.write : write} onChange={(v) => (now ? void post('rules', { write: v }) : setWrite(v))} label={t('people_can_write')} help={t('nothing_is_shown_before_your_yes')} />
      <Switch checked={now ? now.home : home} onChange={(v) => (now ? void post('rules', { home: v }) : setHome(v))} label={t('from_home_too')} help={t('from_home_too_help')} />
    </>
  )
  const screen = now && `${location.origin}/${s.overview?.station.short_name}/screen#${now.key}`
  return (
    <Page
      title={t('audience_in_the_room')}
      intro={t('audience_in_the_room_explained')}
      actions={
        now && (
          <Button variant="lamp" icon={<Square className="size-4" />} busy={busy === 'close'} onClick={() => void end()}>
            {t('end_the_evening')}
          </Button>
        )
      }
    >
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {!q.data ? (
        <Loading />
      ) : now ? (
        <div className="grid items-start gap-5 xl:grid-cols-[1fr_24rem]">
          <Panel title={t('evening')} className="order-last xl:order-none">
            <VenueDesk now={now} />
          </Panel>
          <Panel title={t('the_screen_of_the_venue')}>
            <div className="grid gap-4">
              <p className="text-sm text-muted">{t('open_it_on_the_projector')}</p>
              <a href={screen!} target="_blank" rel="noopener" className={btn('primary')}>
                <MonitorPlay className="size-4" aria-hidden />
                {t('open_the_screen')}
              </a>
              <p className="text-sm text-muted">{t('or_send_this_link_to_the_computer')}</p>
              <CopyText text={screen!} label={t('copy_the_link')} />
              {rules}
            </div>
          </Panel>
        </div>
      ) : (
        <Panel>
          <Empty icon={<Users />} title={t('no_evening_is_going_on')} action={<Button variant="primary" icon={<Play className="size-4" />} busy={busy === 'open'} onClick={() => void post('open', { home, write })}>{t('begin_the_evening')}</Button>}>
            {t('before_an_evening')}
          </Empty>
          <div className="mx-auto grid max-w-xl gap-4 pb-4">{rules}</div>
        </Panel>
      )}
      {!!q.data?.nights.length && <Nights list={q.data.nights} tz={s.overview?.station.timezone} done={again} />}
    </Page>
  )
}

function Nights({ list, tz, done }: { list: VenueNight[]; tz?: string; done: () => Promise<void> }) {
  const s = useStation()
  const { run } = useAction()
  const drop = async (n: VenueNight) => {
    if (await confirm({ title: t('delete_the_totals_question'), body: t('it_cannot_be_undone_totals'), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/venue/nights/${n.id}`).then(done))
  }
  return (
    <Panel title={t('past_evenings')} flush>
      <Table head={[t('evening'), t('phones_in_all'), t('most_together'), t('votes'), t('most_clapping'), t('messages_shown'), '']}>
        {list.map((n) => (
          <Fragment key={n.id}>
            <tr>
              <td className="whitespace-nowrap">{dateTime(n.started_at, tz)}</td>
              <td className="num">{n.people}</td>
              <td className="num">{n.peak}</td>
              <td className="num">{n.votes}</td>
              <td className="num">{n.clapping}</td>
              <td className="num">{t('n_of_total', { n: n.shown, total: n.messages })}</td>
              <td className="text-right">
                <IconButton label={t('delete')} onClick={() => void drop(n)}>
                  <Trash2 className="size-4" />
                </IconButton>
              </td>
            </tr>
            {!!n.asked?.length && (
              <tr>
                <td colSpan={7}>
                  <details>
                    <summary className="cursor-pointer text-sm font-semibold">{plural(n.asked.length, 'n_questions_asked')}</summary>
                    <ul className="mt-2 grid gap-2 text-sm">
                      {n.asked.map((a, i) => (
                        <li key={i}>
                          <strong className="block break-words">{a.question}</strong>
                          <span className="text-muted">{a.choices.map((c, k) => t('answer_and_votes', { answer: c, votes: a.votes[k] })).join(', ')}</span>
                        </li>
                      ))}
                    </ul>
                  </details>
                </td>
              </tr>
            )}
          </Fragment>
        ))}
      </Table>
    </Panel>
  )
}
