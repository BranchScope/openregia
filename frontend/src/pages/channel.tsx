import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Headphones, SkipForward, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { dateTime, instant, wall } from '@/lib/format'
import { useStation } from '@/lib/station'
import { Button, ErrorBox, Field, Input, Loading, Page, Panel, Segmented, Select, useAction } from '@/ui'
import { PhoneLink } from '@/ui/qr'
import { usePlaylists } from '@/ui/tape'
import { ScheduleTabs } from './calendar'

interface Wish { kind: 'playlist' | 'time'; playlist: number; at: string; sound: string; hours: number }
interface Channel { wish: Wish; until: string; what: string; path: string; listeners: number; tracks: number; title: string; artist: string }

/** A hidden address to hear what is not on air yet. */
export function ChannelPage() {
  const s = useStation()
  const qc = useQueryClient()
  const { busy, run } = useAction()
  const tz = s.overview?.station.timezone
  const pls = usePlaylists().data?.filter((p) => p.source !== 'remote')
  const key = [s.id, 'channel']
  const q = useQuery({ queryKey: key, queryFn: () => api.get<Channel | null>(s.base + '/channel'), refetchInterval: (x) => (x.state.data ? 3000 : false) })
  const [kind, setKind] = useState<Wish['kind']>('playlist')
  const [list, setList] = useState(0)
  const [at, setAt] = useState('')
  const [sound, setSound] = useState('')
  const [hours, setHours] = useState(3)
  const [over, setOver] = useState(0)
  const on = q.data
  const url = on ? location.origin + on.path : ''
  const playlist = list || pls?.[0]?.id || 0
  const start = at || wall(new Date(), tz)
  // The page knows by itself when its time is over.
  useEffect(() => {
    if (!on) return
    const x = setTimeout(() => void qc.invalidateQueries({ queryKey: key }), Math.max(Date.parse(on.until) - Date.now(), 0) + 500)
    return () => clearTimeout(x)
  }, [on?.until]) // eslint-disable-line
  const open = () =>
    run('open', async () => {
      qc.setQueryData(key, await api.post<Channel>(s.base + '/channel', { kind, playlist, at: instant(start, tz).toISOString(), sound, hours }))
      setOver((n) => n + 1)
    })
  return (
    <Page title={t('schedule')} intro={t('test_channel_intro')}>
      <ScheduleTabs />
      {q.error ? <ErrorBox error={q.error} retry={q.refetch} /> : null}
      {q.isLoading && <Loading />}
      {on && (
        <Panel
          title={t('the_test_channel_is_open')}
          actions={
            <Button small icon={<X className="size-4" />} busy={busy === 'close'} onClick={() => run('close', async () => (await api.del(s.base + '/channel'), qc.setQueryData(key, null)))}>
              {t('close_it')}
            </Button>
          }
        >
          <div className="grid grid-cols-1 items-center gap-6 md:grid-cols-[minmax(0,1fr)_auto]">
            <div className="grid min-w-0 gap-3">
              <p className="text-sm font-semibold break-words">{on.what || dateTime(on.wish.at, tz)}</p>
              <audio key={url + over} controls preload="none" src={url} className="w-full" aria-label={t('test_channel')} />
              <div className="flex flex-wrap items-center gap-3">
                <p className="min-w-0 flex-1 basis-40 text-sm break-words" aria-live="polite">
                  {on.title ? (
                    <>
                      <span className="font-semibold">{on.title}</span>
                      {on.artist && <span className="text-muted"> {on.artist}</span>}
                    </>
                  ) : (
                    <span className="text-muted">{t('it_turns_on_when_somebody_listens')}</span>
                  )}
                </p>
                <Button small disabled={!on.title} icon={<SkipForward className="size-4" />} busy={busy === 'skip'} onClick={() => run('skip', () => api.post(s.base + '/channel/skip'))}>
                  {t('skip_the_track')}
                </Button>
              </div>
              <p className="text-note text-muted">
                {t('it_works_until_when', { when: dateTime(on.until, tz) })} {plural(on.listeners, 'n_on_the_test_channel')}
              </p>
            </div>
            <PhoneLink url={url} label={t('whoever_has_this_address_can_listen')} />
          </div>
        </Panel>
      )}
      {!q.isLoading && (
        <Panel title={on ? t('open_another_one') : t('what_do_you_want_to_hear')}>
          <form
            className="grid max-w-2xl gap-4"
            onSubmit={(e) => {
              e.preventDefault()
              void open()
            }}
          >
            <Segmented
              label={t('what_do_you_want_to_hear')}
              value={kind}
              onChange={setKind}
              options={[
                { value: 'playlist', label: t('playlist') },
                { value: 'time', label: t('a_time_of_the_schedule') },
              ]}
            />
            {kind === 'playlist' ? (
              <Field label={t('playlist')} help={t('a_playlist_in_its_order')}>
                <Select value={playlist} onChange={(e) => setList(Number(e.target.value))}>
                  {pls?.map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.name}
                    </option>
                  ))}
                </Select>
              </Field>
            ) : (
              <Field label={t('from')} help={t('three_hours_from_there')}>
                <Input type="datetime-local" required value={start} onChange={(e) => setAt(e.target.value)} />
              </Field>
            )}
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t('with_which_sound')}>
                <Select value={sound} onChange={(e) => setSound(e.target.value)}>
                  <option value="">{t('the_one_of_the_station')}</option>
                  <option value="none">{t('no_processing')}</option>
                  <option value="soft">{t('light_sound_processing')}</option>
                  <option value="radio">{t('fm_radio')}</option>
                  <option value="voice">{t('speech')}</option>
                </Select>
              </Field>
              <Field label={t('the_address_works_for')}>
                <Select value={hours} onChange={(e) => setHours(Number(e.target.value))}>
                  {[1, 3, 6, 12, 24].map((h) => (
                    <option key={h} value={h}>
                      {plural(h, 'n_hours')}
                    </option>
                  ))}
                </Select>
              </Field>
            </div>
            <Button type="submit" variant="primary" className="justify-self-start" icon={<Headphones className="size-4" />} busy={busy === 'open'} disabled={kind === 'playlist' && !playlist}>
              {t('open_the_test_channel')}
            </Button>
            <p className="text-note text-muted">{on ? t('the_address_of_before_stops_working') : t('nothing_changes_on_air')}</p>
          </form>
        </Panel>
      )}
    </Page>
  )
}
