import { api } from '@/lib/api'
import { t } from '@/lib/i18n'
import { confirm, toast } from '@/ui'

// Every change can go back: the server keeps how things were. Here is the way to ask for it, from the message that follows a
// change and from the activity log.

let times = 0
const subs = new Set<() => void>()
/** How many times something went back: the pages begin again from what the server says. */
export const undone = {
  get: () => times,
  sub: (f: () => void) => (subs.add(f), () => void subs.delete(f)),
}

export async function putBack(change: number | string) {
  try {
    const ask = (force: boolean) => api.post<{ changed: string[] | null }>(`/changes/${change}/undo`, { force })
    const r = await ask(false)
    if (r.changed?.length) {
      const names = r.changed.filter(Boolean).slice(0, 4).join(', ') || '…'
      if (!(await confirm({ title: t('it_was_changed_again'), body: t('names_changed_again', { names }), action: t('put_back_anyway'), danger: true }))) return
      await ask(true)
    }
    times++
    subs.forEach((f) => f())
    toast(t('everything_is_as_it_was'))
  } catch (e: any) {
    toast(e.message, 'error')
  }
}
