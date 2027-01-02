import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Pause, Play, Plus } from 'lucide-react'
import { api } from '@/lib/api'
import { clock } from '@/lib/format'
import { t } from '@/lib/i18n'
import { preview, usePreview } from '@/lib/player'
import { useStation } from '@/lib/station'
import { Button, Dialog, ErrorBox, IconButton, Loading, useAction } from '.'

/** A sound made by OpenRegia, that belongs to nobody. */
interface Boxed {
  id: string
  group: 'audience' | 'bells' | 'stings' | 'noises' | 'beds'
  long: number
  have: boolean
}

const groups = (): [Boxed['group'], string][] => [
  ['audience', t('the_audience')],
  ['bells', t('bells')],
  ['stings', t('short_stings')],
  ['noises', t('noises')],
  ['beds', t('music_beds')],
]
const names = (): Record<string, string> => ({
  applause: t('box_applause'),
  applause_short: t('box_short_applause'),
  ovation: t('box_ovation'),
  laughs: t('box_laughs'),
  chuckles: t('box_chuckles'),
  cheer: t('box_cheer'),
  aww: t('box_aww'),
  ooh: t('box_ooh'),
  boo: t('box_boo'),
  crickets: t('box_crickets'),
  ding: t('box_ding'),
  ding_dong: t('box_ding_dong'),
  chimes: t('box_chimes'),
  church_bell: t('box_church_bell'),
  school_bell: t('box_school_bell'),
  sleigh_bells: t('box_sleigh_bells'),
  gong: t('box_gong'),
  ta_da: t('box_ta_da'),
  rimshot: t('box_rimshot'),
  drum_roll: t('box_drum_roll'),
  sad_trombone: t('box_sad_trombone'),
  right: t('box_right'),
  wrong: t('box_wrong'),
  winner: t('box_winner'),
  suspense: t('box_suspense'),
  news_flash: t('box_news_flash'),
  sparkle: t('box_sparkle'),
  countdown: t('box_countdown'),
  whoosh: t('box_whoosh'),
  riser: t('box_riser'),
  boom: t('box_boom'),
  thunder: t('box_thunder'),
  boing: t('box_boing'),
  pop: t('box_pop'),
  slide_up: t('box_slide_up'),
  slide_down: t('box_slide_down'),
  referee: t('box_referee'),
  air_horn: t('box_air_horn'),
  cash: t('box_cash'),
  clock: t('box_clock'),
  heartbeat: t('box_heartbeat'),
  phone: t('box_phone'),
  scratch: t('box_scratch'),
  typewriter: t('box_typewriter'),
  bed_news: t('box_bed_news'),
  bed_calm: t('box_bed_calm'),
  bed_bright: t('box_bed_bright'),
})

/** The box of effects: to listen to, and to take one by one. Without take they go on the buttons of the Studio. */
export function BoxDialog({ only, take, onClose }: { only?: Boxed['group']; take?: (id: string, name: string) => Promise<unknown>; onClose: () => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const pv = usePreview()
  const { run, busy } = useAction()
  const q = useQuery({ queryKey: [s.id, 'box'], queryFn: () => api.get<Boxed[]>(s.base + '/box') })
  const name = names()
  const add = (b: Boxed) =>
    run(b.id, async () => {
      if (take) return take(b.id, name[b.id])
      await api.post(`${s.base}/box/${b.id}`)
      await Promise.all(['box', 'pads', 'beds', 'media'].map((k) => qc.invalidateQueries({ queryKey: [s.id, k] })))
    })
  const close = () => {
    if (pv.track?.src.includes(`${s.base}/box/`)) preview.stop()
    onClose()
  }
  return (
    <Dialog open onClose={close} size="lg" title={t('box_of_effects')} footer={<Button onClick={close}>{t('close')}</Button>}>
      <p className="max-w-[68ch] text-sm text-muted">{t(take ? 'box_for_the_desk' : only ? 'box_beds_intro' : 'box_intro')}</p>
      {q.error ? (
        <ErrorBox error={q.error} retry={q.refetch} />
      ) : !q.data ? (
        <Loading />
      ) : (
        groups()
          .filter(([g]) => !only || g === only)
          .map(([g, title]) => (
            <section key={g} className="mt-5">
              {!only && <h3 className="mb-1 text-sm font-bold">{title}</h3>}
              <ul className="grid gap-x-6 sm:grid-cols-2">
                {q.data.filter((b) => b.group === g).map((b) => {
                  const src = `/api${s.base}/box/${b.id}/audio`
                  const on = pv.is(src)
                  const have = b.have && !take
                  return (
                    <li key={b.id} className="flex items-center gap-2 border-b border-line/60 py-1.5">
                      <IconButton label={on ? t('pause') : t('listen_to_title', { title: name[b.id] })} onClick={() => preview.toggle({ src, title: name[b.id] })}>
                        {on ? <Pause className="size-5" /> : <Play className="size-5" />}
                      </IconButton>
                      <span className="min-w-0 flex-1 text-sm font-semibold break-words">{name[b.id]}</span>
                      <span className="num text-note text-muted">{clock(b.long)}</span>
                      {have ? (
                        <span className="grid size-10 place-items-center text-brand" role="img" aria-label={t('added')}>
                          <Check className="size-5" />
                        </span>
                      ) : (
                        <IconButton label={t('add_name', { name: name[b.id] })} disabled={!!busy} onClick={() => void add(b)}>
                          <Plus className="size-5" />
                        </IconButton>
                      )}
                    </li>
                  )
                })}
              </ul>
            </section>
          ))
      )}
    </Dialog>
  )
}
