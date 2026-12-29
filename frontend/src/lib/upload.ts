import { useSyncExternalStore } from 'react'
import { ApiError } from './api'

// Coda di caricamento a pezzi: se cade la rete riprende da dove era arrivata.
export interface Job {
  id: string
  name: string
  size: number
  sent: number
  state: 'wait' | 'send' | 'done' | 'error'
  error?: string
}
interface Task extends Job {
  file: File
  url: string
  params: Record<string, string>
  onDone?: (r: any) => void
}
const CHUNK = 8 << 20
let tasks: Task[] = []
let active = 0
const subs = new Set<() => void>()
const emit = () => {
  tasks = [...tasks]
  subs.forEach((f) => f())
}
const uuid = () => (crypto.randomUUID ? crypto.randomUUID() : Array.from({ length: 32 }, () => Math.floor(Math.random() * 16).toString(16)).join(''))
const wait = (ms: number) => new Promise((r) => setTimeout(r, ms))

async function send(t: Task) {
  let offset = 0
  let fails = 0
  while (offset < t.size) {
    const q = new URLSearchParams({ ...t.params, id: t.id, name: t.name, offset: String(offset), total: String(t.size) })
    try {
      const r = await fetch(`/api${t.url}?${q}`, { method: 'POST', headers: { 'X-OpenRegia': '1' }, body: t.file.slice(offset, offset + CHUNK) })
      const j = await r.json().catch(() => ({}))
      if (r.status === 409 && j.code === 'resume') {
        offset = Number(r.headers.get('X-Upload-Offset') ?? 0)
        continue
      }
      if (!r.ok) throw new ApiError(j.error ?? 'Caricamento non riuscito', r.status)
      fails = 0
      offset = Math.min(t.size, offset + CHUNK)
      t.sent = offset
      emit()
      if (j.done) t.onDone?.(j)
    } catch (e: any) {
      const retry = !(e instanceof ApiError) || e.status >= 500 || e.status === 409
      if (!retry || ++fails > 6) throw e instanceof ApiError ? e : new Error('Connessione interrotta')
      await wait(1000 * 2 ** Math.min(fails, 4))
    }
  }
}
async function pump() {
  while (active < 3) {
    const t = tasks.find((x) => x.state === 'wait')
    if (!t) return
    active++
    t.state = 'send'
    emit()
    void send(t)
      .then(() => (t.state = 'done'))
      .catch((e) => {
        t.state = 'error'
        t.error = e.message
      })
      .finally(() => {
        active--
        emit()
        void pump()
      })
  }
}
export function uploadFiles(files: { file: File; params?: Record<string, string> }[], url: string, onDone?: (r: any) => void) {
  tasks.push(...files.map(({ file, params }) => ({ id: uuid(), name: file.name, size: file.size, sent: 0, state: 'wait' as const, file, url, params: params ?? {}, onDone })))
  emit()
  void pump()
}
export function clearUploads() {
  tasks = tasks.filter((t) => t.state === 'send' || t.state === 'wait')
  emit()
}
export const useUploads = () =>
  useSyncExternalStore(
    (f) => {
      subs.add(f)
      return () => subs.delete(f)
    },
    () => tasks as Job[],
  )
addEventListener('beforeunload', (e) => {
  if (tasks.some((t) => t.state === 'send' || t.state === 'wait')) e.preventDefault()
})

/** Legge anche le cartelle trascinate, conservandone la struttura. */
export async function filesFromDrop(dt: DataTransfer): Promise<{ file: File; dir: string }[]> {
  const out: { file: File; dir: string }[] = []
  const walk = async (e: any, dir: string): Promise<void> => {
    if (e.isFile) {
      out.push({ file: await new Promise<File>((ok, ko) => e.file(ok, ko)), dir })
    } else if (e.isDirectory) {
      const r = e.createReader()
      for (;;) {
        const list: any[] = await new Promise((ok, ko) => r.readEntries(ok, ko))
        if (!list.length) break
        for (const x of list) await walk(x, dir ? `${dir}/${e.name}` : e.name)
      }
    }
  }
  const entries = [...dt.items].map((i) => i.webkitGetAsEntry?.()).filter(Boolean)
  if (!entries.length) return [...dt.files].map((file) => ({ file, dir: '' }))
  for (const e of entries) await walk(e, '')
  return out
}
