import { useQueryClient } from '@tanstack/react-query'
import {
  Activity, AudioLines, BookOpen, CalendarDays, ChevronsUpDown, Gauge, Headphones, History, KeyRound, LayoutGrid, ListMusic, ListOrdered, LogOut, Menu as MenuIcon, MessageSquare, Mic, Music, Palette, Pause, Play, Podcast, Power,
  Radio, RefreshCw, Server, Settings, Share2, SkipForward, Sliders, UserRound, Users, Webhook, X, FileText, Database, Tags, Archive, ScrollText, ShieldCheck,
} from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { Link, NavLink, Outlet, useLocation, useNavigate } from 'react-router'
import { api } from '@/lib/api'
import { clock, plural, songLabel } from '@/lib/format'
import { preview, usePreview, usePreviewTime } from '@/lib/player'
import { useMe, useMessages, useNow, useStation, useStatus } from '@/lib/station'
import { clearUploads, useUploads } from '@/lib/upload'
import { Button, IconButton, confirm, cx, useAction } from '.'
import { Nastro } from './nastro'

export function Wordmark({ className, name = 'OpenRegia' }: { className?: string; name?: string }) {
  return (
    <span className={cx('inline-flex min-w-0 items-center gap-2.5', className)}>
      <span className="lamp h-3.5 w-5 shrink-0 rounded-[3px]" data-on="true" />
      <span className="truncate text-lg leading-none font-extrabold [font-variation-settings:'wdth'_125]">{name}</span>
    </span>
  )
}

interface Item {
  to: string
  label: string
  icon: ReactNode
  show?: boolean
  end?: boolean
  badge?: number
}
const Nav = ({ title, items }: { title?: string; items: Item[] }) => {
  const l = items.filter((i) => i.show !== false)
  if (!l.length) return null
  return (
    <div className="grid gap-px">
      {title && <h2 className="px-3 pt-3 pb-1 text-[13px] font-medium text-rail-muted">{title}</h2>}
      {l.map((i) => (
        <NavLink
          key={i.to}
          to={i.to}
          end={i.end}
          className={({ isActive }) => cx('flex items-center gap-2.5 rounded-ctl px-3 py-1.5 text-sm font-medium transition [&>svg]:size-[17px] [&>svg]:shrink-0', isActive ? 'bg-white/14 font-bold text-white' : 'text-rail-ink/90 hover:bg-white/7')}
        >
          {i.icon}
          {i.label}
          {!!i.badge && <span className="num ml-auto rounded-full bg-[#d32f25] px-1.5 text-xs leading-5 font-bold text-white">{i.badge}</span>}
        </NavLink>
      ))}
    </div>
  )
}

function Rail({ children, open, close }: { children: ReactNode; open: boolean; close: () => void }) {
  const me = useMe().data
  const status = useStatus().data
  const qc = useQueryClient()
  const nav = useNavigate()
  return (
    <>
      {open && <div className="fixed inset-0 z-30 bg-black/50 lg:hidden" onClick={close} />}
      <aside className={cx('fixed inset-y-0 left-0 z-40 flex w-60 flex-col bg-rail text-rail-ink transition-transform lg:sticky lg:top-0 lg:h-dvh lg:translate-x-0', open ? 'translate-x-0' : '-translate-x-full max-lg:invisible')}>
        <div className="flex items-center justify-between px-5 pt-5 pb-4">
          <Link to="/stazioni" className="min-w-0">
            <Wordmark name={status?.name} />
          </Link>
          <button className="lg:hidden" aria-label="Chiudi il menu" onClick={close}>
            <X className="size-5" />
          </button>
        </div>
        <nav className="min-h-0 flex-1 overflow-y-auto px-2 pb-4" onClick={close}>
          {children}
        </nav>
        <div className="flex items-center gap-1 border-t border-rail-line p-2">
          <Link to="/account" className="flex min-w-0 flex-1 items-center gap-2.5 rounded-ctl px-3 py-2 text-sm font-medium hover:bg-white/7">
            <UserRound className="size-[17px] shrink-0" />
            <span className="truncate">{me?.user.name || me?.user.email}</span>
          </Link>
          <button
            aria-label="Esci"
            title="Esci"
            className="grid size-9 place-items-center rounded-ctl hover:bg-white/7"
            onClick={async () => {
              await api.post('/auth/logout').catch(() => {})
              qc.clear()
              nav('/accedi')
            }}
          >
            <LogOut className="size-[17px]" />
          </button>
        </div>
      </aside>
    </>
  )
}

