import { useQuery } from '@tanstack/react-query'
import { Copy, Eye, EyeOff, RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { t } from '@/lib/i18n'
import { Button, Dialog, IconButton, Loading, Notice, Segmented, Switch, confirm, copy, toast } from '.'

export interface Feed {
  key: string
  bare: boolean
  port: string
  station: string
}

/** Something to copy that nobody else in the room should read. */
function Secret({ label, before = '', value, after = '' }: { label: string; before?: string; value: string; after?: string }) {
  const [open, setOpen] = useState(false)
  return (
    <div className="grid gap-1">
      <p className="text-sm font-semibold">{label}</p>
      <div className="flex min-w-0 items-center gap-1">
        <code className="min-w-0 flex-1 rounded-[4px] bg-sunken px-2 py-1.5 font-sans text-note font-medium break-all">
          {before}
          {value && (open ? value : '•'.repeat(12))}
          {after}
        </code>
        {value && (
          <IconButton label={open ? t('hide_it') : t('show')} onClick={() => setOpen(!open)}>
            {open ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
          </IconButton>
        )}
        <IconButton label={t('copy_what', { what: label })} onClick={() => void copy(before + value + after).then(() => toast(t('copied')))}>
          <Copy className="size-4" />
        </IconButton>
      </div>
    </div>
  )
}

/** How a video program such as OBS goes live here, with sound and pictures together. */
export function FeedDialog({ id, load, change, onClose }: { id: string; load: () => Promise<Feed>; change: (o: { bare?: boolean; renew?: boolean }) => Promise<Feed>; onClose: () => void }) {
  const [way, setWay] = useState<'rtmp' | 'srt' | 'whip'>('rtmp')
  const [set, setSet] = useState<Feed | null>(null)
  const q = useQuery({ queryKey: ['feed', id], queryFn: load, gcTime: 0, retry: false })
  const f = set ?? q.data
  const send = (o: { bare?: boolean; renew?: boolean }) => change(o).then(setSet, (e) => toast(e.message, 'error'))
  const host = `${location.hostname}:${f?.port}`
  return (
    <Dialog open title={t('come_in_from_obs')} onClose={onClose}>
      {q.error && !f ? (
        <Notice tone="lamp">{q.error.message}</Notice>
      ) : !f ? (
        <Loading />
      ) : (
        <div className="grid gap-5">
          <p className="max-w-[68ch] text-sm text-muted">{t('come_in_from_obs_explained')}</p>
          <Segmented
            label={t('how_it_sends')}
            value={way}
            onChange={(v) => setWay(v as typeof way)}
            options={[
              { value: 'rtmp', label: 'RTMP' },
              { value: 'srt', label: 'SRT' },
              { value: 'whip', label: 'WHIP' },
            ]}
          />
          <p className="text-sm">{way === 'rtmp' ? t('obs_with_rtmp') : way === 'srt' ? t('obs_with_srt') : t('obs_with_whip')}</p>
          {way === 'rtmp' && (
            <>
              <Secret label={t('server')} value="" before={`rtmp://${host}/${f.station}`} />
              <Secret label={t('stream_key')} value={f.key} />
            </>
          )}
          {way === 'srt' && <Secret label={t('server')} before={`srt://${host}?streamid=${f.station}/`} value={f.key} />}
          {way === 'whip' && (
            <>
              <Secret label={t('server')} value="" before={`${location.origin}/api/public/${f.station}/whip`} />
              <Secret label="Bearer token" value={f.key} />
            </>
          )}
          <Switch checked={f.bare} onChange={(bare) => void send({ bare })} label={t('the_picture_as_it_is')} help={t('the_picture_as_it_is_help')} />
          <div className="border-t border-line pt-4">
            <Button
              small
              icon={<RefreshCw className="size-4" />}
              onClick={async () => {
                if (await confirm({ title: t('make_a_new_key'), body: t('the_program_that_has_the_old_key'), action: t('make_a_new_key') })) void send({ renew: true })
              }}
            >
              {t('make_a_new_key')}
            </Button>
          </div>
        </div>
      )}
    </Dialog>
  )
}
