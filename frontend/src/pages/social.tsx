import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ImageIcon, MoreVertical, Pencil, Trash2, UserPlus } from 'lucide-react'
import { useState } from 'react'
import { useParams } from 'react-router'
import { api } from '@/lib/api'
import { t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { Placard, PosterStyle, ShowPage } from '@/lib/types'
import { Button, Empty, ErrorBox, Field, FormDialog, Input, Loading, Menu, Page, Panel, Segmented, Select, Switch, Tabs, Tag, confirm, useAction, useForm } from '@/ui'
import { PosterDialog, posterURL, styles } from '@/ui/poster'
import { Accounts } from './accounts'
import { PostList } from './posts'

interface All {
  posters: Placard[]
  style: PosterStyle
  logo: boolean | null
  has_logo: boolean
}

export function SocialPage() {
  const s = useStation()
  const view = useParams().view ?? 'posters'
  const [guest, setGuest] = useState(false)
  const [open, setOpen] = useState('')
  const can = s.can('podcasts')
  return (
    <Page
      title={t('posters_and_posts')}
      intro={view === 'posts' ? t('posts_intro') : view === 'accounts' ? t('accounts_intro') : t('posters_intro')}
      actions={
        can && view === 'posters' && (
          <Button icon={<UserPlus className="size-4" />} onClick={() => setGuest(true)}>
            {t('poster_for_a_guest')}
          </Button>
        )
      }
    >
      {can && (
        <Tabs
          items={[
            { to: s.link('social'), label: t('the_posters_tab'), end: true },
            { to: s.link('social/posts'), label: t('posts') },
            { to: s.link('social/accounts'), label: t('social_accounts') },
          ]}
        />
      )}
      {view === 'posts' && can ? <PostList /> : view === 'accounts' && can ? <Accounts /> : <Posters onOpen={setOpen} />}
      {guest && <GuestForm onClose={() => setGuest(false)} onMade={(x) => setOpen(x.key)} />}
      {open && <PosterDialog k={open} onClose={() => setOpen('')} />}
    </Page>
  )
}

const groups = (): { kind: Placard['kind']; title: string }[] => [
  { kind: 'guest', title: t('guests_in_the_studio') },
  { kind: 'event', title: t('coming_events') },
  { kind: 'episode', title: t('last_episodes') },
  { kind: 'show', title: t('shows') },
]

function Posters({ onOpen }: { onOpen: (key: string) => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const q = useQuery({ queryKey: [s.id, 'posters', ''], queryFn: () => api.get<All>(s.base + '/posters') })
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'posters'] })
  const can = s.can('podcasts')
  if (!q.data) return q.error ? <ErrorBox error={q.error} retry={q.refetch} /> : <Loading />
  const { posters, style, logo, has_logo } = q.data
  if (!posters.length)
    return (
      <Panel>
        <Empty title={t('no_posters_yet')} icon={<ImageIcon />}>
          {t('posters_come_from_shows_events_and_episodes')}
        </Empty>
      </Panel>
    )
  const look = (v: { style: PosterStyle; logo: boolean | null }) => void run('look', () => api.put(s.base + '/posters', v).then(again))
  return (
    <>
      {can && (
        <div className="flex flex-wrap items-center gap-x-6 gap-y-3">
          <Segmented label={t('the_look_of_all_of_them')} value={style} onChange={(v) => look({ style: v, logo })} options={styles()} />
          {has_logo && <Switch checked={logo ?? true} onChange={(v) => look({ style, logo: v })} label={t('with_the_logo')} />}
        </div>
      )}
      {groups().map(({ kind, title }) => {
        const list = posters.filter((x) => x.kind === kind)
        return (
          !!list.length && (
            <section key={kind} className="grid gap-3">
              <h2 className="text-lg font-bold">{title}</h2>
              <ul className="grid grid-cols-2 gap-x-4 gap-y-6 sm:grid-cols-[repeat(auto-fill,minmax(11.5rem,1fr))]">
                {list.map((x) => (
                  <li key={x.key} className="relative grid content-start gap-2">
                    <button type="button" onClick={() => onOpen(x.key)} className="group grid gap-2 rounded-ctl text-left">
                      <img src={posterURL(s.base, x, 'square', { small: true })} alt="" loading="lazy" width={540} height={540} className="aspect-square w-full rounded-ctl bg-sunken transition group-hover:opacity-90" />
                      <span className="grid pr-8">
                        <span className="truncate text-sm font-semibold">{x.title}</span>
                        <span className="truncate text-note text-muted">{x.when}</span>
                      </span>
                    </button>
                    {x.canceled && (
                      <span className="justify-self-start">
                        <Tag tone="amber">{t('event_canceled')}</Tag>
                      </span>
                    )}
                    {kind === 'guest' && can && (
                      <div className="absolute right-0 bottom-0">
                        <Menu
                          label={t('actions_for_name', { name: x.title })}
                          icon={<MoreVertical className="size-4" />}
                          items={[
                            { label: t('edit'), icon: <Pencil />, onClick: () => onOpen(x.key) },
                            {
                              label: t('delete'),
                              icon: <Trash2 />,
                              danger: true,
                              onClick: async () => {
                                if (await confirm({ title: t('delete_name_question', { name: x.title }), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/posters/${x.key}`).then(again), t('deleted'))
                              },
                            },
                          ]}
                        />
                      </div>
                    )}
                  </li>
                ))}
              </ul>
            </section>
          )
        )
      })}
    </>
  )
}

/** A guest is nowhere else: they get a name, and the day comes from the show. */
function GuestForm({ onClose, onMade }: { onClose: () => void; onMade: (x: Placard) => void }) {
  const s = useStation()
  const qc = useQueryClient()
  const shows = useQuery({ queryKey: [s.id, 'shows'], queryFn: () => api.get<ShowPage[]>(s.base + '/shows') }).data ?? []
  const f = useForm({ title: '', show_id: 0, line: '', when: '' })
  return (
    <FormDialog
      open
      title={t('poster_for_a_guest')}
      action={t('create')}
      onClose={onClose}
      onSubmit={async () => {
        const x = await api.post<Placard>(s.base + '/posters', { ...f.v, show_id: f.v.show_id || null })
        void qc.invalidateQueries({ queryKey: [s.id, 'posters'] })
        onClose()
        onMade(x)
      }}
    >
      <Field label={t('name_of_the_guest')}>
        <Input {...f.text('title')} required autoFocus maxLength={200} />
      </Field>
      <Field label={t('which_show')} help={t('the_day_comes_from_the_show')}>
        <Select value={f.v.show_id} onChange={(e) => f.set('show_id', Number(e.target.value))}>
          <option value={0}>{t('no_show')}</option>
          {shows.map((x) => (
            <option key={x.id} value={x.id}>
              {x.name}
            </option>
          ))}
        </Select>
      </Field>
      {!f.v.show_id && (
        <>
          <Field label={t('line_below')} help={t('who_they_are_or_what_they_bring')}>
            <Input {...f.text('line')} maxLength={200} />
          </Field>
          <Field label={t('when_line')}>
            <Input {...f.text('when')} maxLength={80} placeholder={t('for_example_friday_at_9')} />
          </Field>
        </>
      )}
      <p className="text-note text-muted">{t('the_photo_comes_next')}</p>
    </FormDialog>
  )
}
