import { useQuery, useQueryClient } from '@tanstack/react-query'
import { MoreVertical, Pencil, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { ago } from '@/lib/format'
import { t } from '@/lib/i18n'
import type { MusicSource } from '@/lib/types'
import { Button, Choice, CopyText, Dialog, Empty, ErrorBox, Field, FormDialog, Input, Loading, Menu, Notice, Page, Panel, Switch, Tag, confirm, toast, useAction } from '@/ui'

const kinds = () => [
  { kind: 'youtube' as const, name: 'YouTube Music', text: t('almost_every_song_there_is') },
  { kind: 'jamendo' as const, name: 'Jamendo', text: t('music_its_authors_let_you_download') },
  { kind: 'subsonic' as const, name: t('your_own_music_server'), text: t('navidrome_and_the_like') },
  { kind: 'helping' as const, name: t('help_another_openregia'), text: t('this_computer_takes_the_songs_for_it') },
]

/** Where the stations of this installation look for music they do not have. */
export function SourcesPage() {
  const qc = useQueryClient()
  const q = useQuery({ queryKey: ['sources'], queryFn: () => api.get<MusicSource[]>('/music-sources'), refetchInterval: (x) => (x.state.data?.some((m) => m.away) ? 10_000 : false) })
  const [pick, setPick] = useState(false)
  const [edit, setEdit] = useState<Partial<MusicSource> | null>(null)
  const { run, busy } = useAction()
  const again = () => qc.invalidateQueries({ queryKey: ['sources'] })
  const list = q.data
  return (
    <Page
      title={t('sources_of_music')}
      intro={t('where_the_stations_find_new_songs')}
      actions={
        <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setPick(true)}>
          {t('add_a_source')}
        </Button>
      }
    >
      {q.error && <ErrorBox error={q.error} />}
      <Panel flush>
        {!list ? (
          <Loading rows={3} />
        ) : !list.length ? (
          <Empty title={t('no_source_is_on_yet')}>{t('until_you_add_one_nothing_leaves')}</Empty>
        ) : (
          <ul className="divide-y divide-line/60">
            {list.map((m) => (
              <li key={m.id} className="flex flex-wrap items-center gap-3 px-4 py-3 sm:px-5">
                <div className="min-w-0 flex-1 basis-48">
                  <p className="truncate text-sm font-semibold">{m.name}</p>
                  <p className="truncate text-note text-muted">{m.kind === 'helping' ? t('this_computer_takes_the_songs_for_it') : m.away ? (m.seen ? t('a_computer_helps_seen', { when: ago(m.seen) }) : t('waiting_for_the_other_computer')) : m.address || kinds().find((k) => k.kind === m.kind)?.text}</p>
                </div>
                {!m.is_enabled && <Tag>{t('off')}</Tag>}
                <Button small busy={busy === 'try' + m.id} onClick={() => void run('try' + m.id, () => api.post(`/music-sources/${m.id}/try`), t('it_answers'))}>
                  {t('try_it')}
                </Button>
                <Menu
                  label={t('actions_for_name', { name: m.name })}
                  icon={<MoreVertical className="size-4" />}
                  items={[
                    { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(m) },
                    {
                      label: t('delete'),
                      icon: <Trash2 />,
                      danger: true,
                      onClick: async () => {
                        if (await confirm({ title: t('delete_name_question', { name: m.name }), body: t('the_songs_already_taken_stay'), action: t('delete'), danger: true })) await run('del', () => api.del(`/music-sources/${m.id}`).then(again))
                      },
                    },
                  ]}
                />
              </li>
            ))}
          </ul>
        )}
      </Panel>
      <p className="max-w-[70ch] text-note text-muted">{t('take_only_music_you_may_use')}</p>
      <Dialog open={pick} onClose={() => setPick(false)} title={t('add_a_source')}>
        <ul className="grid gap-2">
          {kinds()
            .filter((k) => k.kind === 'subsonic' || !list?.some((m) => m.kind === k.kind))
            .map((k) => (
              <li key={k.kind}>
                <button
                  className="grid w-full gap-0.5 rounded-ctl border border-line p-3 text-left transition hover:border-brand hover:bg-brand-soft/50"
                  onClick={() => {
                    setPick(false)
                    setEdit({ kind: k.kind, name: k.kind === 'youtube' || k.kind === 'jamendo' ? k.name : '', is_enabled: true })
                  }}
                >
                  <span className="text-sm font-semibold">{k.name}</span>
                  <span className="text-note text-muted">{k.text}</span>
                </button>
              </li>
            ))}
        </ul>
      </Dialog>
      {edit && <SourceForm m={edit} onClose={() => setEdit(null)} again={again} />}
    </Page>
  )
}

