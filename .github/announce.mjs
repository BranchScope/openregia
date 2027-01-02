// The news of every version, from CHANGELOG.md to the GitHub releases and to the Telegram channel.
//   node .github/announce.mjs notes 1.4.4    prints the notes of a version, for its GitHub release
//   node .github/announce.mjs                posts on Telegram the releases that are not there yet, oldest first, and then
//                                            corrects the older posts whose words in the changelog are different now
//   node .github/announce.mjs all            writes all the older posts again: for when the way they are written changes
//   node .github/announce.mjs channel        gives the channel its picture and its description, from .github/channel
//   node .github/announce.mjs ideas [FILE…]  sends the ideas for the next versions to the owner of the channel, in private
// Each release remembers its post: the link to it stays at the end of its notes. The channel shows what is in
// docs/releases/<version>/channel, in the order of the names, or else the pictures of the changelog. Once a version is out, its pictures and videos stay as they are.
import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { basename } from 'node:path'

const { GITHUB_REPOSITORY: repo = 'BranchScope/openregia', GITHUB_API_URL = 'https://api.github.com', GH_TOKEN, BOT_TOKEN, CHANNEL = 'openregia', PAGES = 'https://t.me', TELEGRAM_API = 'https://api.telegram.org' } = process.env
const home = `https://github.com/${repo}`

