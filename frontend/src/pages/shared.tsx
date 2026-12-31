import { useQuery } from '@tanstack/react-query'
import { ExternalLink, Handshake, MoreVertical, Pause, Play, Trash2, TriangleAlert } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { ago, dayShort, hour } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { GivenShow, ShowPage, TakenShow } from '@/lib/types'
import { Button, Dialog, Field, FormDialog, Input, Menu, Notice, Panel, Tag, confirm, copy, useAction, useForm } from '@/ui'

/** Shows in common with other radios: those they broadcast too, and theirs that go on air here. */
export function SharedShows({ shows }: { shows: ShowPage[] }) {
  const s = useStation()
  const { run } = useAction()
  const [give, setGive] = useState<GivenShow | 'choose' | null>(null)
  const [take, setTake] = useState(false)
  const given = useQuery({ queryKey: [s.id, 'given'], queryFn: () => api.get<GivenShow[]>(s.base + '/given'), refetchInterval: 60_000 })
  const taken = useQuery({ queryKey: [s.id, 'taken'], queryFn: () => api.get<TakenShow[]>(s.base + '/taken'), refetchInterval: 30_000 })
  const canGive = s.can('podcasts')
  const canTake = s.can('playlists')
  const tz = s.overview?.station.timezone
  const next = (x: TakenShow) => x.times.find((y) => Date.parse(y.end) > Date.now())
  if (!given.data || !taken.data) return null
  return (
    <Panel
      title={t('shows_in_common')}
      actions={
        <>
          {canGive && !!shows.length && <Button small onClick={() => setGive('choose')}>{t('share_a_show')}</Button>}
          {canTake && <Button small onClick={() => setTake(true)}>{t('add_a_show_of_another_radio')}</Button>}
        </>
      }
    >
      <p className="mb-4 text-sm text-muted">{t('two_radios_the_same_show')}</p>
      {!given.data.length && !taken.data.length ? (
        <p className="flex items-start gap-3 text-muted">
          <Handshake className="mt-0.5 size-5 shrink-0" aria-hidden />
          <span className="max-w-prose">{t('how_shows_in_common_work')}</span>
        </p>
      ) : (
        <ul className="grid">
          {taken.data.map((x) => {
            const n = next(x)
            return (
              <Row key={'t' + x.id} title={x.name} line={t('from_the_radio_name', { name: x.from })}
                tags={
                  <>
                    {x.on_air && <Tag tone="lamp">{t('on_air_now')}</Tag>}
                    {!x.is_enabled && <Tag>{t('paused')}</Tag>}
                  </>
                }
                note={!x.is_enabled ? undefined : n ? t('next_time_day_time', { day: dayShort(n.start, tz), time: hour(n.start, tz) }) : t('no_times_in_the_next_week')}
                error={x.is_enabled ? x.error : ''}
                items={[
                  !!x.page && { label: t('open_the_page_of_that_radio'), icon: <ExternalLink />, onClick: () => void window.open(x.page, '_blank', 'noopener') },
                  canTake && {
                    label: x.is_enabled ? t('pause') : t('resume'),
                    icon: x.is_enabled ? <Pause /> : <Play />,
                    onClick: () => void run('p', () => api.put(`${s.base}/taken/${x.id}`, { is_enabled: !x.is_enabled }).then(() => taken.refetch())),
                  },
                  canTake && {
                    label: t('remove'),
                    icon: <Trash2 />,
                    danger: true,
                    onClick: async () => {
                      if (await confirm({ title: t('remove_name_question', { name: x.name }), body: t('it_will_no_longer_go_on_air_here'), action: t('remove'), danger: true })) await run('r', () => api.del(`${s.base}/taken/${x.id}`).then(() => taken.refetch()))
                    },
                  },
                ]}
              />
            )
          })}
          {given.data.map((x) => (
            <Row key={'g' + x.id} title={x.name} line={x.partner ? t('also_on_the_radio_name', { name: x.partner }) : t('no_radio_has_used_the_link_yet')}
              tags={x.on_air && <Tag tone="lamp">{plural(x.listeners, 'n_listeners_over_there')}</Tag>}
              note={x.seen_at && !x.on_air ? t('heard_from_it_time', { time: ago(x.seen_at) }) : undefined}
              items={[
                !!x.page && { label: t('open_the_page_of_that_radio'), icon: <ExternalLink />, onClick: () => void window.open(x.page, '_blank', 'noopener') },
                canGive && { label: t('show_the_link'), icon: <Handshake />, onClick: () => setGive(x) },
                canGive && {
                  label: t('stop_sharing'),
                  icon: <Trash2 />,
                  danger: true,
                  onClick: async () => {
                    if (await confirm({ title: t('stop_sharing_name_question', { name: x.name }), body: t('the_link_stops_working'), action: t('stop_sharing'), danger: true })) await run('s', () => api.del(`${s.base}/given/${x.id}`).then(() => given.refetch()))
                  },
                },
              ]}
            />
          ))}
        </ul>
      )}
      {give && <Give shows={shows} given={give === 'choose' ? null : give} onClose={() => setGive(null)} onMade={(g) => (setGive(g), void given.refetch())} />}
      {take && <Take onClose={() => setTake(false)} onDone={() => taken.refetch()} />}
    </Panel>
  )
}