function SourceForm({ m, onClose, again }: { m: Partial<MusicSource>; onClose: () => void; again: () => unknown }) {
  const [f, setF] = useState({ name: m.name ?? '', address: m.address ?? '', user: m.user ?? '', password: '', is_enabled: m.is_enabled ?? true, away: m.away ?? false })
  const [code, setCode] = useState(m.away ? (m.password ?? '') : '')
  const put = (v: Partial<typeof f>) => setF({ ...f, ...v })
  const kind = kinds().find((k) => k.kind === m.kind)!
  return (
    <FormDialog
      open
      title={kind.name}
      action={m.id ? undefined : t('add')}
      onClose={onClose}
      onSubmit={async () => {
        const r = m.id ? await api.put<MusicSource>(`/music-sources/${m.id}`, f) : await api.post<MusicSource>('/music-sources', { ...f, kind: m.kind })
        await again()
        if (r.away && !code) {
          m.id = r.id
          setCode(r.password)
          return
        }
        toast(t('saved'))
        onClose()
      }}
    >
      {m.kind === 'youtube' && (
        <>
          <Notice>{t('youtube_music_what_to_know')}</Notice>
          <Choice
            name="who"
            value={f.away ? 'away' : 'here'}
            onChange={(v) => put({ away: v === 'away' })}
            options={[
              { value: 'here', label: t('this_server_takes_the_songs'), help: t('it_works_from_the_connection_of_a_home') },
              { value: 'away', label: t('a_computer_at_home_takes_them'), help: t('youtube_often_refuses_rented_servers') },
            ]}
          />
          {f.away && code && (
            <div className="grid gap-3 rounded-ctl border border-line p-3">
              <p className="text-sm">{t('on_the_computer_at_home')}</p>
              <CopyText text={location.origin} label={t('address')} />
              <CopyText text={code} label={t('code')} />
            </div>
          )}
        </>
      )}
      {m.kind === 'jamendo' && (
        <Field label={t('key')} help={t('the_client_id_is_free')}>
          <Input required={!m.id} autoComplete="off" value={f.password} placeholder={m.id ? t('leave_it_empty_to_keep_it') : ''} onChange={(e) => put({ password: e.target.value })} />
        </Field>
      )}
      {(m.kind === 'subsonic' || m.kind === 'helping') && (
        <>
          <Field label={t('address')}>
            <Input required type="url" autoComplete="off" placeholder="https://" value={f.address} onChange={(e) => put({ address: e.target.value })} />
          </Field>
          {m.kind === 'subsonic' && (
            <Field label={t('username')}>
              <Input required autoComplete="off" value={f.user} onChange={(e) => put({ user: e.target.value })} />
            </Field>
          )}
          <Field label={m.kind === 'subsonic' ? t('password') : t('code')} help={m.kind === 'helping' ? t('the_other_openregia_shows_it') : undefined}>
            <Input required={!m.id} type="password" autoComplete="off" value={f.password} placeholder={m.id ? t('leave_it_empty_to_keep_it') : ''} onChange={(e) => put({ password: e.target.value })} />
          </Field>
          {m.kind === 'subsonic' && (
            <Field label={t('name')}>
              <Input value={f.name} onChange={(e) => put({ name: e.target.value })} />
            </Field>
          )}
        </>
      )}
      {!!m.id && <Switch label={t('on')} checked={f.is_enabled} onChange={(is_enabled) => put({ is_enabled })} />}
    </FormDialog>
  )
}
