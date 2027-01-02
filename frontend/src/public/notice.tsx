import type { ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { ShieldCheck } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link, useParams } from 'react-router'
import { api } from '@/lib/api'
import { date } from '@/lib/format'
import { t } from '@/lib/i18n'
import type { TextId } from '@/lib/i18n'
import { remember } from '@/lib/radio'
import { Art, Button, CopyText, Empty, ErrorBox, Loading, Overlays, Tag, useAction } from '@/ui'
import { Preferences } from '@/ui/preferences'
import { able, current } from '@/lib/push'
import { ROOM } from './data'

export interface NoticeView {
  lang: string
  title: string
  intro: string
  parts: { id: string; title: string; text: string[]; new: boolean }[]
  missing: string[]
  at: string
}

export const HOLES: Record<string, TextId> = { who: 'privacy_who', email: 'privacy_email', server: 'privacy_server', code: 'privacy_code' }

const filled = (x: string): ReactNode => x.split(/⟦(\w+)⟧/).map((y, i) => (i % 2 ? <mark key={i}>{t('privacy_to_fill', { what: t(HOLES[y]) })}</mark> : y))

/** The words of the notice, in its own language. after: what comes under the part about the rights. */
export const NoticeText = ({ n, after, h: H = 'h2' }: { n: NoticeView; after?: ReactNode; h?: 'h2' | 'h3' }) => (
  <div className="grid gap-7" lang={n.lang}>
    <p className="max-w-[70ch] text-lg leading-relaxed">{n.intro}</p>
    {n.parts.map((p) => (
      <section key={p.id} className="grid max-w-[70ch] gap-2">
        <H className="flex flex-wrap items-center gap-2 text-lg leading-tight font-bold">
          {p.title} {p.new && <Tag tone="brand">{t('privacy_new')}</Tag>}
        </H>
        {p.text.map((x, i) => (
          <p key={i} className="leading-relaxed break-words">
            {filled(x)}
          </p>
        ))}
        {p.id === 'rights' && after}
      </section>
    ))}
  </div>
)

const json = (slot: string): any => {
  try {
    return JSON.parse(remember.read(slot, '')) ?? {}
  } catch {
    return {}
  }
}

/** A short code to give to the station: with it the station finds what this browser did, without a name. */
function MyCode({ short, email }: { short: string; email: string }) {
  const { busy, run } = useAction()
  const [got, setGot] = useState<{ code: string; until: string }>()
  const ask = async () => {
    const sub = able() ? await current().catch(() => null) : null
    const going = Object.entries<string>(json('openregia-going')).filter(([k]) => k.startsWith(short + '/'))
    setGot(await api.post(`/public/${short}/privacy/code`, { hearts: json(`openregia-hearts-${short}`).key, room: json(`${ROOM}-${short}`).key, push: sub?.endpoint, going: going.map(([, v]) => v) }))
  }
  return (
    <div className="mt-2 grid justify-items-start gap-2" aria-live="polite">
      {got ? (
        <>
          <p className="text-xl font-bold">{t('my_code_is', { code: got.code })}</p>
          <CopyText text={got.code} />
          <p className="text-sm text-muted">{t('my_code_help', { email, date: date(got.until) })}</p>
        </>
      ) : (
        <Button busy={busy === 'code'} onClick={() => void run('code', ask)}>
          {t('my_code_show')}
        </Button>
      )}
    </div>
  )
}

/** The privacy notice of a station, for everybody. */
export function NoticePage() {
  const short = useParams().station!
  const q = useQuery({ queryKey: ['pub', short, 'privacy'], retry: false, queryFn: () => api.get<{ station: string; email: string; notice: NoticeView }>(`/public/${short}/privacy`) })
  const n = q.data?.notice
  useEffect(() => void (n && (document.title = n.title)), [n?.title]) // eslint-disable-line
  return (
    <main className="mx-auto grid max-w-3xl gap-8 px-5 py-8 sm:px-8">
      {q.error ? (
        (q.error as any).status === 404 ? <Empty icon={<ShieldCheck />} title={t('notice_not_open')} /> : <ErrorBox error={q.error} retry={q.refetch} />
      ) : !n ? (
        <Loading />
      ) : (
        <>
          <header className="flex items-center gap-4">
            <Link to={`/${short}`} className="shrink-0" aria-label={q.data!.station}>
              <Art src={`/api/public/${short}/art/default`} className="size-16 rounded-ctl" />
            </Link>
            <div className="min-w-0">
              <h1 className="wide text-2xl leading-tight font-extrabold" lang={n.lang}>
                {n.title}
              </h1>
              <p className="text-sm text-muted">{t('privacy_changed_on', { date: date(n.at, { dateStyle: 'long' }) })}</p>
            </div>
          </header>
          <NoticeText n={n} after={<MyCode short={short} email={q.data!.email} />} />
        </>
      )}
      <Preferences className="border-t border-line pt-3 text-muted" />
      <Overlays />
    </main>
  )
}
