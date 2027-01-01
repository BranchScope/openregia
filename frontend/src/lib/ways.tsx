import { LogIn } from 'lucide-react'
import { useState } from 'react'
import { useSearchParams } from 'react-router'
import { Button } from '@/ui'
import { api } from './api'
import { t } from './i18n'

/** Another service where people have an account, such as Google. */
export interface Way {
  id: number
  name: string
}

/** Goes to the service, which then sends the browser back. */
export const leave = (path: string, next?: string) => api.post<{ address: string }>(path, { next }).then((r) => location.assign(r.address))

/** Why somebody came back without getting in. */
export const useProblem = () => {
  const p = useSearchParams()[0].get('problem')
  if (!p) return ''
  return (
    {
      late: t('too_much_time_went_by_try'),
      canceled: t('you_canceled_signing_in'),
      unknown: t('nobody_here_has_that_address'),
      unsure: t('that_service_doesnt_vouch_for_your'),
      taken: t('that_account_is_already_linked_to'),
    }[p] ?? t('that_service_didnt_answer_as_expected')
  )
}

export function Ways({ all, next, failed }: { all: Way[]; next: string; failed: (e: string) => void }) {
  const [busy, setBusy] = useState(0)
  return all.map((w) => (
    <Button
      key={w.id}
      icon={<LogIn className="size-4" />}
      busy={busy === w.id}
      onClick={() => {
        setBusy(w.id)
        leave(`/auth/with/${w.id}`, next).catch((e) => {
          setBusy(0)
          failed(e.message)
        })
      }}
    >
      {t('sign_in_with_name', { name: w.name })}
    </Button>
  ))
}
