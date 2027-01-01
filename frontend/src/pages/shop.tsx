import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, Pause, Play, RefreshCw } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router'
import { api } from '@/lib/api'
import { bytes } from '@/lib/format'
import { locale, t } from '@/lib/i18n'
import { useMe, useStation } from '@/lib/station'
import type { Automation, Piece, Station, Theme } from '@/lib/types'
import { Button, Dialog, Empty, ErrorBox, Field, FormDialog, IconButton, Loading, Page, Segmented, Select, confirm, toast, useAction } from '@/ui'
import { AutomationForm } from './automations'
import { lookImage } from './themes'

type Kind = 'theme' | 'layout' | 'automation' | 'jingle' | 'extension'
interface Item {
  id: string
  kind: Kind
  name: Record<string, string>
  about: Record<string, string>
  author: string
  home: string
  license: string
  version: string
  file: { size: number }
  preview?: object
}
type Layouts = Record<string, Piece[]>

/** In the language of whoever reads, when somebody has written it. */
const words = (x: Record<string, string> = {}) => x[locale] ?? x[locale.split('-')[0]] ?? x.en ?? ''
const kinds = (): [Kind, string][] => [
  ['theme', t('themes_of_the_shop')],
  ['layout', t('looks_of_the_video')],
  ['jingle', t('jingles')],
  ['automation', t('automations')],
  ['extension', t('extensions')],
]

