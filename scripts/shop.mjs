// The shop of the community: looks at everything in shop/ and writes its list, shop/index.json.
//   node scripts/shop.mjs            writes it
//   node scripts/shop.mjs --check    only says whether it is up to date, and what is wrong
import { createHash } from 'node:crypto'
import { existsSync, readFileSync, readdirSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const shop = join(dirname(fileURLToPath(import.meta.url)), '..', 'shop')
const KINDS = { theme: 'theme.json', layout: 'layout.json', automation: 'automation.json', jingle: /^[\w-]+\.(mp3|ogg|flac)$/, extension: /^[\w-]+\.zip$/ }
const LICENSES = ['CC0-1.0', 'CC-BY-4.0', 'CC-BY-SA-4.0', 'MIT', 'Apache-2.0', 'GPL-3.0-or-later', 'AGPL-3.0-or-later']
const PREVIEW = /^preview\.(webp|png|jpg|mp3|ogg)$/
const LARGEST = { theme: 64 << 10, layout: 64 << 10, automation: 16 << 10, jingle: 3 << 20, extension: 8 << 20, preview: 300 << 10 }

const bad = []
const folders = (d) => (existsSync(d) ? readdirSync(d, { withFileTypes: true }).filter((x) => x.isDirectory()).map((x) => x.name).sort() : [])
const items = []
for (const kind of folders(shop)) {
  if (!KINDS[kind]) bad.push(`shop/${kind}: there is no such kind`)
  else
    for (const name of folders(join(shop, kind))) {
      const at = `${kind}/${name}`
      const wrong = (why) => bad.push(`shop/${at}: ${why}`)
      const files = readdirSync(join(shop, at))
      const json = (f) => {
        try {
          return JSON.parse(readFileSync(join(shop, at, f), 'utf8'))
        } catch (e) {
          wrong(`${f}: ${e.message}`)
          return {}
        }
      }
      const file = (f, most) => {
        let b = readFileSync(join(shop, at, f))
        // Git may change the ends of the lines on Windows.
        if (f.endsWith('.json')) b = Buffer.from(b.toString('utf8').replaceAll('\r\n', '\n'))
        if (b.length > most) wrong(`${f} is larger than ${most >> 10} kB`)
        return { path: `${at}/${f}`, size: b.length, sha256: createHash('sha256').update(b).digest('hex') }
      }
      const main = files.find((f) => (typeof KINDS[kind] === 'string' ? f === KINDS[kind] : KINDS[kind].test(f) && !PREVIEW.test(f)))
      const preview = files.find((f) => PREVIEW.test(f))
      const card = files.includes('item.json') ? json('item.json') : {}
      if (!/^[a-z0-9-]{2,40}$/.test(name)) wrong('the name of the folder: small letters, numbers and dashes')
      if (!card.name?.en || !card.about?.en) wrong('item.json needs "name" and "about", at least in English')
      if (!card.author) wrong('item.json needs an "author"')
      if (!LICENSES.includes(card.license)) wrong(`"license" has to be one of ${LICENSES.join(', ')}`)
      if (card.home && !card.home.startsWith('https://')) wrong('"home" begins with https://')
      if (!main) {
        wrong(`${typeof KINDS[kind] === 'string' ? KINDS[kind] : 'its file'} is missing`)
        continue
      }
      const extra = files.filter((f) => f !== main && f !== preview && f !== 'item.json' && f !== 'README.md')
      if (extra.length) wrong(`what are ${extra.join(', ')} for?`)
      if (main.endsWith('.json')) {
        const v = json(main)
        const text = JSON.stringify(v)
        // What belongs to one station only: its pictures, its tracks, its playlists.
        if (/"(image|id)":"(?!")[^"]*\/|"id":[1-9]/.test(text)) wrong(`${main} points to something of your station`)
        if (/<script|javascript:/i.test(text)) wrong(`${main} holds a program`)
      }
      items.push({
        id: at, kind, name: card.name, about: card.about, author: card.author, home: card.home ?? '', license: card.license, version: card.version ?? '1.0',
        file: file(main, LARGEST[kind]), ...(preview && { preview: file(preview, LARGEST.preview) }),
      })
    }
}
const text = JSON.stringify({ format: 1, items }, null, 2) + '\n'
const list = join(shop, 'index.json')
const old = existsSync(list) ? readFileSync(list, 'utf8').replaceAll('\r\n', '\n') : ''
if (process.argv.includes('--check')) {
  if (old !== text) bad.push('shop/index.json is not up to date: run "node scripts/shop.mjs"')
} else if (!bad.length) writeFileSync(list, text)
bad.forEach((x) => console.log(x))
if (bad.length) process.exit(1)
console.log(`${items.length} things in the shop`)
