import { here } from './api'

// Which seconds of an episode come out of the speakers: from here the station sees where people leave. Nothing says who they are.

const EVERY = 30_000
let file = ''
let pieces: [number, number][] = []
let timer = 0

function send() {
  clearTimeout(timer)
  timer = 0
  const at = file.match(/^(.*\/api\/public\/[^/]+\/podcasts\/\d+\/episodes\/\d+)\/audio/)?.[1]
  const body = pieces.filter(([a, b]) => b - a >= 1)
  pieces = pieces.slice(-1).map(([, b]) => [b, b])
  for (let i = 0; at && i < body.length; i += 50) void fetch(here(at + '/heard'), { method: 'POST', keepalive: true, headers: { 'Content-Type': 'application/json', 'X-OpenRegia': '1' }, body: JSON.stringify({ pieces: body.slice(i, i + 50) }) }).catch(() => {})
}

/** Called while an episode plays. What is skipped is not heard. */
export function heard(url: string, time: number) {
  if (!url.includes('/api/public/')) return
  if (url !== file) {
    if (file) send()
    file = url
    pieces = []
  }
  const last = pieces.at(-1)
  if (last && time >= last[1] && time - last[1] < 3) last[1] = time
  else pieces.push([time, time])
  timer ||= window.setTimeout(send, EVERY)
}

addEventListener('pagehide', () => file && send())
document.addEventListener('visibilitychange', () => document.hidden && file && send())
