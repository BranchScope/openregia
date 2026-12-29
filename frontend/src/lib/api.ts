import { lang, t } from '@/lib/i18n'

export class ApiError extends Error {
  constructor(
    message: string,
    public status: number,
    public code = '',
  ) {
    super(message)
  }
}

type Body = unknown

async function request<T>(method: string, path: string, body?: Body, raw?: BodyInit): Promise<T> {
  let res: Response
  try {
    res = await fetch('/api' + path, {
      method,
      headers: { 'X-OpenRegia': '1', 'X-Language': lang, ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}) },
      body: raw ?? (body !== undefined ? JSON.stringify(body) : undefined),
    })
  } catch {
    throw new ApiError(t("OpenRegia isn't responding. Check your connection."), 0)
  }
  const text = await res.text()
  let data: any = text
  try {
    data = JSON.parse(text)
  } catch {
    /* text response */
  }
  if (!res.ok) throw new ApiError(data?.error || t('Something went wrong'), res.status, data?.code)
  return data as T
}

export const api = {
  get: <T>(p: string) => request<T>('GET', p),
  post: <T = any>(p: string, b: Body = {}) => request<T>('POST', p, b),
  put: <T = any>(p: string, b: Body = {}) => request<T>('PUT', p, b),
  del: <T = any>(p: string) => request<T>('DELETE', p),
  upload: <T = any>(p: string, file: BodyInit) => request<T>('POST', p, undefined, file),
}

/** Covers and streams of this installation are taken from the address the user came in with: the public one may not be active yet, or may be http while the page is https. */
export const here = (u: string) => u.replace(/^https?:\/\/[^/]+(?=\/(api\/public|listen|hls)\/)/, '')

/** Builds ?a=1&b=2, skipping empty values. */
export function qs(o: Record<string, string | number | boolean | undefined | null>): string {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(o)) if (v !== undefined && v !== null && v !== '' && v !== false) p.set(k, v === true ? '1' : String(v))
  const s = p.toString()
  return s ? '?' + s : ''
}