function StationSwitch() {
  const s = useStation()
  const me = useMe().data
  const [open, setOpen] = useState(false)
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!open) return
    const f = (e: MouseEvent) => !ref.current?.contains(e.target as Node) && setOpen(false)
    addEventListener('click', f)
    return () => removeEventListener('click', f)
  }, [open])
  const cur = me?.stations.find((x) => x.id === s.id)
  return (
    <div ref={ref} className="relative mb-1" onClick={(e) => e.stopPropagation()}>
      <button onClick={() => setOpen(!open)} aria-expanded={open} className="flex w-full items-center gap-2.5 rounded-ctl border border-rail-line px-3 py-2 text-left hover:bg-white/7">
        <span className="size-3 shrink-0 rounded-full" style={{ background: cur?.accent || '#e4572e' }} />
        <span className="min-w-0 flex-1 truncate text-sm font-bold">{cur?.name}</span>
        <ChevronsUpDown className="size-4 text-rail-muted" />
      </button>
      {open && (
        <div className="absolute inset-x-0 top-full z-10 mt-1 max-h-72 overflow-y-auto rounded-ctl border border-rail-line bg-rail p-1 shadow-xl">
          {me?.stations.map((x) => (
            <Link key={x.id} to={`/stazione/${x.id}`} onClick={() => setOpen(false)} className="flex items-center gap-2.5 rounded-[4px] px-2.5 py-2 text-sm font-medium hover:bg-white/10">
              <span className="size-3 shrink-0 rounded-full" style={{ background: x.accent || '#e4572e' }} />
              <span className="truncate">{x.name}</span>
            </Link>
          ))}
          <Link to="/stazioni" onClick={() => setOpen(false)} className="mt-1 flex items-center gap-2.5 border-t border-rail-line px-2.5 pt-2.5 pb-1.5 text-sm font-medium text-rail-muted hover:text-white">
            <LayoutGrid className="size-4" />
            Tutte le stazioni
          </Link>
        </div>
      )}
    </div>
  )
}