function Row({ title, line, note, tags, error, items }: { title: string; line: string; note?: string; tags?: React.ReactNode; error?: string; items: React.ComponentProps<typeof Menu>['items'] }) {
  return (
    <li className="flex items-start gap-3 border-b border-line/60 py-3 first:pt-0 last:border-0 last:pb-0">
      <div className="grid min-w-0 flex-1 gap-0.5">
        <p className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <span className="min-w-0 font-semibold break-words">{title}</span>
          {tags}
        </p>
        <p className="text-sm text-muted">
          {line}
          {note && `. ${note}`}
        </p>
        {error && (
          <p className="flex items-start gap-1.5 text-sm text-lamp">
            <TriangleAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
            {error}
          </p>
        )}
      </div>
      {items?.some(Boolean) && <Menu label={t('actions_for_name', { name: title })} icon={<MoreVertical className="size-4" />} items={items} />}
    </li>
  )
}

/** The link to send to the other radio. */
function Give({ shows, given, onClose, onMade }: { shows: ShowPage[]; given: GivenShow | null; onClose: () => void; onMade: (g: GivenShow) => void }) {
  const s = useStation()
  const { busy, run } = useAction()
  if (!given)
    return (
      <Dialog open onClose={onClose} title={t('which_show')}>
        <ul className="grid gap-2">
          {shows.map((x) => (
            <li key={x.id}>
              <button
                type="button"
                className="w-full rounded-ctl bg-sunken px-4 py-3 text-start font-semibold hover:bg-line/60"
                disabled={!!busy}
                onClick={() => run('g' + x.id, async () => onMade(await api.post<GivenShow>(s.base + '/given', { show_id: x.id })))}
              >
                {x.name}
              </button>
            </li>
          ))}
        </ul>
      </Dialog>
    )
  return (
    <Dialog open onClose={onClose} title={t('link_of_name', { name: given.name })} footer={<Button variant="primary" onClick={() => void copy(given.link)}>{t('copy_the_link')}</Button>}>
      <div className="grid gap-4">
        <p>{t('send_this_link_to_the_other_radio')}</p>
        <Input readOnly value={given.link} aria-label={t('link')} onFocus={(e) => e.target.select()} />
        <Notice>{t('one_link_for_each_radio')}</Notice>
      </div>
    </Dialog>
  )
}

function Take({ onClose, onDone }: { onClose: () => void; onDone: () => unknown }) {
  const s = useStation()
  const f = useForm({ link: '' })
  return (
    <FormDialog
      open
      title={t('add_a_show_of_another_radio')}
      action={t('add')}
      onClose={onClose}
      onSubmit={async () => {
        await api.post(s.base + '/taken', f.v)
        await onDone()
        onClose()
      }}
    >
      <Field label={t('link_received_from_the_other_radio')} help={t('where_the_other_radio_finds_the_link')}>
        <Input autoFocus required type="url" {...f.text('link')} />
      </Field>
      <Notice>{t('at_the_right_time_your_radio_moves_over')}</Notice>
    </FormDialog>
  )
}
