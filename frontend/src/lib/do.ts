/** What the search can do besides leading somewhere: the same things as the buttons of the panel, with the same questions first. */
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { confirm, useAction } from '@/ui'
import { guide } from '@/ui/guide'
import { api } from './api'
import { songLabel } from './format'
import { t } from './i18n'
import { preview, usePreview } from './player'
import { applyTheme, useDark } from './theme'
import type { Me, Overview } from './types'

export interface Command {
  id: string
  name: string
  /** What people write for it in English, in any language of the panel. */
  also: string
  run: () => unknown
}

export function useCommands(station?: Me['stations'][number]): Command[] {
  const qc = useQueryClient()
  const { run } = useAction()
  const pv = usePreview()
  const dark = useDark()
  const base = `/stations/${station?.uuid}`
  const may = (x: string) => !!station?.permissions.includes(x)
  const o = useQuery({ queryKey: [station?.id, 'overview'], enabled: may('view'), staleTime: 5000, queryFn: () => api.get<Overview>(base + '/overview') }).data
  const src = o?.nowplaying.listen_url.replace(/^https?:\/\/[^/]+/, '') ?? ''
  const on = !!o?.status.running
  const l: (Command | false)[] = [
    on && { id: 'listen', name: t(pv.is(src) ? 'stop_listening' : 'listen_to_the_station'), also: 'play radio', run: () => preview.toggle({ src, title: t('name_live', { name: station!.name }), live: true }) },
    ...(!o || !may('broadcast')
      ? []
      : !on
        ? [{ id: 'start', name: t('go_on_air'), also: 'start', run: () => run('power', () => api.post(base + '/start'), t('the_station_is_on_air')) }]
        : [
            o.live
              ? {
                  id: 'kick',
                  name: t('end_the_show'),
                  also: 'disconnect dj live ' + o.live.name,
                  run: async () =>
                    (await confirm({ title: t('disconnect_name', { name: o.live!.name }), body: t('the_show_ends_right_away'), action: t('disconnect'), danger: true })) && run('kick', () => api.post(base + '/kick-dj'), t('dj_disconnected')),
                }
              : {
                  id: 'skip',
                  name: t('skip_track'),
                  also: 'next song',
                  // The button of the bar is pressed by who sees what is on air; here a key is enough.
                  run: async () => (await confirm({ title: t('skip_track'), body: o.on_air ? songLabel(o.on_air) : station!.name, action: t('skip_track') })) && run('skip', () => api.post(base + '/skip'), t('the_next_track_starts')),
                },
            {
              id: 'restart',
              name: t('restart'),
              also: 'restart station',
              run: async () => (await confirm({ title: t('restart_the_station_question'), body: t('the_sound_stops_for_a_few_seconds'), action: t('restart') })) && run('restart', () => api.post(base + '/restart'), t('station_restarted')),
            },
            {
              id: 'stop',
              name: t('stop_broadcasting'),
              also: 'off air',
              run: async () => (await confirm({ title: t('stop_broadcasting_question'), body: t('the_station_stops_playing_for_every'), action: t('stop_broadcasting'), danger: true })) && run('power', () => api.post(base + '/stop'), t('broadcast_stopped')),
            },
          ]),
    {
      id: 'theme',
      name: t(dark ? 'switch_to_the_light_theme' : 'switch_to_the_dark_theme'),
      also: 'theme mode',
      run: () => {
        const theme = dark ? 'light' : 'dark'
        applyTheme(theme)
        void run('theme', () => api.put('/me', { theme }).then(() => qc.invalidateQueries({ queryKey: ['me'] })))
      },
    },
    { id: 'guide', name: t('the_guide_of_this_page'), also: 'help manual', run: () => guide.show() },
    !!station && { id: 'tour', name: t('take_the_tour'), also: 'tour tutorial', run: () => guide.show({ tour: true }) },
  ]
  return l.filter((x) => !!x)
}
