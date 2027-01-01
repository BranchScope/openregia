import { Eye, Smartphone, Trash2, Users, Video, X } from 'lucide-react'
import { useEffect, useReducer, useRef, useState } from 'react'
import type { Camera, Cutting } from '@/lib/camera'
import type { Pace } from '@/lib/director'
import { t } from '@/lib/i18n'
import type { Mixer } from '@/lib/mixer'
import { Phones } from '@/lib/phones'
import { Button, Notice, Panel, Segmented, Tag, cx } from '.'
import { Shot } from './camera'
import { Meter } from './console'
import { busyTyping } from './pads'
import { PhoneLink } from './qr'

/** Several cameras, phones among them, and which one is seen: the one of who speaks, or the one chosen here. */
export function Cuts({ camera, c, m, url, link, creds }: { camera: () => Camera; c: Camera | null; m: Mixer | null; url: string; link: string; creds?: () => { user: string; password: string } }) {
  const [, draw] = useReducer((n: number) => n + 1, 0)
  const [adding, setAdding] = useState(false)
  const [late, setLate] = useState<Record<string, number>>({})
  const ref = useRef<Phones | null>(null)
  useEffect(() => () => (ref.current?.close(), void (ref.current = null)), [])
  const open = (renew = false) => {
    if (!ref.current) {
      const p = (ref.current = new Phones(url, creds))
      p.onchange = draw
      p.onfilm = (x, s) => {
        const was = camera().everybody.find((f) => f.id === x.id)
        if ((was?.stream ?? null) !== s) camera().face(x.id, x.name, s, true)
      }
      p.onlevel = (id, v) => camera().hear(id, v)
      p.onlag = (id, ms) => setLate((l) => ({ ...l, [id]: Math.round(ms) }))
      camera().oncut = () => p.light(camera().visible ? camera().faces.map((f) => f.id) : [])
    }
    ref.current.open(renew)
    setAdding(true)
  }
  const visible = !!c?.visible
  useEffect(() => ref.current?.light(visible ? c!.faces.map((f) => f.id) : [])) // eslint-disable-line
  const p = ref.current
  const able = c?.able ?? []
  const waiting = p?.list.filter((x) => !x.used && x.stream) ?? []
  const auto = c?.cutting ?? 'all'
  const pick = (how: Cutting, id = '') => camera().cut(how, id)
  const use = (id: string) => {
    if (auto === 'all' && !p!.list.some((x) => x.used)) pick('auto') // with phones around, all of them together is rarely what is wanted
    p!.use(id, true)
  }
  // Shift with a number: the numbers alone are the buttons of the jingles.
  const now = useRef({ able, auto, pick })
  now.current = { able, auto, pick }
  useEffect(() => {
    const down = (e: KeyboardEvent) => {
      const k = /^Digit(\d)$/.exec(e.code)
      const { able, auto, pick } = now.current
      if (!k || !e.shiftKey || e.ctrlKey || e.metaKey || e.altKey || able.length < 2 || auto === 'all' || busyTyping() || document.querySelector('dialog[open]')) return
      const f = able[Number(k[1]) - 1]
      if (k[1] !== '0' && !f) return
      e.preventDefault()
      e.stopImmediatePropagation()
      if (!e.repeat) pick(f ? 'one' : 'auto', f?.id)
    }
    addEventListener('keydown', down, true)
    return () => removeEventListener('keydown', down, true)
  }, [])
  const name = (f: { id: string; name: string }) => (f.id ? f.name : t('you'))
  return (
    <Panel
      title={t('several_cameras')}
      actions={
        <Button small icon={<Smartphone className="size-4" />} onClick={() => (p?.state === 'open' ? setAdding(!adding) : open())} busy={p?.state === 'connecting'} aria-expanded={adding}>
          {t('add_a_phone')}
        </Button>
      }
    >
      <div className="grid gap-5">
        <p className="text-sm text-muted">{t('several_cameras_intro')}</p>
        {p?.state === 'error' && <Notice tone="lamp">{p.error}</Notice>}
        {adding && p?.state === 'open' && (
          <div className="grid gap-4 rounded-panel bg-sunken p-4">
            <PhoneLink url={`${link}#${p.token}`} label={t('open_this_on_each_phone')} />
            <div className="flex flex-wrap justify-center gap-2">
              <Button small onClick={() => open(true)}>
                {t('make_a_new_link')}
              </Button>
              <Button small icon={<X className="size-4" />} onClick={() => setAdding(false)}>
                {t('close')}
              </Button>
            </div>
          </div>
        )}
        {waiting.length > 0 && (
          <ul className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3" aria-label={t('phones_that_wait')}>
            {waiting.map((x) => (
              <li key={x.id} className="grid gap-3 rounded-panel border-2 border-dashed border-line p-3">
                <div className="aspect-video overflow-hidden rounded-ctl bg-black">{x.stream && <Shot stream={x.stream} />}</div>
                <p className="text-sm break-words">
                  <strong>{x.name}</strong> {t('wants_to_film')}
                </p>
                <div className="flex flex-wrap gap-2">
                  <Button small variant="primary" icon={<Video className="size-4" />} onClick={() => use(x.id)}>
                    {t('use_this_camera')}
                  </Button>
                  <Button small icon={<Trash2 className="size-4" />} onClick={() => p!.remove(x.id)}>
                    {t('send_away')}
                  </Button>
                </div>
              </li>
            ))}
          </ul>
        )}
        {(able.length > 1 || auto !== 'all') && (
          <>
            <div className="flex flex-wrap items-center gap-x-5 gap-y-3">
              <Segmented
                label={t('who_is_seen')}
                value={auto}
                onChange={(v: Cutting) => pick(v, v === 'one' ? (c?.faces[0]?.id ?? '') : '')}
                options={[
                  { value: 'all', label: t('all_the_cameras_together') },
                  { value: 'auto', label: t('who_is_speaking') },
                  { value: 'one', label: t('the_one_i_choose') },
                ]}
              />
              {auto === 'auto' && (
                <Segmented
                  label={t('how_often_it_changes')}
                  value={c?.director.pace ?? 'usual'}
                  onChange={(v: Pace) => {
                    camera().director.pace = v
                    draw()
                  }}
                  options={[
                    { value: 'calm', label: t('pace_calm') },
                    { value: 'usual', label: t('pace_usual') },
                    { value: 'lively', label: t('pace_lively') },
                  ]}
                />
              )}
            </div>
            <ul className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
              {able.map((f, i) => {
                const seen = !!c?.faces.includes(f)
                const phone = p?.list.find((x) => x.id === f.id)
                const wide = c?.director.wide === f.id && auto === 'auto'
                return (
                  <li key={f.id || 'me'} className={cx('grid content-start gap-2 rounded-panel border-2 p-2', seen ? 'border-[#c9281e]' : 'border-line')}>
                    <button type="button" aria-pressed={auto === 'one' && seen} aria-label={t('show_the_camera_of', { name: name(f) })} disabled={auto === 'all'} onClick={() => pick('one', f.id)} className="relative block aspect-video overflow-hidden rounded-ctl bg-black">
                      <Shot stream={f.stream} />
                      {auto !== 'all' && i < 9 && <kbd className="absolute top-2 left-2 rounded bg-black/70 px-1.5 text-note font-bold text-white">⇧{i + 1}</kbd>}
                    </button>
                    <div className="flex flex-wrap items-center gap-2 text-sm">
                      <strong className="min-w-0 break-words">{name(f)}</strong>
                      {seen && <Tag tone={visible && m?.state === 'live' ? 'lamp' : undefined}>{visible && m?.state === 'live' ? t('on_air') : t('chosen_now')}</Tag>}
                      {phone && late[f.id] !== undefined && <span className="num text-note text-muted">{t('late_by_ms', { n: late[f.id] })}</span>}
                    </div>
                    <Meter get={() => c?.director.level(f.id) ?? 0} label={t('how_loud_it_is_there')} />
                    {(auto === 'auto' || phone) && (
                      <div className="flex flex-wrap gap-2">
                        {auto === 'auto' && (
                          <Button
                            small
                            aria-pressed={wide}
                            variant={wide ? 'primary' : undefined}
                            icon={<Users className="size-4" />}
                            onClick={() => {
                              camera().director.wide = wide ? null : f.id
                              draw()
                            }}
                          >
                            {t('it_sees_everybody')}
                          </Button>
                        )}
                        {phone && (
                          <Button small icon={<X className="size-4" />} onClick={() => p!.use(f.id, false)}>
                            {t('do_not_use_it')}
                          </Button>
                        )}
                      </div>
                    )}
                  </li>
                )
              })}
            </ul>
            {auto !== 'all' && (
              <p className="flex items-start gap-2 text-note text-muted">
                <Eye className="mt-0.5 size-3.5 shrink-0" />
                {auto === 'auto' ? t('how_it_follows_who_speaks') : t('press_a_camera_to_show_it')}
              </p>
            )}
          </>
        )}
      </div>
    </Panel>
  )
}
