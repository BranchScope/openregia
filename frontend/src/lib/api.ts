import { away } from '@/lib/away'
import { lang, t } from '@/lib/i18n'
import { base, moved } from './spare'
import { tab } from './tab'

export class ApiError extends Error {
  constructor(
    message: string,
    public status: number,
    public code = '',
    /** The rest of the answer: with "both", how the thing is now. */
    public data?: any,
  ) {
    super(message)
  }
}

type Body = unknown

/** The last thing that was changed and can go back, for the message that says it is done. */
export const changed = { id: '', of: '', at: 0 }

async function request<T>(method: string, path: string, body?: Body, raw?: BodyInit, signal?: AbortSignal, again = false): Promise<T> {
  let res: Response
  try {
    res = await fetch(base() + '/api' + path, {
      method,
      headers: { 'X-OpenRegia': '1', 'X-Language': lang, 'X-Tab': tab, ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}) },
      body: raw ?? (body !== undefined ? JSON.stringify(body) : undefined),
      signal,
    })
  } catch {
    if (!again && !signal?.aborted && (await moved())) return request(method, path, body, raw, signal, true)
    throw new ApiError(t('openregia_isnt_responding_check_your_connection'), 0)
  }
  const text = await res.text()
  let data: any = text
  try {
    data = JSON.parse(text)
  } catch {
    /* text response */
  }
  if (data?.code === 'away' || (data === text && res.status > 501 && res.status < 505)) { // it did not arrive there
    away.lost()
    throw new ApiError(t('openregia_is_being_updated_try_again'), res.status, 'away')
  }
  if (data?.code === 'two') throw new ApiError(data.error, res.status, 'two') // it is not done yet: a second person has to say yes
  if (!res.ok) throw new ApiError(data?.error || t('something_went_wrong'), res.status, data?.code, data)
  const id = res.headers.get('X-Change')
  if (id) Object.assign(changed, { id, of: decodeURIComponent(res.headers.get('X-Change-Of') ?? ''), at: Date.now() })
  return data as T
}

export const api = {
  get: <T>(p: string, signal?: AbortSignal) => request<T>('GET', p, undefined, undefined, signal),
  post: <T = any>(p: string, b: Body = {}, signal?: AbortSignal) => request<T>('POST', p, b, undefined, signal),
  put: <T = any>(p: string, b: Body = {}) => request<T>('PUT', p, b),
  del: <T = any>(p: string) => request<T>('DELETE', p),
  upload: <T = any>(p: string, file: BodyInit) => request<T>('POST', p, undefined, file),
}

/** Covers and streams of this installation are taken from the address the user came in with: the public one may not be active yet, or may be http while the page is https. */
export const here = (u: string) => u.replace(/^https?:\/\/[^/]+(?=\/(api\/public|listen|hls)\/)/, base())

/** Builds ?a=1&b=2, skipping empty values. */
export function qs(o: Record<string, string | number | boolean | undefined | null>): string {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(o)) if (v !== undefined && v !== null && v !== '' && v !== false) p.set(k, v === true ? '1' : String(v))
  const s = p.toString()
  return s ? '?' + s : ''
}
