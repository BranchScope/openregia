import { api } from './api'
import { able, current } from './push'

export interface Device {
  id: number
  name: string
  here: boolean
  created_at: string
  rang_at: string | null
}
export type Kind = 'air' | 'guests' | 'requests' | 'messages' | 'approve' | 'station' | 'team' | 'numbers' | 'server'
export interface News {
  key: string
  devices: Device[]
  kinds: Kind[]
  off: string[]
  silent: number[]
  stations: { id: number; name: string }[]
}

// This browser remembers for whom it has the notifications on: they stop when that person signs out, and begin again when they come back.
const MARK = 'openregia-device'
export function markDevice(user: number | null) {
  try {
    if (user) localStorage.setItem(MARK, String(user))
    else localStorage.removeItem(MARK)
  } catch {
    /* private browsing */
  }
}
export function marked(user: number) {
  try {
    return localStorage.getItem(MARK) === String(user) && able() && Notification.permission === 'granted'
  } catch {
    return false
  }
}
/** Says again to the server where this browser receives them: the address can change, and so can the session. */
export async function keepDevice() {
  const sub = await current()
  if (sub) await api.post('/me/devices', sub.toJSON())
  return !!sub
}
