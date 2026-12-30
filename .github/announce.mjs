// The news of every version, from CHANGELOG.md to the GitHub releases and to the Telegram channel.
//   node .github/announce.mjs notes 1.4.4    prints the notes of a version, for its GitHub release
//   node .github/announce.mjs                posts on Telegram the releases that are not there yet, oldest first
// Each release remembers its post: the link to it stays at the end of its notes.
import { readFileSync } from 'node:fs'
import { basename } from 'node:path'

const { GITHUB_REPOSITORY: repo = 'BranchScope/openregia', GITHUB_API_URL = 'https://api.github.com', GH_TOKEN, BOT_TOKEN, CHANNEL = 'openregia', TELEGRAM_API = 'https://api.telegram.org' } = process.env
const home = `https://github.com/${repo}`

/** What the changelog says about a version: its text and its pictures. */
function news(version) {
  const all = readFileSync('CHANGELOG.md', 'utf8').replaceAll('\r', '').split(/^## /m)
  const text = all.find((x) => x.split('\n')[0].trim() === version)?.replace(/^.*\n/, '').trim() ?? ''
  const pictures = [...text.matchAll(/^!\[(.*?)\]\((.+?)\)$/gm)].map(([, alt, path]) => ({ alt, path }))
  return { text: text.replace(/^!\[.*?\]\(.+?\)$/gm, '').replace(/\n{3,}/g, '\n\n').trim(), pictures }
}
const absolute = (path, tag, kind) => (/^https?:/.test(path) ? path : kind === 'raw' ? `https://raw.githubusercontent.com/${repo}/main/${path}` : `${home}/blob/${tag}/${path}`)

const versions = () => [...readFileSync('CHANGELOG.md', 'utf8').matchAll(/^## (\S+)/gm)].map((m) => m[1])
const compare = (version) => {
  const before = versions()[versions().indexOf(version) + 1]
  return before ? `${home}/compare/v${before}...v${version}` : `${home}/commits/v${version}`
}

/** The notes of a release on GitHub. */
function notes(version, post) {
  const { text, pictures } = news(version)
  const tag = 'v' + version
  return [
    text.replace(/\]\((?!https?:)(.+?)\)/g, (_, p) => `](${absolute(p, tag)})`),
    ...pictures.map((x) => (/\.mp4$/.test(x.path) ? absolute(x.path, tag, 'raw') : `![${x.alt}](${absolute(x.path, tag, 'raw')})`)),
    `**All the changes**: ${compare(version)}`,
    post && `[This version on Telegram](${post})`,
  ]
    .filter(Boolean)
    .join('\n\n')
}

const html = (s) => s.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;')
/** The same text for Telegram, which knows only a little HTML. */
const forTelegram = (text, tag) =>
  html(text)
    .replace(/^- /gm, '• ')
    .replace(/^#+ (.+)$/gm, '<b>$1</b>')
    .replace(/\*\*(.+?)\*\*/g, '<b>$1</b>')
    .replace(/`(.+?)`/g, '<code>$1</code>')
    .replace(/\[(.+?)\]\((.+?)\)/g, (_, a, b) => `<a href="${absolute(b, tag)}">${a}</a>`)
const visible = (s) => s.replace(/<[^>]+>/g, '').replace(/&\w+;/g, '_').length

async function telegram(method, fields, files = []) {
  const f = new FormData()
  for (const [k, v] of Object.entries(fields)) if (v !== undefined) f.set(k, typeof v === 'object' ? JSON.stringify(v) : String(v))
  for (const x of files) f.set(basename(x), new Blob([readFileSync(x)]), basename(x))
  for (let again = 0; ; again++) {
    const r = await (await fetch(`${TELEGRAM_API}/bot${BOT_TOKEN}/${method}`, { method: 'POST', body: f })).json()
    if (r.ok) return r.result
    if (r.error_code !== 429 || again > 5) throw Error(`Telegram, ${method}: ${r.description}`)
    await new Promise((f) => setTimeout(f, (r.parameters?.retry_after ?? 5) * 1000 + 500))
  }
}

/** One post, or the pictures and then the text when it does not fit under them. Gives its address. */
async function publish(version, silent) {
  const tag = 'v' + version
  const { text, pictures } = news(version)
  const fix = !version.endsWith('.0')
  const title = `<b>OpenRegia ${version}</b>`
  const body = [title, forTelegram(text, tag), `To update: <code>./openregia.sh update</code>`, fix ? '#fix' : '#release'].filter(Boolean).join('\n\n')
  const reply_markup = { inline_keyboard: [[{ text: 'Release on GitHub', url: `${home}/releases/tag/${tag}` }], [{ text: 'All the changes', url: compare(version) }, { text: 'Guide', url: `${home}/tree/${tag}#readme` }]] }
  const all = { chat_id: '@' + CHANNEL, parse_mode: 'HTML', disable_notification: silent }
  const kind = (x) => (/\.mp4$/.test(x.path) ? 'video' : 'photo')
  const file = (x) => 'attach://' + basename(x.path)
  let first
  if (pictures.length === 1 && visible(body) <= 1024) {
    const [x] = pictures
    first = await telegram(kind(x) === 'video' ? 'sendVideo' : 'sendPhoto', { ...all, [kind(x)]: file(x), caption: body, reply_markup }, [x.path])
  } else {
    if (pictures.length === 1) [first] = [await telegram(kind(pictures[0]) === 'video' ? 'sendVideo' : 'sendPhoto', { ...all, [kind(pictures[0])]: file(pictures[0]), caption: title }, [pictures[0].path])]
    else if (pictures.length) {
      const media = pictures.slice(0, 10).map((x, i) => ({ type: kind(x), media: file(x), ...(i ? {} : { caption: title, parse_mode: 'HTML' }) }))
      ;[first] = await telegram('sendMediaGroup', { chat_id: all.chat_id, disable_notification: silent, media }, pictures.slice(0, 10).map((x) => x.path))
    }
    const m = await telegram('sendMessage', { ...all, disable_notification: silent || !!first, text: body, reply_markup, link_preview_options: { is_disabled: true }, ...(first && { reply_parameters: { message_id: first.message_id } }) })
    first ??= m
  }
  return `https://t.me/${CHANNEL}/${first.message_id}`
}

async function github(path, method = 'GET', body) {
  const r = await fetch(`${GITHUB_API_URL}/repos/${repo}${path}`, { method, headers: { Authorization: `Bearer ${GH_TOKEN}`, Accept: 'application/vnd.github+json' }, body: body && JSON.stringify(body) })
  if (!r.ok) throw Error(`GitHub, ${method} ${path}: ${r.status}`)
  return r.json()
}

if (process.argv[2] === 'notes') console.log(notes(process.argv[3]))
else if (!BOT_TOKEN) console.log('::notice::No BOT_TOKEN among the secrets of the repository: nothing goes to Telegram.')
else {
  const known = versions()
  const due = (await github('/releases?per_page=100')).filter((r) => !r.draft && !r.body?.includes(`https://t.me/${CHANNEL}/`) && known.includes(r.tag_name.slice(1)))
  due.sort((a, b) => known.indexOf(b.tag_name.slice(1)) - known.indexOf(a.tag_name.slice(1)))
  for (const [i, r] of due.entries()) {
    const version = r.tag_name.slice(1)
    const post = await publish(version, i < due.length - 1) // only the newest one makes the phones ring
    await github(`/releases/${r.id}`, 'PATCH', { body: notes(version, post) })
    console.log(`${version}: ${post}`)
    await new Promise((f) => setTimeout(f, 3500)) // Telegram takes about twenty posts a minute
  }
}