/** Barra sempre in vista: stato della trasmissione, nastro e comandi essenziali. */
function OnAirBar({ menu }: { menu: () => void }) {
  const s = useStation()
  const home = useLocation().pathname.replace(/\/$/, '') === s.link()
  const o = s.overview
  const now = useNow()
  const { run, busy } = useAction()
  const pv = usePreview()
  const live = !!o?.live
  const on = !!o?.status.running
  const cur = o?.on_air
  const src = o ? (o.nowplaying.listen_url.startsWith('http') ? new URL(o.nowplaying.listen_url).pathname : o.nowplaying.listen_url) : ''
  const left = cur && !cur.is_live ? cur.duration - (now - new Date(cur.started_at).getTime()) / 1000 : 0
  return (
    <div className="sticky top-0 z-20 bg-rail text-rail-ink">
      <div className="flex items-center gap-4 px-4 py-2.5 sm:px-6">
        <button className="lg:hidden" aria-label="Apri il menu" onClick={menu}>
          <MenuIcon className="size-6" />
        </button>
        <div className="flex min-w-0 flex-1 items-center gap-3 md:w-60 md:flex-none">
          <span className="lamp h-4 w-6 shrink-0 rounded-[3px]" data-on={on} data-live={live} />
          <div className="min-w-0">
            <div className="truncate text-sm leading-tight font-bold">{!o ? '…' : live ? `In diretta: ${o.live!.name}` : on ? 'In onda' : 'Spenta'}</div>
            <div className="narrow truncate text-[13px] leading-tight text-rail-muted" title={cur ? songLabel(cur) : undefined}>
              {on && cur ? (
                <>
                  {songLabel(cur)}
                  {!cur.is_live && <span className="num"> ({clock(Math.max(0, left))})</span>}
                </>
              ) : on ? (
                'In attesa del prossimo brano'
              ) : (
                'Nessun audio in uscita'
              )}
            </div>
          </div>
        </div>
        {home ? (
          <div className="hidden flex-1 md:block" />
        ) : (
          <Link to={s.link('coda')} className="hidden min-w-0 flex-1 md:block" aria-label="Apri la coda">
            <Nastro />
          </Link>
        )}
        <div className="flex shrink-0 items-center gap-1">
          <Link to={s.link('ascoltatori')} title={`${plural(o?.listeners ?? 0, 'ascoltatore', 'ascoltatori')}, ${o?.unique ?? 0} unici`} className="num flex items-center gap-1.5 rounded-ctl px-2.5 py-2 text-sm font-bold hover:bg-white/10">
            <Headphones className="size-4" />
            {o?.listeners ?? 0}
          </Link>
          <BarButton label={pv.is(src) ? 'Smetti di ascoltare' : 'Ascolta la radio'} disabled={!on} onClick={() => preview.toggle({ src, title: `${o!.station.name} in diretta`, live: true })}>
            {pv.is(src) ? <Pause className="size-[18px]" /> : <Play className="size-[18px]" />}
          </BarButton>
          {s.can('broadcast') && (
            <BarButton label="Salta il brano" disabled={!on || live || busy === 'skip'} onClick={() => run('skip', () => api.post(s.base + '/skip'))}>
              <SkipForward className="size-[18px]" />
            </BarButton>
          )}
        </div>
      </div>
    </div>
  )
}
const BarButton = ({ label, ...p }: { label: string; disabled?: boolean; onClick: () => void; children: ReactNode }) => (
  <button type="button" aria-label={label} title={label} {...p} className="grid size-9 place-items-center rounded-ctl transition hover:bg-white/10 disabled:opacity-35 disabled:hover:bg-transparent" />
)

function RestartNotice() {
  const s = useStation()
  const { run, busy } = useAction()
  const st = s.overview?.station
  if (!st?.needs_restart || !s.overview?.status.running || !s.can('broadcast')) return null
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 bg-amber-soft px-4 py-2.5 text-sm sm:px-8">
      <span>
        <strong>Alcune modifiche non sono ancora in onda.</strong> Applicandole si sente una pausa di pochi secondi; gli ascoltatori restano collegati.
      </span>
      <Button small variant="primary" icon={<RefreshCw className="size-4" />} busy={busy === 'r'} onClick={() => run('r', () => api.post(s.base + '/restart'), 'Modifiche in onda')}>
        Applica le modifiche
      </Button>
    </div>
  )
}

