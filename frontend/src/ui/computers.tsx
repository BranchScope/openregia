import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, KeyRound, MoreVertical, MonitorUp, Pencil, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { plural, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { ago, dec, listed } from '@/lib/format'
import { useStation } from '@/lib/station'
import type { Computer, NewerCodec } from '@/lib/types'
import { Button, CopyText, Dialog, Field, FormDialog, Input, Menu, Panel, Segmented, Switch, Table, Tag, btn, confirm, useAction } from '@/ui'

export const codecs: Record<NewerCodec, string> = { hevc: 'HEVC', av1: 'AV1' }

export const useComputers = () => {
  const s = useStation()
  return useQuery({ queryKey: [s.id, 'computers'], queryFn: () => api.get<Computer[]>(s.base + '/computers'), refetchInterval: 3000 }).data
}

/** The computers that draw and encode the live videos in place of the server. */
export function Computers({ needs }: { needs: number }) {
  const s = useStation()
  const qc = useQueryClient()
  const { run } = useAction()
  const can = s.can('webhooks')
  const list = useComputers()
  const again = () => qc.invalidateQueries({ queryKey: [s.id, 'computers'] })
  const [edit, setEdit] = useState<Partial<Computer> | null>(null)
  const [get, setGet] = useState<number | null>(null)
  if (!list || (!list.length && !can)) return null
  const getting = list.find((c) => c.id === get)
  return (
    <Panel
      flush={list.length > 0}
      title={t('make_the_videos_on_your_computer')}
      actions={
        can && (
          <Button icon={<Plus className="size-4" />} onClick={() => setEdit({ name: list.length ? '' : t('my_computer') })}>
            {t('add_a_computer')}
          </Button>
        )
      }
    >
      {!list.length ? (
        <p className="max-w-[80ch] text-sm text-muted">{t('the_live_video_is_the_heaviest_work')}</p>
      ) : (
        <Table head={[t('name'), t('status'), t('on'), '']}>
          {list.map((c) => (
            <tr key={c.id} className="row-hover">
              <td>
                <p className="font-semibold">{c.name}</p>
                <p className="text-note text-muted">{listed([c.card, c.system].filter(Boolean)) || t('never_seen_yet')}</p>
                {!!c.newer?.length && <p className="text-note text-muted">{t('it_can_also_make_codecs', { list: listed(c.newer.map((x) => codecs[x])) })}</p>}
              </td>
              <td>
                {c.online ? <Tag tone={c.works ? 'ok' : undefined}>{c.works ? plural(c.works, 'computer_makes_n_videos', { list: listed(c.makes) }) : t('connected_nothing_to_do')}</Tag> : <span className="text-muted">{t('not_connected')}</span>}
                <p className="mt-0.5 text-note text-muted">{c.online ? c.works > 0 && t('it_sends_n_mbit', { n: dec(c.up / 1000) }) : c.seen_at && t('last_seen_ago', { when: ago(c.seen_at) })}</p>
              </td>
              <td>
                <Switch label={<span className="sr-only">{t('name_active', { name: c.name })}</span>} checked={c.is_enabled} disabled={!can} onChange={(v) => void run('t', () => api.put(`${s.base}/computers/${c.id}`, { is_enabled: v }).then(again))} />
              </td>
              <td className="text-right">
                {can && (
                  <Menu
                    label={t('actions_for_name', { name: c.name })}
                    icon={<MoreVertical className="size-4" />}
                    items={[
                      { label: t('get_the_program'), icon: <Download />, onClick: () => setGet(c.id) },
                      { label: t('edit'), icon: <Pencil />, onClick: () => setEdit(c) },
                      {
                        label: t('give_a_new_key'),
                        icon: <KeyRound />,
                        onClick: async () => {
                          if (!(await confirm({ title: t('give_a_new_key'), body: t('the_old_program_stops_working'), action: t('go_on') }))) return
                          if (await run('k', () => api.post(`${s.base}/computers/${c.id}/key`, {}).then(again))) setGet(c.id)
                        },
                      },
                      {
                        label: t('delete'),
                        icon: <Trash2 />,
                        danger: true,
                        onClick: async () => {
                          if (await confirm({ title: t('delete_computer_question', { name: c.name }), action: t('delete'), danger: true })) await run('d', () => api.del(`${s.base}/computers/${c.id}`).then(again), t('deleted'))
                        },
                      },
                    ]}
                  />
                )}
              </td>
            </tr>
          ))}
        </Table>
      )}
      {edit && (
        <Form
          c={edit}
          needs={needs}
          onClose={(id) => {
            setEdit(null)
            void again()
            if (id) setGet(id)
          }}
        />
      )}
      {getting && <Program c={getting} onClose={() => setGet(null)} />}
    </Panel>
  )
}

function Form({ c, needs, onClose }: { c: Partial<Computer>; needs: number; onClose: (created?: number) => void }) {
  const s = useStation()
  const [name, setName] = useState(c.name ?? '')
  const [upload, setUpload] = useState(c.upload ? String(c.upload) : '')
  return (
    <FormDialog
      open
      title={c.id ? t('edit_the_computer') : t('add_a_computer')}
      onClose={() => onClose()}
      onSubmit={async () => {
        const b = { name, upload: Number(upload) || 0 }
        if (c.id) await api.put(`${s.base}/computers/${c.id}`, b)
        const made = c.id ? undefined : await api.post<Computer>(s.base + '/computers', b)
        onClose(made?.id)
      }}
    >
      <Field label={t('name')} help={t('only_you_see_it')}>
        <Input required maxLength={40} value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field label={t('how_much_its_line_can_send')} help={t('the_computer_sends_each_video') + (needs ? ' ' + t('what_is_on_now_needs_mbit', { n: dec(needs / 1000) }) : '')}>
        <Input type="number" min={1} max={10000} placeholder={t('no_limit')} value={upload} onChange={(e) => setUpload(e.target.value)} />
      </Field>
    </FormDialog>
  )
}

type System = 'windows' | 'darwin' | 'linux'

function Program({ c, onClose }: { c: Computer; onClose: () => void }) {
  const s = useStation()
  const [system, setSystem] = useState<System>(/Mac/.test(navigator.userAgent) ? 'darwin' : /Linux|X11/.test(navigator.userAgent) && !/Android/.test(navigator.userAgent) ? 'linux' : 'windows')
  const key = useQuery({ queryKey: [s.id, 'computer-key', c.id, c.seen_at], queryFn: () => api.get<{ key: string }>(`${s.base}/computers/${c.id}/key`), enabled: system !== 'windows', staleTime: 0 }).data?.key
  const here = window.location.origin
  const line = `curl -fL ${here}/api/computer/program/${system}-$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/') -o openregia-video && chmod +x openregia-video && ./openregia-video ${here} ${key ?? '…'}`
  return (
    <Dialog open onClose={onClose} title={t('the_program_for_name', { name: c.name })} size="lg">
      <div className="grid gap-4">
        <div className="grid justify-items-start gap-1.5">
          <p className="text-sm font-semibold">{t('which_computer_is_it')}</p>
          <Segmented
            label={t('which_computer_is_it')}
            value={system}
            onChange={setSystem}
            options={[
              { value: 'windows', label: 'Windows' },
              { value: 'darwin', label: 'Mac' },
              { value: 'linux', label: 'Linux' },
            ]}
          />
        </div>
        {system === 'windows' ? (
          <>
            <ol className="grid list-decimal gap-2 pl-5 text-sm">
              <li>{t('download_and_open_the_program')}</li>
              <li>{t('windows_does_not_know_it')}</li>
              <li>{t('the_first_time_it_gets_ffmpeg')}</li>
              <li>{t('leave_its_window_open')}</li>
            </ol>
            <a className={btn('primary') + ' justify-self-start'} href={`/api${s.base}/computers/${c.id}/program?system=windows-amd64&at=${encodeURIComponent(here)}`} download>
              <Download className="size-4" />
              {t('get_the_program')}
            </a>
            <p className="text-note text-muted">{t('the_program_has_a_key')}</p>
          </>
        ) : (
          <>
            <ol className="grid min-w-0 list-decimal gap-2 pl-5 text-sm">
              <li className="min-w-0">
                {t('install_ffmpeg_with')}
                <div className="mt-1">
                  <CopyText text={system === 'darwin' ? 'brew install ffmpeg' : 'sudo apt install ffmpeg'} />
                </div>
              </li>
              <li className="min-w-0">
                {t('paste_this_in_the_terminal')}
                <div className="mt-1 max-w-full">
                  <CopyText text={line} />
                </div>
              </li>
              <li>{t('leave_its_window_open')}</li>
            </ol>
            <p className="text-note text-muted">{t('the_line_has_a_key')}</p>
          </>
        )}
        <p className="flex items-center gap-2 rounded-ctl bg-sunken p-3 text-sm" role="status">
          <MonitorUp className="size-4 shrink-0" />
          {c.online ? t('connected_with_card', { card: c.card }) : t('i_wait_for_the_computer')}
        </p>
      </div>
    </Dialog>
  )
}
