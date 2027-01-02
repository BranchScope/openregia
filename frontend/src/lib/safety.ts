import { toast } from '@/ui'
import { plural } from './i18n'

/** A show that goes out some seconds late: what can still be thrown away. See internal/safety. */
export interface Safety {
  has: number // seconds
  want: number
  covered: number // seconds of the jingle that are left
  deaf: boolean // what is said now is thrown away too
}

const KEY = 'regia-safety'
/** How many buttons that throw away are on this page. While there is one, Backspace is theirs: on a Mac it is the key called delete. */
export const safetyKeys = { on: 0 }
/** How many seconds late this host wants to be. The station can only ask for more. */
export const safetyAsked = () => Number(localStorage.getItem(KEY)) || 0
export const askSafety = (n: number) => localStorage.setItem(KEY, String(n))
export const thrownAway = (gone: number) => toast(plural(Math.round(gone * 10) / 10, 'n_seconds_thrown_away'))
