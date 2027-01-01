// Removes from the titles of the tracks what belongs to videos.

declare const Javy: { IO: { readSync(fd: number, into: Uint8Array): number; writeSync(fd: number, from: Uint8Array): void } }

let rest = ''
/** Reads a line: the first is what has happened, the others are answers. */
function read(): any {
  const b = new Uint8Array(65536)
  while (!rest.includes('\n')) {
    const n = Javy.IO.readSync(0, b)
    if (n <= 0) throw new Error('nothing to read')
    rest += new TextDecoder().decode(b.subarray(0, n), { stream: false })
  }
  const end = rest.indexOf('\n')
  const line = rest.slice(0, end)
  rest = rest.slice(end + 1)
  return JSON.parse(line)
}
const say = (s: string) => Javy.IO.writeSync(1, new TextEncoder().encode(s + '\n'))
/** Asks OpenRegia for something, and waits for the answer. */
function ask(what: object): any {
  say(JSON.stringify(what))
  const a = read()
  if (a.status !== 200) throw new Error(a.error ?? a.body?.error ?? `answer ${a.status}`)
  return a.body
}

const WORDS = /\s*[([](official\s+)?(music\s+)?(video(\s*clip)?|audio|lyrics?(\s+video)?|visuali[sz]er|hd|hq|4k|official)(\s+(hd|hq|4k))?[)\]]/gi

const event = read()
const MOST = 150 // in one go: OpenRegia answers to 200 requests, and no more
let changed = 0
for (let from = 0; changed < MOST; from += 500) {
  const found = ask({ call: `GET /api/stations/{station}/media?flat=1&limit=500&offset=${from}` }).files ?? []
  for (const m of found) {
    const title = m.title.replace(WORDS, '').trim()
    if (!title || title === m.title) continue
    say(`${m.title} → ${title}`)
    if (!event.settings.try) ask({ call: `PUT /api/stations/{station}/media/${m.id}`, body: { title } })
    if (++changed === MOST) break
  }
  if (found.length < 500) break
}
say(event.settings.try ? `${changed} titles to clean. Turn off the trial to change them.` : `${changed} titles cleaned.`)
if (changed === MOST) say("There are more: run it again.")
