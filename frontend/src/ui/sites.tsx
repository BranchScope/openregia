import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { ago } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Station } from '@/lib/types'
import { Button, Checkbox, Field, Notice, Section, Switch, Textarea } from '.'
import { BotsOff } from './bots'
import { MediaField } from './media-field'
import { Listen, VoicePick, firstVoice, useVoices } from './voice-pick'

type Access = Station['access']
interface Others {
  own: string[]
  turned: { site: string; times: number; last: string }[]
  ready: boolean
  wrong: string
  text: string
}

/** Who may have the station in their pages, and what the others hear. saved is how the station is now. */
export function SitesSection({ v, set, saved }: { v: Access; set: (x: Partial<Access>) => void; saved: Access }) {
  const s = useStation()
  const qc = useQueryClient()
  const key = [s.id, 'sites']
  const d = useQuery({ queryKey: key, enabled: v.only_sites, queryFn: () => api.get<Others>(s.base + '/sites'), refetchInterval: (q) => (saved.only_sites && q.state.data && !q.state.data.ready && !q.state.data.wrong ? 2500 : 30_000) }).data
  const voices = useVoices().data
  const i = v.invite
  const invite = (x: Partial<Access['invite']>) => set({ invite: { ...i, ...x } })
  const same = JSON.stringify(saved) === JSON.stringify(v)
  useEffect(() => void qc.invalidateQueries({ queryKey: key }), [JSON.stringify(saved)]) // eslint-disable-line
  const first = firstVoice(voices)
  useEffect(() => {
    if (v.only_sites && voices?.on && first && !i.voice && !i.media_id && !saved.only_sites) invite({ voice: first })
  }, [v.only_sites, voices?.on, first]) // eslint-disable-line
  const sites = v.sites ?? []
  return (
    <Section title={t('on_the_sites_of_others')} intro={t('on_the_sites_of_others_intro')}>
      <Switch checked={v.only_sites} onChange={(x) => set({ only_sites: x })} label={t('only_on_the_sites_i_choose')} help={t('only_on_the_sites_i_choose_help')} />
      {v.only_sites && (
        <>
          <Field label={t('sites_that_may')} help={d?.own.length ? t('sites_that_may_help_own', { own: d.own.join(', ') }) : t('sites_that_may_help')}>
            <Textarea rows={3} spellCheck={false} placeholder="example.com" value={sites.join('\n')} onChange={(e) => set({ sites: e.target.value.split(/[\n,]+/).map((x) => x.trim()) })} />
          </Field>
          <Checkbox checked={!v.no_directories} onChange={(x) => set({ no_directories: !x })} label={t('directories_too')} />
          <div className="grid gap-3">
            <h3 className="text-sm font-semibold">{t('what_the_others_hear')}</h3>
            {!i.media_id && (
              <>
                {voices && !voices.on ? (
                  <BotsOff text={t('the_invitation_needs_a_voice')} />
                ) : (
                  <>
                    <Field label={t('invite_says')}>
                      <Textarea rows={2} maxLength={400} placeholder={d?.text} value={i.text} onChange={(e) => invite({ text: e.target.value })} />
                    </Field>
                    <VoicePick value={i.voice} onChange={(voice) => invite({ voice })} hear={d ? { text: i.text || d.text, speed: 1 } : undefined} />
                    {i.voice && <Listen body={{ voice: i.voice, text: i.text || d?.text, speed: 1 }} off={!d} />}
                  </>
                )}
              </>
            )}
            <MediaField label={t('or_a_recording_of_yours')} help={t('or_a_recording_of_yours_help')} value={i.media_id} onChange={(media_id) => invite({ media_id })} />
            {!i.voice && !i.media_id && <Notice tone="amber">{t('without_an_invitation')}</Notice>}
            {same && d && (i.voice || i.media_id) && (d.wrong ? <Notice tone="amber">{d.wrong}</Notice> : <p className="text-note text-muted">{d.ready ? t('the_invitation_is_ready') : t('the_invitation_is_being_made')}</p>)}
          </div>
          {saved.only_sites && d && (
            <div className="grid gap-2">
              <h3 className="text-sm font-semibold">{t('sites_that_hear_the_invitation')}</h3>
              {d.turned.length === 0 && <p className="text-note text-muted">{t('no_site_so_far')}</p>}
              <ul className="grid gap-1">
                {d.turned.map((x) => {
                  const now = sites.includes(x.site)
                  return (
                    <li key={x.site} className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 border-b border-line py-1.5 last:border-0">
                      <span className="min-w-0 flex-1 basis-40 break-all">{x.site}</span>
                      <span className="text-note text-muted">{plural(x.times, 'invited_n_times', { when: ago(x.last) })}</span>
                      <Button small disabled={now} aria-label={t('let_site_in', { site: x.site })} onClick={() => set({ sites: [...sites.filter(Boolean), x.site] })}>
                        {now ? t('let_in_when_you_save') : t('let_it_in')}
                      </Button>
                    </li>
                  )
                })}
              </ul>
            </div>
          )}
        </>
      )}
    </Section>
  )
}
