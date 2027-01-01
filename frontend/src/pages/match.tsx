import { useEffect, useReducer, useState } from 'react'
import { useParams } from 'react-router'
import { api } from '@/lib/api'
import { useAwake } from '@/lib/awake'
import { t } from '@/lib/i18n'
import { Keeper } from '@/lib/match'
import { Art, Button, Field, Input, Loading, Notice } from '@/ui'
import { MatchBoard } from '@/ui/match-board'
import { Preferences } from '@/ui/preferences'

const NAME = 'openregia-guest'

/** The page of who keeps the score from the pitch, opened with a private link. */
export function MatchPage() {
  const short = useParams().station!
  const [token] = useState(() => location.hash.slice(1))
  const [, draw] = useReducer((n: number) => n + 1, 0)
  const [name, setName] = useState(() => {
    try {
      return localStorage.getItem(NAME) ?? ''
    } catch {
      return ''
    }
  })
  const [k, setK] = useState<Keeper | null>(null)
  useEffect(() => void (document.title = t('live_score')), [])
  useEffect(() => () => k?.close(), [k])
  useAwake(!!k)
  const enter = (who: string) => {
    try {
      localStorage.setItem(NAME, who)
    } catch {
      /* private browsing */
    }
    const x = new Keeper((ops, rev, signal) => api.post(`/public/${short}/match`, { token, name: who, ops, rev }, signal), `openregia-match-${token.slice(0, 8)}`)
    x.onchange = draw
    setK(x)
  }
  const m = k?.match
  return (
    <main className="mx-auto grid min-h-dvh max-w-lg content-start gap-5 px-4 py-5">
      <header className="flex items-center gap-3">
        <Art src={`/api/public/${short}/art/default`} className="size-11 rounded-ctl" />
        <div className="min-w-0">
          <h1 className="wide text-xl leading-tight font-extrabold">{t('live_score')}</h1>
          <p className="text-sm text-muted">{m ? (m.is_on ? t('what_you_press_is_seen_at_once') : t('nobody_sees_it_yet')) : t('you_keep_the_score_for_the_station')}</p>
        </div>
      </header>
      {!token || k?.gone ? (
        <Notice tone="amber">{k?.gone || t('this_invitation_is_no_longer_valid')}</Notice>
      ) : !k ? (
        <form
          className="grid gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            enter(name.trim())
          }}
        >
          <Field label={t('your_name')} help={t('the_station_sees_it')}>
            <Input required maxLength={40} autoComplete="name" value={name} onChange={(e) => setName(e.target.value)} />
          </Field>
          <Button type="submit" variant="primary" className="min-h-14 text-lg">
            {t('come_in')}
          </Button>
        </form>
      ) : !m ? (
        k.online ? <Loading /> : <Notice tone="amber">{t('no_line_it_opens_when_it_comes_back')}</Notice>
      ) : (
        <MatchBoard k={k} roomy />
      )}
      <Preferences className="border-t border-line pt-3 text-muted" />
    </main>
  )
}
