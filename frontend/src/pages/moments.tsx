import { useEffect, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { History } from 'lucide-react'
import { api, qs } from '@/lib/api'
import { ago, dateTime } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import type { StorageLocation } from '@/lib/types'
import { Button, Checkbox, Dialog, Field, FormDialog, Input, Loading, Meter, Notice, NumberInput, Section, Select, Switch, confirm, toast, type useForm } from '@/ui'
import type { Settings } from './system'

interface Doing {
  state: { sent: string | null; waiting: number; error: string } | null
  work: { step: 'reading' | 'writing' | 'done' | 'failed'; done: number; total: number; got: string | null; file: string; error: string; wrong: boolean } | null
}
interface Timeline {
  server: string
  mine: boolean
  encrypted: boolean
  spans: { from: string; to: string }[]
}
const useDoing = (every: number) => useQuery({ queryKey: ['continuous'], queryFn: () => api.get<Doing>('/backups/continuous'), refetchInterval: every, retry: false })

/** Every change leaves for the storage as it happens. */
export function Continuous({ f, stores }: { f: ReturnType<typeof useForm<Settings>>; stores: StorageLocation[] }) {
  const q = useDoing(10_000)
  const s = q.data?.state
  const places = stores.filter((x) => x.type === 'backup')
  return (
    <Section title={t('continuous_backup')} intro={t('continuous_backup_intro')}>
      <Switch {...f.flag('backup_continuous')} label={t('send_every_change_right_away')} help={t('music_is_not_in_the_continuous_backup')} />
      {f.v.backup_continuous && (
        <div className="grid gap-4 sm:grid-cols-2">
          {places.length > 0 && (
            <Field label={t('where')} help={t('better_far_from_here')}>
              <Select value={f.v.backup_continuous_storage} onChange={(e) => f.set('backup_continuous_storage', Number(e.target.value))}>
                <option value={0}>{t('default_storage')}</option>
                {places.map((x) => (
                  <option key={x.id} value={x.id}>
                    {x.name}
                  </option>
                ))}
              </Select>
            </Field>
          )}
          <Field label={t('how_many_days_back')} help={t('how_many_days_back_help')}>
            <NumberInput {...f.num('backup_continuous_days')} min={1} max={90} />
          </Field>
        </div>
      )}
      {s && (
        <div className="grid gap-2 text-sm" aria-live="polite">
          {s.error ? <Notice tone="lamp">{t('the_continuous_backup_is_waiting_error', { error: s.error })}</Notice> : <p>{s.sent ? t('everything_until_when_is_safe', { when: ago(s.sent) }) : t('the_first_copy_is_leaving')}</p>}
          {s.waiting > 0 && s.sent && <p className="text-muted">{plural(s.waiting, 'n_changes_are_waiting')}</p>}
        </div>
      )}
    </Section>
  )
}

const local = (s: string) => {
  const d = new Date(s)
  return new Date(+d - d.getTimezoneOffset() * 60_000).toISOString().slice(0, 16)
}

/** Everything as it was at a moment. Administrators only. */
export function GoBack({ stores }: { stores: StorageLocation[] }) {
  const [open, setOpen] = useState(false)
  const [going, setGoing] = useState(false)
  return (
    <Section title={t('go_back_to_a_moment')} intro={t('go_back_to_a_moment_intro')}>
      <Button icon={<History className="size-4" />} onClick={() => setOpen(true)}>
        {t('choose_the_moment')}
      </Button>
      {open && <Choose stores={stores.filter((x) => x.type === 'backup')} onClose={() => setOpen(false)} begun={() => (setOpen(false), setGoing(true))} />}
      {going && <Going onClose={() => setGoing(false)} />}
    </Section>
  )
}

function Choose({ stores, onClose, begun }: { stores: StorageLocation[]; onClose: () => void; begun: () => void }) {
  const [storage, setStorage] = useState(0)
  const [who, setWho] = useState('')
  const [at, setAt] = useState('')
  const [code, setCode] = useState('')
  const [file, setFile] = useState(false)
  const place = storage || stores[0]?.id || 0
  // The one in use now is the first to look at.
  const settings = useQuery({ queryKey: ['settings'], queryFn: () => api.get<Settings>('/settings') })
  useEffect(() => {
    const s = settings.data?.backup_continuous_storage
    if (s && stores.some((x) => x.id === s)) setStorage((v) => v || s)
  }, [settings.data]) // eslint-disable-line
  const q = useQuery({ queryKey: ['moments', place], enabled: !!place, queryFn: () => api.get<Timeline[]>(`/backups/moments${qs({ storage: place })}`), retry: false, staleTime: 0 })
  const line = q.data?.find((x) => x.server === who) ?? q.data?.[0]
  const last = line?.spans.at(-1)
  const when = at || (last ? local(last.to) : '')
  const moment = when ? new Date(when) : null
  const held = line && moment ? line.spans.filter((s) => +new Date(s.from) <= +moment + 59_999).at(-1) : undefined
  const early = !!line && !!moment && !held
  const off = held && moment && +new Date(held.to) + 60_000 < +moment && held !== last ? held.to : ''
  const go = async () => {
    if (!line || !moment) return
    // The whole minute counts: whoever says 9:42 has seen it on a clock.
    const instant = new Date(Math.min(+moment + 59_000, Math.max(+moment, +new Date(last!.to) + 1000)))
    if (!file && !(await confirm({ title: t('go_back'), body: t('going_back_replaces_everything', { when: dateTime(moment) }), action: t('go_back'), danger: true }))) return
    await api.post('/backups/moments', { storage: place, server: line.server, at: instant.toISOString(), code: code.trim(), file })
    begun()
  }
  return (
    <FormDialog open title={t('go_back_to_a_moment')} action={file ? t('create_the_backup') : t('go_back')} danger={!file} onClose={onClose} onSubmit={go}>
      {stores.length > 1 && (
        <Field label={t('where')}>
          <Select value={place} onChange={(e) => (setStorage(Number(e.target.value)), setWho(''), setAt(''))}>
            {stores.map((x) => (
              <option key={x.id} value={x.id}>
                {x.name}
              </option>
            ))}
          </Select>
        </Field>
      )}
      {q.isLoading ? (
        <Loading rows={2} />
      ) : q.error && !q.data ? (
        <Notice tone="lamp">{(q.error as Error).message}</Notice>
      ) : !line || !last ? (
        <Notice>{t('no_moments_here_yet')}</Notice>
      ) : (
        <>
          {(q.data!.length > 1 || !line.mine) && (
            <Field label={t('moments_of')}>
              <Select value={line.server} onChange={(e) => (setWho(e.target.value), setAt(''))}>
                {q.data!.map((x) => (
                  <option key={x.server} value={x.server}>
                    {x.mine ? t('this_server') : t('another_server_until', { when: dateTime(x.spans.at(-1)!.to) })}
                  </option>
                ))}
              </Select>
            </Field>
          )}
          <Field label={t('the_moment')} help={t('you_can_go_back', { when: line.spans.map((s) => t('from_to_when', { from: dateTime(s.from), to: dateTime(s.to) })).join('; ') })} error={early ? t('there_is_nothing_that_old') : undefined}>
            <Input type="datetime-local" required value={when} min={local(line.spans[0].from)} max={local(new Date().toISOString())} onChange={(e) => setAt(e.target.value)} />
          </Field>
          {off && <Notice>{t('you_get_what_was_there_at', { when: dateTime(off) })}</Notice>}
          {line.encrypted && !line.mine && (
            <Field label={t('recovery_code')} help={t('it_opens_with_the_code_of_that_server')}>
              <Input value={code} autoComplete="off" onChange={(e) => setCode(e.target.value)} />
            </Field>
          )}
          <Checkbox checked={file} onChange={setFile} label={t('only_make_a_backup_file')} />
        </>
      )}
    </FormDialog>
  )
}

function Going({ onClose }: { onClose: () => void }) {
  const qc = useQueryClient()
  const q = useDoing(700)
  const [seen, setSeen] = useState(false) // before this, what is there is about the time before
  const [gone, setGone] = useState(false)
  const w = q.data?.work
  const busy = w?.step === 'reading' || w?.step === 'writing'
  useEffect(() => {
    if (busy) setSeen(true)
    if (seen && q.error && !gone) setGone(true)
  }, [busy, q.error]) // eslint-disable-line
  useEffect(() => {
    if (w?.step !== 'done') return
    if (w.file) {
      toast(t('the_backup_file_is_ready', { file: w.file }))
      void qc.invalidateQueries({ queryKey: ['backups'] })
      return onClose()
    }
    setGone(true)
  }, [w?.step]) // eslint-disable-line
  useEffect(() => {
    if (!gone) return
    let ready = 0
    const id = setInterval(async () => {
      const ok = await fetch('/healthz', { cache: 'no-store' }).then((r) => r.ok, () => false)
      if (ok ? ++ready > 4 : (ready = 0)) location.reload() // it answers until it stops: a few in a row
    }, 1500)
    return () => clearInterval(id)
  }, [gone])
  const failed = w?.step === 'failed'
  return (
    <Dialog open size="sm" title={t('go_back_to_a_moment')} onClose={failed ? onClose : () => {}} footer={failed && <Button onClick={onClose}>{t('close')}</Button>}>
      {failed ? (
        <Notice tone="lamp">{w.error}</Notice>
      ) : gone ? (
        <p>{t('the_server_is_starting_again')}</p>
      ) : (
        <div className="grid gap-3" aria-live="polite">
          <p>{w?.step === 'writing' ? t('putting_everything_back') : t('gathering_the_changes')}</p>
          {w?.step !== 'writing' && <Meter progress value={w?.done ?? 0} max={w?.total || 1} label={t('gathering_the_changes')} />}
        </div>
      )}
    </Dialog>
  )
}