/** Things made by others, all free: each goes to its place with a click. */
export function ShopPage() {
  const s = useStation()
  const admin = useMe().data!.user.is_admin
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const q = useQuery({ queryKey: ['shop'], staleTime: 600_000, retry: false, queryFn: () => api.get<Item[]>('/shop') })
  const st = useQuery({ queryKey: [s.id, 'station'], queryFn: () => api.get<Station>(s.base) })
  const [only, setOnly] = useState<Kind | ''>('')
  const [form, setForm] = useState<Partial<Automation> | null>(null)
  const [sharing, setSharing] = useState(false)
  const may: Record<Kind, boolean> = { theme: s.can('profile'), layout: s.can('webhooks'), automation: s.can('webhooks'), jingle: s.can('media'), extension: !!admin }
  const all = kinds().flatMap(([k]) => (q.data ?? []).filter((x) => x.kind === k && may[k]))
  const list = all.filter((x) => !only || x.kind === only)

  const take = (x: Item) =>
    run(x.id, async () => {
      if (x.kind === 'jingle') {
        await api.post(`${s.base}/shop/${x.id}`)
        void qc.invalidateQueries({ queryKey: [s.id, 'media'] })
        return toast(t('name_is_in_the_folder_jingles', { name: words(x.name) }))
      }
      if (x.kind === 'extension') {
        await api.post(`/shop/${x.id}`)
        void qc.invalidateQueries({ queryKey: ['extensions'] })
        return toast(t('name_waits_for_your_yes_in', { name: words(x.name) }))
      }
      if (x.kind === 'automation') return setForm({ ...(await api.get<Partial<Automation>>(`/shop/${x.id}`)), name: words(x.name) })
      if (x.kind === 'theme') {
        const now = await api.get<Station>(s.base) // somebody else may have saved another theme meanwhile
        const id = x.id.replace(/^.*\//, '').replaceAll('-', '').slice(0, 24)
        const theme: Theme = { ...(await api.get<Theme>(`/shop/${x.id}`)), id, name: words(x.name) }
        const r = await api.put<Station>(s.base, { branding: { themes: [...(now.branding.themes ?? []).filter((y) => y.id !== id), theme] } })
        qc.setQueryData([s.id, 'station'], r)
        void qc.invalidateQueries({ queryKey: ['pub', r.short_name] })
        return toast(t('name_is_among_your_themes', { name: theme.name }))
      }
      if (!(await confirm({ title: t('use_this_look_in_the_live'), body: t('it_takes_the_place_of_the'), action: t('use_it') }))) return
      const { layouts } = await api.get<{ layouts: Layouts }>(`/shop/${x.id}`)
      await api.put(s.base + '/video', { layouts })
      for (const k of ['video', 'station']) void qc.invalidateQueries({ queryKey: [s.id, k] })
      toast(t('the_live_video_has_the_new_look'))
    })

  return (
    <Page
      title={t('shop')}
      intro={t('things_made_by_others_all_free')}
      actions={
        <>
          <Button onClick={() => setSharing(true)}>{t('share_something_of_yours')}</Button>
          <IconButton label={t('read_the_list_again')} onClick={() => run('again', async () => qc.setQueryData(['shop'], await api.get('/shop?again=1')))}>
            <RefreshCw className="size-4" />
          </IconButton>
        </>
      }
    >
      {q.error ? (
        <ErrorBox error={q.error} />
      ) : !q.data ? (
        <Loading />
      ) : (
        <>
          <Segmented label={t('kind')} value={only} onChange={setOnly} options={[['', t('everything')] as [Kind | '', string], ...kinds().filter(([k]) => all.some((x) => x.kind === k))].map(([value, label]) => ({ value, label }))} />
          {!list.length && <Empty title={t('nothing_here_yet')} />}
          <ul className="grid gap-x-8 gap-y-6 sm:grid-cols-2 xl:grid-cols-3">
            {list.map((x) => (
              <li key={x.id} className="grid content-start gap-2 border-t border-line pt-4">
                <Preview x={x} />
                <h2 className="text-base leading-tight font-bold">{words(x.name)}</h2>
                <p className="text-sm">{words(x.about)}</p>
                <p className="text-note text-muted">
                  {kinds().find(([k]) => k === x.kind)?.[1]} ·{' '}
                  {x.home ? (
                    <a className="underline" href={x.home} target="_blank" rel="noreferrer">
                      {x.author}
                    </a>
                  ) : (
                    x.author
                  )}{' '}
                  · {x.license} · {bytes(x.file.size)}
                </p>
                <div className="flex flex-wrap gap-2">
                  {x.kind === 'jingle' && <Sound src={`/api/shop/${x.id}/preview`} name={words(x.name)} />}
                  <Button small icon={<Download className="size-4" />} busy={busy === x.id} onClick={() => take(x)}>
                    {t('take_it')}
                  </Button>
                </div>
              </li>
            ))}
          </ul>
        </>
      )}
      {form && (
        <AutomationForm
          x={form}
          onClose={() => setForm(null)}
          again={() => {
            void qc.invalidateQueries({ queryKey: [s.id, 'automations'] })
            toast(t('the_automation_is_on'))
          }}
        />
      )}
      {sharing && st.data && <Share st={st.data} onClose={() => setSharing(false)} />}
    </Page>
  )
}

/** A theme is drawn, a layout is drawn; a jingle has its button. */
function Preview({ x }: { x: Item }) {
  const paper = useQuery({ queryKey: ['shop', x.id], staleTime: Infinity, enabled: x.kind === 'theme' || x.kind === 'layout', queryFn: () => api.get<Theme & { layouts: Layouts }>(`/shop/${x.id}`) }).data
  if (x.kind === 'jingle') return null
  if (x.preview) return <img src={`/api/shop/${x.id}/preview`} alt="" loading="lazy" className="aspect-video w-full rounded-ctl bg-sunken object-cover" />
  if (x.kind === 'theme' && paper)
    return (
      <div className="relative aspect-video overflow-hidden rounded-ctl" style={{ background: paper.page }}>
        <img src={lookImage(paper.look)} alt="" className="absolute inset-x-[18%] top-[14%] w-[64%] rounded-ctl shadow-lg" />
        <span className="absolute inset-x-0 bottom-0 h-2" style={{ background: paper.accent }} />
      </div>
    )
  if (x.kind === 'layout' && paper)
    return (
      <div aria-hidden className="relative aspect-video overflow-hidden rounded-ctl bg-rail">
        {(paper.layouts.wide ?? []).map((p) => (
          <span key={p.id} className={p.id === 'cover' ? 'absolute bg-brand' : 'absolute rounded-[2px] bg-white/35'} style={{ left: `${p.x / 12.8}%`, top: `${p.y / 7.2}%`, width: `${p.w / 12.8}%`, height: `${p.h / 7.2}%` }} />
        ))}
      </div>
    )
  return null
}

function Sound({ src, name }: { src: string; name: string }) {
  const ref = useRef<HTMLAudioElement | null>(null)
  const [on, setOn] = useState(false)
  useEffect(() => () => ref.current?.pause(), [])
  const press = () => {
    if (on) return ref.current?.pause()
    ref.current ??= Object.assign(new Audio(src), { onpause: () => setOn(false), onended: () => setOn(false) })
    ref.current.currentTime = 0
    void ref.current.play().then(
      () => setOn(true),
      () => toast(t('it_cant_be_heard_now')),
    )
  }
  return (
    <Button small icon={on ? <Pause className="size-4" /> : <Play className="size-4" />} onClick={press} aria-label={on ? t('stop') : t('listen_to_name', { name })}>
      {on ? t('stop') : t('listen')}
    </Button>
  )
}

/** Makes the file that goes in the shop, without what belongs to this station only. */
function Share({ st, onClose }: { st: Station; onClose: () => void }) {
  const s = useStation()
  const look = useQuery({ queryKey: [s.id, 'video'], queryFn: () => api.get<{ settings: { layouts?: Layouts | null } }>(s.base + '/video') }).data?.settings.layouts
  const auto = useQuery({ queryKey: [s.id, 'automations'], enabled: s.can('webhooks'), queryFn: () => api.get<Automation[]>(s.base + '/automations') })
  const things: { id: string; label: string; kind: Kind; paper: object }[] = [
    ...(st.branding.themes ?? []).map((x) => ({ id: 't' + x.id, label: `${t('theme')}: ${x.name}`, kind: 'theme' as Kind, paper: { ...x, id: undefined, blocks: x.blocks.filter((b) => !b.image).map((b) => ({ ...b, link: '' })) } })),
    ...(look && Object.keys(look).length ? [{ id: 'l', label: t('the_look_of_the_live_video'), kind: 'layout' as Kind, paper: { layouts: look } }] : []),
    ...(auto.data ?? []).map((x) => ({
      id: 'a' + x.id,
      label: `${t('automation')}: ${x.name}`,
      kind: 'automation' as Kind,
      paper: { name: x.name, when: x.when, listeners: x.listeners, clock: x.clock, days: x.days, pause: x.pause, then: x.then.map((y) => ({ ...y, id: 0 })) },
    })),
  ]
  const [pick, setPick] = useState('')
  const one = things.find((x) => x.id === pick) ?? things[0]
  const guide = `https://github.com/BranchScope/openregia/blob/main/docs/${locale.startsWith('it') ? 'it/' : ''}shop.md`
  if (!one)
    return (
      <Dialog open size="sm" title={t('share_something_of_yours')} onClose={onClose}>
        <p className="text-sm">{t('make_a_theme_a_look_of')}</p>
      </Dialog>
    )
  return (
    <FormDialog
      open
      title={t('share_something_of_yours')}
      action={t('download_the_file')}
      onClose={onClose}
      onSubmit={async () => {
        const a = document.createElement('a')
        a.href = URL.createObjectURL(new Blob([JSON.stringify(one.paper, null, 2) + '\n'], { type: 'application/json' }))
        a.download = one.kind + '.json'
        a.click()
        setTimeout(() => URL.revokeObjectURL(a.href), 1000)
        onClose()
      }}
    >
      <Field label={t('what_to_share')}>
        <Select value={one.id} onChange={(e) => setPick(e.target.value)}>
          {things.map((x) => (
            <option key={x.id} value={x.id}>
              {x.label}
            </option>
          ))}
        </Select>
      </Field>
      <p className="text-sm">{t('the_file_holds_no_pictures_tracks')}</p>
      <p className="text-sm">
        <Link className="font-semibold underline" to={guide} target="_blank" rel="noreferrer">
          {t('how_to_send_it')}
        </Link>
      </p>
    </FormDialog>
  )
}
