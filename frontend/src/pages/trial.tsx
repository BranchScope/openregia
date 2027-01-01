import { useQuery, useQueryClient } from '@tanstack/react-query'
import { DatabaseBackup, Square } from 'lucide-react'
import { api } from '@/lib/api'
import { ago, dateTime, listed, span } from '@/lib/format'
import { plural, t } from '@/lib/i18n'
import { Button, Meter, Notice, Section, Switch, Table, Tag, useAction } from '@/ui'

interface Part {
  kind: 'backup' | 'continuous'
  storage: string
  file: string
  made: string
  rows: number
  changes: number
  secrets: number
  pictures: number
  tracks: number
  partial: boolean
  error: string
  untried: boolean
}
interface Tests {
  work: { kind: Part['kind']; step: 'reading' | 'checking' | 'stopped'; done: number; total: number; error: string } | null
  tests: { at: string; seconds: number; parts: Part[] }[]
}

const found = (p: Part) =>
  listed([
    plural(p.rows, 'n_rows_of_data'),
    ...(p.changes ? [plural(p.changes, 'n_changes_after_the_daily_copy')] : []),
    ...(p.secrets ? [plural(p.secrets, 'n_keys_and_passwords')] : []),
    ...(p.pictures ? [plural(p.pictures, 'n_pictures')] : []),
    ...(p.tracks ? [plural(p.tracks, 'n_tracks')] : []),
  ])
const which = (p: Part) => t(p.kind === 'backup' ? 'backup_of_when_in_storage' : 'continuous_backup_up_to_when_in_storage', { when: dateTime(p.made), storage: p.storage })

/** The last backup is opened for real, once a week or on request. */
export function BackupTest({ weekly }: { weekly?: { checked: boolean; onChange: (x: boolean) => void } }) {
  const qc = useQueryClient()
  const { run, busy } = useAction()
  const q = useQuery({
    queryKey: ['backup-test'],
    queryFn: () => api.get<Tests>('/backups/test'),
    refetchInterval: (x) => (x.state.data?.work && x.state.data.work.step !== 'stopped' ? 1500 : 30_000),
  })
  const again = () => qc.invalidateQueries({ queryKey: ['backup-test'] })
  const work = q.data?.work
  const going = !!work && work.step !== 'stopped'
  const tests = q.data?.tests ?? []
  const last = tests[0]
  const bad = last?.parts.some((p) => p.error && !p.untried)
  const untried = last?.parts.some((p) => p.untried)
  return (
    <Section title={t('test_of_the_backups')} intro={t('test_of_the_backups_intro')}>
      {weekly && <Switch {...weekly} label={t('test_the_last_one_every_week')} help={t('test_every_week_help')} />}
      <div className="grid gap-3 text-sm" aria-live="polite">
        {going ? (
          <>
            <p>{t(work.step === 'reading' ? 'reading_the_backup' : 'checking_what_is_inside')}…</p>
            <Meter value={work.step === 'reading' ? work.done : 1} max={work.step === 'reading' ? work.total : 1} label={t('test_of_the_backups')} progress />
          </>
        ) : (
          <>
            {work && <Notice tone="amber">{t('the_test_did_not_end', { error: work.error })}</Notice>}
            {last ? (
              <Notice tone={bad ? 'lamp' : untried ? 'amber' : 'ok'}>
                <p className="font-semibold">{bad ? t('the_last_test_failed_when', { when: ago(last.at) }) : untried ? t('the_test_could_not_be_done_when', { when: ago(last.at) }) : t('the_last_backup_opens_when', { when: ago(last.at), time: span(last.seconds) })}</p>
                {last.parts.map((p) => (
                  <p key={p.kind}>
                    {(p.file || p.kind === 'continuous') && `${which(p)}: `}
                    {p.error || found(p)}. {p.partial && !p.error && t('the_music_in_it_was_not_read')}
                  </p>
                ))}
              </Notice>
            ) : (
              q.data && <p className="text-muted">{t('no_backup_was_tested_yet')}</p>
            )}
          </>
        )}
      </div>
      {going ? (
        <Button className="justify-self-start" busy={busy === 'stop'} icon={<Square className="size-4" />} onClick={() => run('stop', () => api.del('/backups/test').then(again))}>
          {t('stop')}
        </Button>
      ) : (
        <Button className="justify-self-start" busy={busy === 'go'} icon={<DatabaseBackup className="size-4" />} onClick={() => run('go', () => api.post('/backups/test').then(again))}>
          {t('test_it_now')}
        </Button>
      )}
      {tests.length > 1 && (
        <details>
          <summary className="cursor-pointer text-sm font-semibold">{t('tests_done_so_far')}</summary>
          <Table head={[t('when'), t('how_it_went'), { label: t('what_was_found'), className: 'max-md:hidden' }]}>
            {tests.flatMap((x) =>
              x.parts.map((p) => (
                <tr key={x.at + p.kind}>
                  <td className="num">{dateTime(x.at)}</td>
                  <td>
                    <Tag tone={p.untried ? 'amber' : p.error ? 'lamp' : 'ok'}>{t(p.untried ? 'not_tried' : p.error ? 'it_does_not_pass' : 'it_opens')}</Tag>
                  </td>
                  <td className="text-muted max-md:hidden">
                    {(p.file || p.kind === 'continuous') && `${which(p)}: `}
                    {p.error || found(p)}
                  </td>
                </tr>
              )),
            )}
          </Table>
        </details>
      )}
    </Section>
  )
}