const since = (version, from) => version.localeCompare(from, 'en', { numeric: true }) >= 0
/** What the changelog says about a version: its text and its pictures. */
function news(version) {
  const all = readFileSync('CHANGELOG.md', 'utf8').replaceAll('\r', '').split(/^## /m)
  const text = all.find((x) => x.split('\n')[0].trim() === version)?.replace(/^.*\n/, '').trim() ?? ''
  const pictures = [...text.matchAll(/^!\[(.*?)\]\((.+?)\)$/gm)].map(([, alt, path]) => ({ alt, path }))
  const dir = `docs/releases/${version}/channel`
  const own = (existsSync(dir) ? readdirSync(dir) : []).filter((x) => /\.(mp4|jpg)$/.test(x)).sort().map((x) => ({ alt: '', path: dir + '/' + x }))
  const media = (own.length ? own : pictures).slice(0, since(version, '1.15.0') ? 20 : 10) // ten in a group: the older versions have one only
  return { text: text.replace(/^!\[.*?\]\(.+?\)$/gm, '').replace(/\n{3,}/g, '\n\n').trim(), pictures, media }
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
    .replace(/^- (?=\p{Extended_Pictographic})/gmu, '')
    .replace(/^- /gm, '• ')
    .replace(/^#+ (.+)$/gm, '<b>$1</b>')
    .replace(/\*\*(.+?)\*\*/g, '<b>$1</b>')
    .replace(/^\*([^*\n]+)\*$/gm, '<i>$1</i>')
    .replace(/`(.+?)`/g, '<code>$1</code>')
    .replace(/\[(.+?)\]\((.+?)\)/g, (_, a, b) => `<a href="${absolute(b, tag)}">${a}</a>`)
/** The animated version of each emoji. Telegram lets a bot use them in private and in groups if its owner has Premium;
 *  elsewhere the plain ones are what people see. */
let animated
async function alive(text) {
  if (!animated) {
    animated = new Map()
    for (const name of ['RestrictedEmoji', 'NewsEmoji'])
      for (const s of (await telegram('getStickerSet', { name }).catch(() => null))?.stickers ?? []) if (!animated.has(plain(s.emoji))) animated.set(plain(s.emoji), s.custom_emoji_id)
  }
  return text.replace(/\p{Extended_Pictographic}\uFE0F?/gu, (x) => (animated.has(plain(x)) ? `<tg-emoji emoji-id="${animated.get(plain(x))}">${x}</tg-emoji>` : x))
}
const plain = (x) => x.replaceAll('\uFE0F', '')
const visible = (s) => s.replace(/<[^>]+>/g, '').replace(/&\w+;/g, '_').length
/** A message holds 4096 characters. What is longer becomes more of them, each with whole chapters. */
function messages(body) {
  const parts = ['']
  const add = (x) => (visible(parts.at(-1)) + visible(x) > 4000 && parts.push(''), (parts[parts.length - 1] += (parts.at(-1) && '\n\n') + x))
  for (const chapter of body.split(/\n\n(?=<b>[^\n]+<\/b>\n)/)) visible(chapter) > 4000 ? chapter.split('\n\n').forEach(add) : add(chapter)
  return parts
}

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

/** The post of a version that stopped after its pictures, and how many there are: what is missing goes after them. */
async function begun(version) {
  const page = await (await fetch(`${PAGES}/s/${CHANNEL}?${Date.now()}`)).text()
  for (const m of page.split('tgme_widget_message_wrap').reverse()) {
    const said = m.match(/js-message_text"[^>]*>(.*?)<\/div>/s)?.[1].replace(/<[^>]+>/g, '').trim()
    const number = Number(m.match(/data-post="[^"/]+\/(\d+)"/)?.[1])
    if (number && said?.endsWith(`OpenRegia ${version}`)) return { message_id: number, pictures: new Set(m.match(/\/\d+\?single/g)).size || 1 }
  }
}

/** One post, or the pictures and then the text when it does not fit under them. Gives its address. With the number of
 *  a post that is already there, only its words change. It gives back the address of the post and the message with the words and the buttons. */
async function publish(version, silent, post, same) {
  const tag = 'v' + version
  const { text, media: pictures } = news(version)
  const fix = !version.endsWith('.0')
  const title = await alive(`${fix ? '🛠' : '🎉'} <b>OpenRegia ${version}</b>`)
  const body = [title, await alive(forTelegram(text, tag)), await alive(`🚀 To update: <code>./openregia.sh update</code>`), fix ? '#fix' : '#release'].filter(Boolean).join('\n\n')
  const reply_markup = { inline_keyboard: [[{ text: 'Release on GitHub', url: `${home}/releases/tag/${tag}` }], [{ text: 'All the changes', url: compare(version) }, { text: 'Guide', url: `${home}/tree/${tag}#readme` }]] }
  const all = { chat_id: '@' + CHANNEL, parse_mode: 'HTML', disable_notification: silent }
  const kind = (x) => (/\.mp4$/.test(x.path) ? 'video' : 'photo')
  const file = (x) => 'attach://' + basename(x.path)
  const under = pictures.length === 1 && visible(body) <= 1024
  const texts = messages(body)
  const last = (i) => (i === texts.length - 1 ? reply_markup : undefined)
  if (post && same) return { url: `https://t.me/${CHANNEL}/${post}`, words: under ? post : post + pictures.length }
  if (post) {
    const edit = (method, o) => telegram(method, { chat_id: all.chat_id, parse_mode: 'HTML', ...o }).catch((e) => /not modified/.test(e.message) || console.log(`::warning::${version}: ${e.message}`))
    if (pictures.length) await edit('editMessageCaption', { message_id: post, caption: under ? body : title, reply_markup: under ? reply_markup : undefined })
    if (!under) for (const [i, text] of texts.entries()) await edit('editMessageText', { message_id: post + pictures.length + i, text, reply_markup: last(i), link_preview_options: { is_disabled: true } })
    return { url: `https://t.me/${CHANNEL}/${post}`, words: under ? post : post + pictures.length }
  }
  let first, words
  if (under) {
    const [x] = pictures
    first = await telegram(kind(x) === 'video' ? 'sendVideo' : 'sendPhoto', { ...all, [kind(x)]: file(x), caption: body, reply_markup }, [x.path])
  } else {
    const before = pictures.length ? await begun(version) : undefined
    first = before
    for (let i = before?.pictures ?? 0; i < pictures.length; i += 10) {
      const some = pictures.slice(i, i + 10)
      const words = i ? {} : { caption: title, parse_mode: 'HTML' }
      const to = { chat_id: all.chat_id, disable_notification: silent || i > 0 }
      const sent =
        some.length === 1
          ? [await telegram(kind(some[0]) === 'video' ? 'sendVideo' : 'sendPhoto', { ...to, [kind(some[0])]: file(some[0]), ...words }, [some[0].path])]
          : await telegram('sendMediaGroup', { ...to, media: some.map((x, k) => ({ type: kind(x), media: file(x), ...(k ? {} : words) })) }, some.map((x) => x.path))
      first ??= sent[0]
    }
    for (const [i, text] of texts.entries()) {
      const sent = await telegram('sendMessage', { ...all, disable_notification: silent || !!first, text, reply_markup: last(i), link_preview_options: { is_disabled: true }, ...(first && !i && { reply_parameters: { message_id: first.message_id } }) })
      words ??= sent
    }
    first ??= words
  }
  return { url: `https://t.me/${CHANNEL}/${first.message_id}`, words: (words ?? first).message_id }
}

/** Every release stays pinned, the newest on top, and the fixes don't. Telegram tells only the last pinned post, so what comes after it is still to pin. */
async function pin(posts, fixes) {
  const chat_id = '@' + CHANNEL
  for (const message_id of fixes) await telegram('unpinChatMessage', { chat_id, message_id }).catch(() => {}) // most of them never were
  const last = (await telegram('getChat', { chat_id })).pinned_message?.message_id ?? 0
  const due = posts.filter((p) => p > last).sort((a, b) => a - b)
  for (const message_id of due) {
    await telegram('pinChatMessage', { chat_id, message_id, disable_notification: true })
    await new Promise((f) => setTimeout(f, 3500))
  }
  // Telegram writes a line in the channel for every pin. The public page tells which messages they are, a few seconds late, and they go away.
  for (let i = 0; i < 6; i++) {
    const page = await (await fetch(`${PAGES}/s/${CHANNEL}?${Date.now()}`)).text()
    const lines = page.split('tgme_widget_message_wrap').filter((m) => /class="[^"]*\bservice_message\b/.test(m) && / pinned /.test(m.replace(/<[^>]+>/g, ' ')))
    for (const m of lines) await telegram('deleteMessage', { chat_id, message_id: m.match(/data-post="[^"/]+\/(\d+)"/)[1] }).catch((e) => console.log(e.message))
    if (!lines.length && (i > 1 || !due.length)) return
    await new Promise((f) => setTimeout(f, 10000))
  }
}

async function github(path, method = 'GET', body) {
  const r = await fetch(`${GITHUB_API_URL}/repos/${repo}${path}`, { method, headers: { Authorization: `Bearer ${GH_TOKEN}`, Accept: 'application/vnd.github+json' }, body: body && JSON.stringify(body) })
  if (!r.ok) throw Error(`GitHub, ${method} ${path}: ${r.status}`)
  return r.json()
}

async function channel() {
  const chat_id = '@' + CHANNEL
  const no = (e) => /not modified/.test(e.message) || console.log(`::warning::${e.message}. The bot needs the permission to change the info of the channel.`)
  await telegram('setChatDescription', { chat_id, description: readFileSync('.github/channel/description.txt', 'utf8').replaceAll('\r', '').trim() }).catch(no)
  await telegram('setChatPhoto', { chat_id, photo: 'attach://logo.png' }, ['.github/channel/logo.png']).catch(no)
}

/** The ideas go to whoever owns the channel, who decides. Nothing about them ends up in the log. */
async function ideas(files) {
  const owner = (await telegram('getChatAdministrators', { chat_id: '@' + CHANNEL })).find((x) => x.status === 'creator')?.user
  if (owner?.username?.toLowerCase() !== repo.split('/')[0].toLowerCase()) return console.log('::warning::The channel and the repository have owners of different names: nothing sent.')
  const parts = []
  for (const f of files) {
    parts.push('') // a message holds 4096 characters
    for (const x of (await alive(forTelegram(readFileSync(f, 'utf8').replaceAll('\r', ''), 'main'))).split('\n\n')) {
      if (visible(parts.at(-1) + x) > 3800) parts.push('')
      parts[parts.length - 1] += (parts.at(-1) && '\n\n') + x
    }
  }
  try {
    for (const text of parts) await telegram('sendMessage', { chat_id: owner.id, parse_mode: 'HTML', text, link_preview_options: { is_disabled: true } })
    console.log('Sent.')
  } catch (e) {
    if (!/initiate|blocked|chat not found/.test(e.message)) throw e
    console.log('::warning::The owner of the channel has to open the bot and press Start. Then run this again.')
  }
}

process.on('uncaughtException', (e) => {
  console.log(`::error::${e.message}`) // the page of the action shows it
  process.exit(1)
})
if (process.argv[2] === 'notes') console.log(notes(process.argv[3]))
else if (!BOT_TOKEN) console.log('::notice::No BOT_TOKEN among the secrets of the repository: nothing goes to Telegram.')
else if (process.argv[2] === 'ideas') await ideas(process.argv.length > 3 ? process.argv.slice(3) : ['docs/it/ideas.md'])
else if (process.argv[2] === 'channel') await channel()
else {
  const known = versions(), posts = [], fixes = []
  const postOf = (r) => Number(r.body?.match(new RegExp(`https://t.me/${CHANNEL}/(\\d+)`))?.[1] ?? 0)
  const all = (await github('/releases?per_page=100')).filter((r) => !r.draft && known.includes(r.tag_name.slice(1)))
  const due = all.filter((r) => !postOf(r))
  due.sort((a, b) => known.indexOf(b.tag_name.slice(1)) - known.indexOf(a.tag_name.slice(1)))
  for (const [i, r] of due.entries()) {
    const version = r.tag_name.slice(1)
    const { url, words } = await publish(version, i < due.length - 1) // only the newest one makes the phones ring
    await github(`/releases/${r.id}`, 'PATCH', { body: notes(version, url) })
    ;(version.endsWith('.0') ? posts : fixes).push(words)
    console.log(`${version}: ${url}`)
    await new Promise((f) => setTimeout(f, 3500)) // Telegram takes about twenty posts a minute
  }
  for (const r of all.filter(postOf)) {
    const version = r.tag_name.slice(1)
    const before = r.body.replaceAll('\r', '')
    const same = process.argv[2] !== 'all' && before === notes(version, `https://t.me/${CHANNEL}/${postOf(r)}`)
    const { url, words } = await publish(version, true, postOf(r), same)
    ;(version.endsWith('.0') ? posts : fixes).push(words)
    if (same) continue
    const body = notes(version, url)
    if (body !== before) await github(`/releases/${r.id}`, 'PATCH', { body })
    await new Promise((f) => setTimeout(f, 1500))
  }
  await pin(posts, fixes).catch((e) => console.log(`::warning::${e.message}. To pin the versions the bot needs the permission to edit the messages of others.`))
}