export function StationShell() {
  const s = useStation()
  const [open, setOpen] = useState(false)
  const unread = useMessages().data?.unread
  const st = s.overview?.station
  return (
    <div className="lg:grid lg:grid-cols-[15rem_1fr]">
      <Rail open={open} close={() => setOpen(false)}>
        <StationSwitch />
        <Nav items={[{ to: s.link(), label: 'Panoramica', icon: <Gauge />, end: true }]} />
        <Nav
          title="Programmazione"
          items={[
            { to: s.link('musica'), label: 'Musica', icon: <Music /> },
            { to: s.link('playlist'), label: 'Playlist', icon: <ListMusic /> },
            { to: s.link('palinsesto'), label: 'Palinsesto', icon: <CalendarDays /> },
            { to: s.link('coda'), label: 'Coda', icon: <ListOrdered /> },
          ]}
        />
        <Nav
          title="Dirette"
          items={[
            { to: s.link('studio'), label: 'Studio', icon: <Mic />, show: s.can('studio') },
            { to: s.link('dj'), label: 'DJ e registrazioni', icon: <AudioLines /> },
            { to: s.link('messaggi'), label: 'Messaggi e richieste', icon: <MessageSquare />, badge: unread },
          ]}
        />
        <Nav
          title="Pubblico"
          items={[
            { to: s.link('ascoltatori'), label: 'Ascoltatori', icon: <Headphones />, show: s.can('reports') },
            { to: s.link('statistiche'), label: 'Statistiche', icon: <Activity />, show: s.can('reports') },
            { to: s.link('storico'), label: 'Brani trasmessi', icon: <History />, show: s.can('reports') },
            { to: s.link('podcast'), label: 'Podcast', icon: <Podcast /> },
          ]}
        />
        <Nav
          title="Stazione"
          items={[
            { to: s.link('ascolto'), label: 'Punti di ascolto', icon: <Radio /> },
            { to: s.link('integrazioni'), label: 'Integrazioni', icon: <Webhook /> },
            { to: s.link('aspetto'), label: 'Pagina pubblica', icon: <Palette />, show: s.can('profile') },
            { to: s.link('audio'), label: 'Audio', icon: <Sliders />, show: s.can('profile') },
            { to: s.link('impostazioni'), label: 'Impostazioni', icon: <Settings />, show: s.can('profile') },
            { to: s.link('log'), label: 'Log', icon: <FileText />, show: s.can('logs') },
          ]}
        />
        {st?.enable_public_page && (
          <div className="px-1 pt-4">
            <a href={`/${st.short_name}`} target="_blank" rel="noreferrer" className="flex items-center gap-2.5 rounded-ctl px-2 py-2 text-sm font-medium text-rail-muted hover:text-white">
              <Share2 className="size-[17px]" />
              Apri la pagina pubblica
            </a>
          </div>
        )}
      </Rail>
      <div className="min-w-0">
        <OnAirBar menu={() => setOpen(true)} />
        <RestartNotice />
        <main className="pb-24">
          <Outlet />
        </main>
      </div>
      <Dock />
    </div>
  )
}

export function SystemShell() {
  const me = useMe().data!
  const [open, setOpen] = useState(false)
  const has = (g: string) => me.global.includes(g)
  return (
    <div className="lg:grid lg:grid-cols-[15rem_1fr]">
      <Rail open={open} close={() => setOpen(false)}>
        <Nav items={[{ to: '/stazioni', label: 'Le mie stazioni', icon: <LayoutGrid />, end: true }]} />
        <Nav
          title="Sistema"
          items={[
            { to: '/sistema', label: 'Impostazioni', icon: <Settings />, show: has('settings'), end: true },
            { to: '/sistema/utenti', label: 'Utenti e ruoli', icon: <Users />, show: has('users') },
            { to: '/sistema/archivi', label: 'Archivi', icon: <Database />, show: has('storage') },
            { to: '/sistema/backup', label: 'Backup', icon: <Archive />, show: has('backups') },
            { to: '/sistema/campi', label: 'Campi personalizzati', icon: <Tags />, show: has('custom_fields') },
            { to: '/sistema/stato', label: 'Stato del server', icon: <Server />, show: has('logs') || has('settings') },
            { to: '/sistema/registro', label: 'Registro attività', icon: <ScrollText />, show: has('logs') },
          ]}
        />
        <Nav
          title="Il mio account"
          items={[
            { to: '/account', label: 'Profilo', icon: <UserRound />, end: true },
            { to: '/account/sicurezza', label: 'Accesso e sicurezza', icon: <ShieldCheck /> },
            { to: '/account/chiavi', label: 'Chiavi API', icon: <KeyRound /> },
            { to: '/account/api', label: 'Documentazione API', icon: <BookOpen /> },
          ]}
        />
      </Rail>
      <div className="min-w-0">
        <div className="flex items-center gap-3 bg-rail px-4 py-3 text-rail-ink lg:hidden">
          <button aria-label="Apri il menu" onClick={() => setOpen(true)}>
            <MenuIcon className="size-6" />
          </button>
          <Wordmark />
        </div>
        <main className="pb-24">
          <Outlet />
        </main>
      </div>
      <Dock />
    </div>
  )
}

