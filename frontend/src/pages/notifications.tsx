import { useQuery, useQueryClient } from '@tanstack/react-query'
import { BellOff, BellRing, Send, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { t } from '@/lib/i18n'
import type { TextId } from '@/lib/i18n'
import { api } from '@/lib/api'
import { keepDevice, markDevice } from '@/lib/devices'
import type { Kind, News } from '@/lib/devices'
import { ago, day } from '@/lib/format'
import { able, apple, subscribeWith } from '@/lib/push'
import { useMe } from '@/lib/station'
import { textId } from '@/lib/text-id'
import { Button, IconButton, Loading, Notice, Page, Section, Sections, Switch, useAction } from '@/ui'

const TELL: Record<Kind, [title: TextId, help: TextId]> = {
  air: [textId('tell_air'), textId('tell_air_help')],
  guests: [textId('tell_guests'), textId('tell_guests_help')],
  requests: [textId('tell_requests'), textId('tell_requests_help')],
  messages: [textId('tell_messages'), textId('tell_messages_help')],
  approve: [textId('tell_approve'), textId('tell_approve_help')],
  station: [textId('tell_station'), textId('tell_station_help')],
  team: [textId('tell_team'), textId('tell_team_help')],
  numbers: [textId('tell_numbers'), textId('tell_numbers_help')],
  server: [textId('tell_server'), textId('tell_server_help')],
}

/** What the phones and computers of who manages a station are told, without an app and without Telegram. */
export function NotificationsPage() {
  const me = useMe().data!.user
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const [blocked, setBlocked] = useState(() => able() && Notification.permission === 'denied')
  const q = useQuery({ queryKey: ['devices'], queryFn: () => api.get<News>('/me/devices'), refetchOnWindowFocus: true })
  if (!q.data) return <Loading />
  const { key, devices, kinds, off, silent, stations } = q.data
  const here = devices.find((d) => d.here)
  const choose = (x: Partial<News>) => {
    const next = { ...q.data, ...x }
    qc.setQueryData(['devices'], next) // the switch moves under the finger
    return run('choose', () => api.put('/me/devices/choice', { off: next.off, silent: next.silent })).then((ok) => void (ok || q.refetch()))
  }
  const turnOn = () =>
    run('on', async () => {
      const yes = (await Notification.requestPermission()) === 'granted'
      setBlocked(!yes)
      if (!yes) return
      await subscribeWith(key).catch(() => Promise.reject(new Error(t('this_browser_cannot_receive_alerts'))))
      await keepDevice()
      markDevice(me.id)
      await q.refetch()
    })
  const remove = (id: number) =>
    run('del', async () => {
      await api.del('/me/devices/' + id)
      if (id === here?.id) markDevice(null)
      await q.refetch()
    })
  const attempt = (id: number) => run('try' + id, () => api.post(`/me/devices/${id}/try`).finally(() => void q.refetch()), t('it_is_on_its_way'))
  const flip = <T,>(l: T[], x: T, on: boolean) => (on ? l.filter((y) => y !== x) : [...l, x])
  return (
    <Page title={t('my_notifications')} intro={t('team_notifications_intro')}>
      <Sections>
        <Section title={t('on_this_device')}>
          {!window.isSecureContext ? (
            <Notice>{t('notifications_need_https')}</Notice>
          ) : !able() ? (
            apple() ? <HomeScreen /> : <Notice>{t('this_browser_cannot_receive_alerts')}</Notice>
          ) : here ? (
            <>
              <p className="flex items-center gap-2 font-semibold">
                <BellRing className="size-5 shrink-0" />
                {t('notifications_are_on_here')}
              </p>
              <div className="flex flex-wrap gap-2">
                <Button variant="primary" icon={<Send className="size-4" />} busy={busy === 'try' + here.id} onClick={() => void attempt(here.id)}>
                  {t('send_me_one_now')}
                </Button>
                <Button busy={busy === 'del'} onClick={() => void remove(here.id)}>
                  {t('turn_them_off_here')}
                </Button>
              </div>
            </>
          ) : (
            <>
              <p className="flex items-center gap-2 font-semibold">
                <BellOff className="size-5 shrink-0" />
                {t('notifications_are_off_here')}
              </p>
              <Button variant="primary" className="justify-self-start" icon={<BellRing className="size-4" />} busy={busy === 'on'} onClick={() => void turnOn()}>
                {t('turn_them_on_here')}
              </Button>
              {blocked && <Notice tone="amber">{t('the_browser_blocks_the_alerts')}</Notice>}
            </>
          )}
        </Section>
        <Section title={t('your_devices')}>
          {devices.length === 0 ? (
            <p className="text-sm text-muted">{t('no_devices_yet')}</p>
          ) : (
            <ul className="divide-y divide-line">
              {devices.map((d) => (
                <li key={d.id} className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 py-2.5">
                  <span className="min-w-0 text-sm">
                    <b>{d.name || '—'}</b>
                    {d.here && <> ({t('the_one_in_your_hands')})</>}
                    <span className="block text-muted">
                      {day(d.created_at)}, {d.rang_at ? t('last_one_arrived_ago', { ago: ago(d.rang_at) }) : t('none_has_arrived_yet')}
                    </span>
                  </span>
                  <span className="flex items-center gap-1">
                    <Button small busy={busy === 'try' + d.id} onClick={() => void attempt(d.id)}>
                      {t('try_it')}
                    </Button>
                    <IconButton label={t('remove_name', { name: d.name })} onClick={() => void remove(d.id)}>
                      <Trash2 />
                    </IconButton>
                  </span>
                </li>
              ))}
            </ul>
          )}
        </Section>
        <Section title={t('what_you_want_to_know')} intro={t('what_you_want_to_know_help')}>
          {kinds.map((k) => (
            <Switch key={k} label={t(TELL[k][0])} help={t(TELL[k][1])} checked={!off.includes(k)} onChange={(on) => void choose({ off: flip(off, k, on) })} />
          ))}
        </Section>
        {stations.length > 1 && (
          <Section title={t('at_which_stations')} intro={t('at_which_stations_help')}>
            {stations.map((s) => (
              <Switch key={s.id} label={s.name} checked={!silent.includes(s.id)} onChange={(on) => void choose({ silent: flip(silent, s.id, on) })} />
            ))}
          </Section>
        )}
      </Sections>
    </Page>
  )
}

/** On iPhone and iPad only the pages on the Home Screen receive them: how to put this one there, with the buttons as they are on that screen. */
function HomeScreen() {
  const steps: [string, ReactNode][] = [
    [
      t('iphone_step_share'),
      <>
        <rect x="8" y="86" width="64" height="20" rx="4" className="fill-sunken" />
        <circle cx="40" cy="96" r="13" className="fill-brand" />
        <g className="stroke-on-brand" strokeWidth="1.8" fill="none" strokeLinecap="round" strokeLinejoin="round">
          <path d="M36 94h-2v8h12v-8h-2M40 99v-11M37 90.5l3-3 3 3" />
        </g>
      </>,
    ],
    [
      t('iphone_step_add'),
      <>
        {[38, 52, 80].map((y) => (
          <rect key={y} x="14" y={y} width="34" height="4" rx="2" className="fill-line" />
        ))}
        <rect x="9" y="60" width="62" height="15" rx="4" className="fill-brand" />
        <rect x="14" y="65.5" width="36" height="4" rx="2" className="fill-on-brand" />
        <g className="stroke-on-brand" strokeWidth="1.6" fill="none" strokeLinecap="round">
          <rect x="58" y="63" width="9" height="9" rx="2" />
          <path d="M62.5 65.4v4.2M60.4 67.5h4.2" />
        </g>
      </>,
    ],
    [
      t('iphone_step_open'),
      <>
        {[0, 1, 2, 3, 5].map((i) => (
          <rect key={i} x={13 + (i % 3) * 20} y={28 + Math.floor(i / 3) * 21} width="14" height="14" rx="3.5" className="fill-line" />
        ))}
        <rect x="31" y="47" width="18" height="18" rx="4.5" fill="#10343a" />
        <rect x="34.4" y="51.5" width="11.2" height="9" rx="1.8" fill="#e0352b" />
        <circle cx="40" cy="56" r="2.4" fill="none" stroke="#fff" strokeWidth="1.4" />
      </>,
    ],
  ]
  useEffect(() => document.querySelector('link[rel=manifest]')?.setAttribute('href', '/api/manifest.webmanifest'), []) // who came here from the public page has still that one
  return (
    <>
      <p>{t('add_openregia_to_the_home_screen')}</p>
      <ol className="grid gap-5 sm:grid-cols-3">
        {steps.map(([text, picture], i) => (
          <li key={i} className="flex items-center gap-4 sm:flex-col sm:items-start">
            <svg viewBox="0 0 80 116" className="w-20 shrink-0" aria-hidden>
              <rect x="3" y="3" width="74" height="110" rx="12" className="fill-surface stroke-muted" strokeWidth="2.5" />
              <rect x="30" y="8" width="20" height="4" rx="2" className="fill-muted" />
              {picture}
            </svg>
            <span className="text-sm">
              <b>{i + 1}.</b> {text}
            </span>
          </li>
        ))}
      </ol>
    </>
  )
}
