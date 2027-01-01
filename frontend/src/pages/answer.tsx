import { useEffect, useState } from 'react'
import { useParams } from 'react-router'
import { api } from '@/lib/api'
import { dateTime } from '@/lib/format'
import { t } from '@/lib/i18n'
import type { Use } from '@/lib/types'
import { Art, Button, ErrorBox, Loading, Overlays, Tag, confirm, useAction } from '@/ui'
import { Preferences } from '@/ui/preferences'
import { nameOfUse } from '@/ui/said'

interface Answer {
  station: string
  name: string
  at: string
  text: string
  asked: Use[]
  agreed: Use[]
  withdrawn: Partial<Record<Use, string>>
}

/** The page of one guest: what they read, what they answered, and the way to change their mind. */
export function AnswerPage() {
  const short = useParams().station!
  const [code] = useState(() => location.hash.slice(1))
  const [a, setA] = useState<Answer | null>(null)
  const [error, setError] = useState<unknown>(null)
  const { busy, run } = useAction()
  useEffect(() => void (document.title = t('what_you_answered')), [])
  // Not in the address: that ends up in the logs.
  useEffect(() => void api.post<Answer>(`/public/${short}/guest/answer`, { code }).then(setA, setError), [short, code])
  const withdraw = async (use: Use | '') => {
    if (await confirm({ title: t('withdraw_your_yes'), body: t('withdraw_explained', { name: a!.station }), action: t('withdraw'), danger: true })) await run(use || 'all', async () => setA(await api.post<Answer>(`/public/${short}/guest/withdraw`, { code, use })), t('withdrawn_and_told', { name: a!.station }))
  }
  const left = a?.agreed.filter((u) => !a.withdrawn[u]) ?? []
  return (
    <main className="mx-auto grid min-h-dvh max-w-lg content-center gap-6 px-5 py-8">
      <header className="flex items-center gap-4">
        <Art src={`/api/public/${short}/art/default`} className="size-16 rounded-ctl" />
        <div className="min-w-0">
          <h1 className="wide text-2xl leading-tight font-extrabold">{t('what_you_answered')}</h1>
          {a && <p className="text-muted">{t('name_to_station_on_date', { name: a.name, station: a.station, date: dateTime(a.at) })}</p>}
        </div>
      </header>
      {error ? (
        <ErrorBox error={error} />
      ) : !a ? (
        <Loading />
      ) : (
        <>
          {a.asked.length > 0 && (
            <ul className="grid divide-y divide-line border-y border-line">
              {a.asked.map((u) => {
                const yes = left.includes(u)
                return (
                  <li key={u} className="flex min-h-14 flex-wrap items-center gap-x-3 gap-y-1 py-2">
                    <span className="min-w-0 flex-1 font-semibold first-letter:uppercase">{nameOfUse(u)}</span>
                    <Tag tone={yes ? 'ok' : undefined}>{yes ? t('yes') : a.withdrawn[u] ? t('withdrawn_on', { date: dateTime(a.withdrawn[u]!) }) : t('no_not_agreed')}</Tag>
                    {yes && (
                      <Button small busy={busy === u} onClick={() => void withdraw(u)}>
                        {t('withdraw')}
                      </Button>
                    )}
                  </li>
                )
              })}
            </ul>
          )}
          {left.length > 1 && (
            <Button variant="danger" busy={busy === 'all'} onClick={() => void withdraw('')}>
              {t('withdraw_everything')}
            </Button>
          )}
          <section className="grid gap-2">
            <h2 className="font-bold">{t('what_you_read')}</h2>
            <p className="text-sm leading-relaxed whitespace-pre-line text-muted">{a.text}</p>
          </section>
          <p className="text-note text-muted">{t('ask_the_radio_to_delete', { name: a.station })}</p>
        </>
      )}
      <Preferences className="border-t border-line pt-3 text-muted" />
      <Overlays />
    </main>
  )
}
