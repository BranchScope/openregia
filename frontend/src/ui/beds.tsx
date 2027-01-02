import { useQuery } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router'
import { api } from '@/lib/api'
import type { Bed } from '@/lib/bed-player'
import { t } from '@/lib/i18n'
import type { Mixer } from '@/lib/mixer'
import { useStation } from '@/lib/station'
import { inkOn } from '@/public/color'
import { Act } from './desk-tools'
import type { Tool } from './desk-tools'
import { Button, ErrorBox, Loading, Panel, cx, useAction } from '.'

/** The keys of the first ones, with Shift: those that the points of the decks leave free. */
export const bedKeys = 'ZXCVBNMLOP'

/** The music that lasts as long as who talks, on the desk. */
export function Beds({ mixer, m, dj }: Tool) {
  const s = useStation() as ReturnType<typeof useStation> | null
  return dj ? <DjBeds mixer={mixer} m={m} dj={dj} /> : s ? <StationBeds mixer={mixer} m={m} /> : null
}

function StationBeds({ mixer, m }: Tool) {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'beds', 'desk'], queryFn: () => api.get<Bed[]>(s.base + '/studio/beds') })
  return (
    <Panel title={t('music_beds')} actions={s.can('studio') && !!q.data?.length && <Link className="text-sm font-semibold underline underline-offset-4" to={s.link('beds')}>{t('edit')}</Link>}>
      {q.error ? (
        <ErrorBox error={q.error} retry={q.refetch} />
      ) : !q.data ? (
        <Loading rows={2} />
      ) : q.data.length ? (
        <Grid mixer={mixer} m={m} beds={q.data} />
      ) : (
        <p className="max-w-[68ch] text-sm leading-relaxed text-muted">
          {t('beds_on_the_desk_none')}{' '}
          {s.can('studio') && <Link className="font-semibold text-ink underline underline-offset-4" to={s.link('beds')}>{t('choose_the_first_bed')}</Link>}
        </p>
      )}
    </Panel>
  )
}

/** Who has no account gets them with their name and password. */
function DjBeds({ mixer, m, dj }: Tool) {
  const [beds, setBeds] = useState<Bed[] | null>(null)
  const { run, busy } = useAction()
  return (
    <Panel title={t('music_beds')}>
      {!beds ? (
        <Button busy={busy === 'beds'} onClick={() => void run('beds', async () => setBeds(await api.post<Bed[]>(`/public/${dj!.short}/studio/beds`, dj!.creds())))}>
          {t('load_the_beds_of_the_station')}
        </Button>
      ) : beds.length ? (
        <Grid mixer={mixer} m={m} beds={beds} />
      ) : (
        <p className="text-sm text-muted">{t('beds_on_the_desk_none')}</p>
      )}
    </Panel>
  )
}

function Grid({ mixer, m, beds }: { mixer: () => Mixer; m: Mixer | null; beds: Bed[] }) {
  useEffect(() => m?.beds.prepare(beds.slice(0, bedKeys.length)), [m, beds])
  const on = beds.find((b) => m?.beds.state(b.id))
  const state = on ? m!.beds.state(on.id) : ''
  return (
    <>
      <ul className="grid grid-cols-2 gap-2.5 sm:grid-cols-4 xl:grid-cols-5">
        {beds.map((b, i) => (
          <li key={b.id} className="grid">
            <BedButton b={b} n={i + 1} m={m} press={() => void mixer().beds.press(b)} />
          </li>
        ))}
      </ul>
      <p role="status" className="mt-3 text-note leading-snug text-muted">
        {state === 'closing' ? t('the_bed_is_closing') : state === 'on' ? t(m!.voices() ? 'the_bed_goes_on_while_you_talk' : 'the_bed_waits_for_your_voice') : t('beds_on_the_desk_help')}
      </p>
    </>
  )
}

function BedButton({ b, n, m, press }: { b: Bed; n: number; m: Mixer | null; press: () => void }) {
  const state = m?.beds.state(b.id) ?? ''
  const at = useRef<HTMLSpanElement>(null)
  useEffect(() => {
    if (!state) return
    let id = requestAnimationFrame(function f() {
      if (at.current) at.current.style.left = `${(m!.beds.at / b.sound.long) * 100}%`
      id = requestAnimationFrame(f)
    })
    return () => cancelAnimationFrame(id)
  }, [state, m, b])
  const ink = inkOn(b.color)
  const part = (a: number, z: number) => ({ left: `${(a / b.sound.long) * 100}%`, width: `${((z - a) / b.sound.long) * 100}%`, background: ink })
  return (
    <Act
      id={`bed:${n}`}
      on={!!state}
      keys={bedKeys[n - 1] && `Shift+${bedKeys[n - 1]}`}
      onPress={press}
      style={{ background: b.color, color: ink }}
      className={cx('relative min-h-20! w-full touch-manipulation flex-col items-start! justify-start! gap-1! overflow-hidden rounded-panel! border-0! p-3! text-left select-none active:scale-[.97]', state && 'ring-3 ring-ink ring-offset-2 ring-offset-surface')}
    >
      <span className="line-clamp-2 leading-tight font-bold break-words">{b.name || b.title}</span>
      {bedKeys[n - 1] && <kbd className="rounded-[4px] border border-current/40 px-1.5 text-note font-semibold max-sm:hidden">⇧ {bedKeys[n - 1]}</kbd>}
      {/* the beginning, what goes round, and the hit */}
      <span aria-hidden className="absolute inset-x-2 bottom-1.5 h-1.5">
        <span className="absolute inset-y-0.5 rounded-full opacity-45" style={part(0, b.sound.from)} />
        <span className="absolute inset-y-0 rounded-full opacity-45" style={part(b.sound.from, b.sound.to)} />
        {b.sound.hit > 0 && <span className="absolute inset-y-0.5 rounded-full opacity-45" style={part(b.sound.hit, b.sound.long)} />}
        {state && <span ref={at} className="absolute -inset-y-1 w-0.75 rounded-full" style={{ background: ink }} />}
      </span>
    </Act>
  )
}