/** In basso: preascolto e caricamenti in corso, visibili anche cambiando pagina. */
function Dock() {
  const { track, playing } = usePreview()
  const jobs = useUploads()
  const busy = jobs.filter((j) => j.state === 'send' || j.state === 'wait')
  const bad = jobs.filter((j) => j.state === 'error')
  const [list, setList] = useState(false)
  const total = jobs.reduce((a, j) => a + j.size, 0)
  const sent = jobs.reduce((a, j) => a + j.sent, 0)
  if (!track && !jobs.length) return null
  return (
    <div className="pointer-events-none fixed inset-x-0 bottom-0 z-20 flex flex-wrap items-end justify-end gap-3 p-4 lg:left-60">
      {jobs.length > 0 && (
        <div className="pointer-events-auto w-full max-w-sm rounded-panel border border-line bg-surface shadow-xl">
          {(list || (!busy.length && bad.length > 0)) && (
            <ul className="max-h-64 overflow-y-auto border-b border-line p-3 text-[13px]">
              {(list ? jobs : bad).map((j) => (
                <li key={j.id} className="flex items-start justify-between gap-3 py-1">
                  <span className="min-w-0">
                    <span className="block truncate font-medium">{j.name}</span>
                    {j.error && <span className="text-lamp">{j.error}</span>}
                  </span>
                  <span className="num shrink-0 text-muted">{j.state === 'done' ? 'Fatto' : j.state === 'error' ? 'Errore' : j.state === 'wait' ? 'In attesa' : `${Math.round((j.sent / j.size) * 100)}%`}</span>
                </li>
              ))}
            </ul>
          )}
          <div className="flex items-center gap-3 p-3">
            <button className="min-w-0 flex-1 text-left text-sm" onClick={() => setList(!list)}>
              <span className="font-semibold">{busy.length ? `Carico ${plural(busy.length, 'file', 'file')}` : bad.length ? `${plural(bad.length, 'file non caricato', 'file non caricati')}` : 'Caricamento completato'}</span>
              <span className="mt-1.5 block h-1.5 overflow-hidden rounded-full bg-brand-soft">
                <span className={cx('block h-full transition-all', bad.length && !busy.length ? 'bg-lamp' : 'bg-brand')} style={{ width: `${total ? (sent / total) * 100 : 0}%` }} />
              </span>
            </button>
            {!busy.length && (
              <IconButton label="Chiudi" onClick={clearUploads}>
                <X className="size-4" />
              </IconButton>
            )}
          </div>
        </div>
      )}
      {track && <PreviewBar title={track.title} live={!!track.live} src={track.src} playing={playing} />}
    </div>
  )
}
function PreviewBar({ title, live, src, playing }: { title: string; live: boolean; src: string; playing: boolean }) {
  const t = usePreviewTime()
  return (
    <div className="pointer-events-auto flex w-full max-w-md items-center gap-2 rounded-panel border border-line bg-surface p-2 shadow-xl">
      <IconButton label={playing ? 'Pausa' : 'Riproduci'} onClick={() => preview.toggle({ src, title, live })}>
        {playing ? <Pause className="size-5" /> : <Play className="size-5" />}
      </IconButton>
      <div className="min-w-0 flex-1">
        <div className="truncate text-sm font-semibold">{title}</div>
        {!live && <input type="range" aria-label="Posizione" className="h-4 w-full accent-(--c-brand)" min={0} max={t.length || 1} step={0.1} value={t.at} onChange={(e) => t.seek(Number(e.target.value))} />}
      </div>
      {!live && (
        <span className="num text-[13px] text-muted">
          {clock(t.at)} / {clock(t.length)}
        </span>
      )}
      <IconButton label="Chiudi" onClick={preview.stop}>
        <X className="size-4" />
      </IconButton>
    </div>
  )
}

export function usePower() {
  const s = useStation()
  const { run, busy } = useAction()
  return {
    busy,
    start: () => run('power', () => api.post(s.base + '/start'), 'La stazione è in onda'),
    stop: async () => {
      if (await confirm({ title: 'Fermare la trasmissione?', body: 'La radio smette di suonare per tutti gli ascoltatori finché non la riaccendi.', action: 'Ferma la trasmissione', danger: true })) await run('power', () => api.post(s.base + '/stop'), 'Trasmissione ferma')
    },
  }
}
export const PowerIcon = Power
export const useSection = () => useLocation().pathname
