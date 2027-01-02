import { useSyncExternalStore } from 'react'
import { lang, t } from '@/lib/i18n'
import { ApiError } from './api'
import { tab } from './tab'

export const AUDIO = '.mp3,.flac,.wav,.ogg,.oga,.opus,.m4a,.m4b,.aac,.wma,.aif,.aiff,.mka,.webm,.mp4,audio/*'

// Upload queue in chunks: if the network drops, it resumes where it left off.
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
  onSent?: (part: number) => void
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

async function send(task: Task) {
  let offset = 0
  let fails = 0
  while (offset < task.size) {
    const q = new URLSearchParams({ ...task.params, id: task.id, name: task.name, offset: String(offset), total: String(task.size) })
    try {
      const r = await fetch(`/api${task.url}?${q}`, { method: 'POST', headers: { 'X-OpenRegia': '1', 'X-Language': lang, 'X-Tab': tab }, body: task.file.slice(offset, offset + CHUNK) })
      const j = await r.json().catch(() => ({}))
      if (r.status === 409 && j.code === 'resume') {
        offset = Number(r.headers.get('X-Upload-Offset') ?? 0)
        continue
      }
      if (!r.ok) throw new ApiError(j.error ?? t('upload_failed'), r.status)
      fails = 0
      offset = Math.min(task.size, offset + CHUNK)
      task.sent = offset
      task.onSent?.(offset / task.size)
      emit()
      if (j.done) task.onDone?.(j)
    } catch (e: any) {
      const retry = !(e instanceof ApiError) || e.status >= 500 || e.status === 409
      if (!retry || ++fails > 6) throw e instanceof ApiError ? e : new Error(t('connection_lost'))
      await wait(1000 * 2 ** Math.min(fails, 4))
    }
  }
}
async function pump() {
  while (active < 3) {
    const task = tasks.find((x) => x.state === 'wait')
    if (!task) return
    active++
    task.state = 'send'
    emit()
    void send(task)
      .then(() => (task.state = 'done'))
      .catch((e) => {
        task.state = 'error'
        task.error = e.message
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
/** One file that is waited for, out of the queue. It gives what the server answers in the end. */
export async function uploadFile(file: File, url: string, params: Record<string, string>, onSent: (part: number) => void): Promise<any> {
  let done: any
  await send({ id: uuid(), name: file.name, size: file.size, sent: 0, state: 'send', file, url, params, onSent, onDone: (r) => (done = r) })
  return done
}
export function clearUploads() {
  tasks = tasks.filter((task) => task.state === 'send' || task.state === 'wait')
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
  if (tasks.some((task) => task.state === 'send' || task.state === 'wait')) e.preventDefault()
})

/** Also reads dropped folders, keeping their structure. */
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
