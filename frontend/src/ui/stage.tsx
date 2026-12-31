import { useQuery } from '@tanstack/react-query'
import { ImagePlus, MonitorUp, Plus, Trash2, Users } from 'lucide-react'
import { useEffect, useReducer, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { api } from '@/lib/api'
import { cameraSupported } from '@/lib/camera'
import type { Camera } from '@/lib/camera'
import { plural, t } from '@/lib/i18n'
import { screenSupported } from '@/lib/stage'
import type { Mix, Title } from '@/lib/stage'
import { Button, FilePick, IconButton, Input, Panel, Segmented, Select, Tag, cx, toast } from '.'
import { Shot } from './camera'

/** One of the things that can be in the video. */
function Source({ on, onClick, name, children }: { on: boolean; onClick: () => void; name: string; children: ReactNode }) {
  return (
    <button type="button" aria-pressed={on} onClick={onClick} className={cx('grid w-32 content-start gap-1.5 rounded-ctl border-2 p-1.5 text-left text-note font-semibold transition', on ? 'border-lamp bg-lamp/10' : 'border-line hover:bg-sunken')}>
      <span className="grid aspect-video w-full place-items-center overflow-hidden rounded-[3px] bg-[#101416] text-white">{children}</span>
      <span className="truncate">{name}</span>
    </button>
  )
}

/** The video desk: the host puts pictures, titles and the screen of the computer in the live video. */
export function StagePanel({ camera, c, live, short }: { camera: () => Camera; c: Camera | null; live: boolean; short?: string }) {
  const [, draw] = useReducer((n: number) => n + 1, 0)
  const [secs, setSecs] = useState(8)
  const [open, setOpen] = useState(false)
  const out = useRef<{ c: Camera; stream: MediaStream }>(null)
  const look = useQuery({ queryKey: ['pub', short, 'look'], queryFn: () => api.get<{ branding: { accent: string } }>(`/public/${short}/look`), staleTime: 60_000, enabled: !!short })
  const accent = look.data?.branding.accent
  const st = c?.stage
  useEffect(() => void (st && accent && (st.accent = accent)), [st, accent])
  if (!cameraSupported()) return null
  if (!open || !c || !st)
    return (
      <Panel
        title={t('the_video_desk')}
        actions={
          <Button small onClick={() => (camera(), setOpen(true))}>
            {t('open_the_video_desk')}
          </Button>
        }
      >
        <p className="text-sm text-muted">{t('the_video_desk_intro')}</p>
      </Panel>
    )
  if (out.current?.c !== c) out.current = { c, stream: c.canvas.captureStream(15) }
  const share = () => void st.share().catch((e) => e.name !== 'NotAllowedError' && toast(t('this_screen_cannot_be_shared'), 'error'))
  const edit = (i: number, x: Partial<Title>) => {
    const was = st.titles[i]
    const now = { ...was, ...x }
    if (st.title === was) st.title = now
    st.write(st.titles.map((y, j) => (j === i ? now : y)))
    draw()
  }
  return (
    <Panel title={t('the_video_desk')} actions={live && c.visible && c.server?.video ? <Tag tone="lamp">{t('on_air')}</Tag> : undefined}>
      <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,26rem)]">
        <div className="grid gap-3">
          <div data-stage className="aspect-video w-full overflow-hidden rounded-panel bg-[#101416]">{st.active || c.everybody.length ? <Shot stream={out.current.stream} /> : <p className="grid size-full place-items-center p-6 text-center text-sm text-white/70">{t('choose_what_goes_in_the_video')}</p>}</div>
          <p className="text-note text-muted">{live ? (c.server?.video ? t('this_is_what_leaves_this_page') : t('no_live_video_is_on')) : t('try_it_nobody_sees_it_until')}</p>
        </div>
        <div className="grid gap-6">
          <section className="grid gap-2">
            <h3 className="text-sm font-semibold">{t('what_is_in_the_video')}</h3>
            <div className="flex flex-wrap gap-2">
              <Source on={!st.on} onClick={() => st.show('')} name={t('only_the_cameras')}>
                <Users className="size-6 opacity-80" />
              </Source>
              {screenSupported() && (
                <Source on={st.on === 'screen'} onClick={() => (st.screen ? st.show('screen') : share())} name={st.screen ? t('your_screen') : t('share_the_screen')}>
                  {st.screen ? <Shot stream={st.screen.stream} /> : <MonitorUp className="size-6 opacity-80" />}
                </Source>
              )}
              {st.pictures.map((p) => (
                <div key={p.id} className="relative">
                  <Source on={st.on === p.id} onClick={() => st.show(p.id)} name={p.name}>
                    <img src={p.url} alt="" className="size-full object-cover" />
                  </Source>
                  <IconButton label={t('remove_name', { name: p.name })} className="absolute top-2 right-2 size-7 bg-black/60 text-white hover:bg-black hover:text-white" onClick={() => st.drop(p.id)}>
                    <Trash2 className="size-3.5" />
                  </IconButton>
                </div>
              ))}
            </div>
            <div className="flex flex-wrap gap-2">
              <FilePick accept="image/*" multiple onFiles={(l) => void st.add(l).then((n) => n && toast(plural(n, 'n_pictures_cannot_be_read'), 'error'))}>
                <ImagePlus className="size-4" />
                {t('add_pictures')}
              </FilePick>
              {st.screen && <Button onClick={() => st.unshare()}>{t('stop_sharing_the_screen')}</Button>}
            </div>
          </section>
          {st.on && (
            <section className="grid justify-items-start gap-2">
              <h3 className="text-sm font-semibold">{t('and_the_cameras')}</h3>
              <Segmented
                label={t('and_the_cameras')}
                value={st.mix}
                onChange={(m: Mix) => st.setMix(m)}
                options={[
                  { value: 'corner', label: t('small_in_a_corner') },
                  { value: 'side', label: t('beside_it') },
                  { value: 'whole', label: t('hidden_cameras') },
                ]}
              />
            </section>
          )}
          <section className="grid gap-2">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 className="text-sm font-semibold">{t('titles_of_the_video')}</h3>
              <Select aria-label={t('how_long_a_title_stays')} className="w-auto" value={secs} onChange={(e) => setSecs(+e.target.value)}>
                {[5, 8, 15].map((n) => (
                  <option key={n} value={n}>
                    {plural(n, 'n_seconds')}
                  </option>
                ))}
                <option value={0}>{t('until_i_take_it_away')}</option>
              </Select>
            </div>
            {st.titles.map((x, i) => (
              <div key={i} className="grid grid-cols-[minmax(0,1fr)_auto] items-start gap-2 rounded-ctl border border-line p-2">
                <div className="grid gap-1.5">
                  <Input aria-label={t('name_or_subject')} placeholder={t('name_or_subject')} value={x.big} maxLength={80} onChange={(e) => edit(i, { big: e.target.value })} />
                  <Input aria-label={t('second_line')} placeholder={t('second_line')} value={x.small} maxLength={120} onChange={(e) => edit(i, { small: e.target.value })} />
                </div>
                <div className="grid gap-1.5">
                  <Button small variant={st.title === x ? 'primary' : 'soft'} aria-pressed={st.title === x} disabled={!x.big.trim() && !x.small.trim()} onClick={() => st.say(st.title === x ? null : x, secs)}>
                    {st.title === x ? t('take_it_away') : t('show_the_title')}
                  </Button>
                  <IconButton label={t('delete')} className="justify-self-end" onClick={() => (st.title === x && st.say(null), st.write(st.titles.filter((_, j) => j !== i)), draw())}>
                    <Trash2 className="size-4" />
                  </IconButton>
                </div>
              </div>
            ))}
            <Button small className="justify-self-start" icon={<Plus className="size-4" />} onClick={() => (st.write([...st.titles, { big: '', small: '' }]), draw())}>
              {t('add_a_title')}
            </Button>
            <p className="text-note text-muted">{t('while_a_title_is_on')}</p>
          </section>
        </div>
      </div>
    </Panel>
  )
}
