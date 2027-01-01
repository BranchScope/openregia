// The scenes of the video. Everything moves with the Web Animations API, stopped, or with a function of the time: seek() decides the moment.
const q = new URLSearchParams(location.search)
const post = q.has('post') // for a channel: 4:5, with only the scenes of a release
const tall = q.has('tall') || post
const only = q.get('only')?.split(',')
const tagline = q.get('tagline')
const T = await (await fetch(`${q.get('lang') ?? 'en'}.json`)).json()
document.body.classList.toggle('tall', tall)
document.body.classList.toggle('post', post)
if (tagline) T.intro.text = tagline

const SMOOTH = 'cubic-bezier(.2,.8,.2,1)'
const scenes = []
let length = 0

const h = (html) => {
  const t = document.createElement('template')
  t.innerHTML = html.trim()
  return t.content.firstChild
}
const range = (n, f) => Array.from({ length: n }, (_, i) => f(i)).join('')
const clamp = (x, a = 0, b = 1) => Math.min(b, Math.max(a, x))
const ease = (x) => 1 - (1 - clamp(x)) ** 3
/** A number between 0 and 1 that looks random and is the same in every frame. */
const noise = (a, b = 0) => {
  const x = Math.sin(a * 127.1 + b * 311.7) * 43758.5453
  return x - Math.floor(x)
}
/** How high a bar of the music is. */
const beat = (i, t) => 0.18 + 0.82 * Math.abs(Math.sin(t * (2.1 + noise(i) * 2.4) + noise(i, 2) * 6)) * (0.45 + 0.55 * noise(i, Math.floor(t * 4)))

/** scene(name, seconds, html, build): build gets the tools to move what is inside, with times counted from its beginning. */
function scene(id, seconds, html, build, center) {
  if (only ? !only.includes(id) : ['tone', 'host', 'shifts', 'smart', 'mix', 'posters', 'look', 'auto', 'back', 'which', 'advice', 'frames', 'checkup', 'steady', 'alarm', 'keys', 'near', 'moment', 'line', 'rehearsal', 'desk', 'pair', 'ring', 'trial', 'crowd', 'codec', 'clean', 'quiz', 'words', 'together', 'find', 'clock'].includes(id)) return // these are only for the news of their release
  const el = h(`<section id="${id}" class="scene ${center ? 'center' : ''}">${center ? '' : `<div class="words"><h1>${T[id].title}</h1><p>${T[id].text}</p></div>`}${html}</section>`)
  document.body.append(el)
  const s = { id, el, start: length, seconds, moves: [], ticks: [] }
  const move = (x, frames, at, dur = 0.7, easing = SMOOTH, more = {}) => {
    for (const [i, e] of (typeof x === 'string' ? [...el.querySelectorAll(x)] : [x].flat()).entries()) {
      const a = e.animate(frames, { delay: (at + i * (more.step ?? 0)) * 1000, duration: dur * 1000, easing, fill: 'both', iterations: more.times ?? 1, direction: more.back ? 'alternate' : 'normal' })
      a.pause()
      s.moves.push(a)
    }
  }
  const enter = (x, at, more = {}) => move(x, [{ opacity: 0, transform: more.from ?? 'translateY(50px)' }, { opacity: 1, transform: 'none' }], at, more.dur ?? 0.7, SMOOTH, more)
  if (!center) {
    enter('h1', 0.15, { from: 'translateX(-60px)' })
    enter('.words p', 0.4, { from: 'translateX(-60px)' })
  }
  move(el, [{ opacity: 1, transform: 'none' }, { opacity: 0, transform: tall ? 'translateY(-90px)' : 'translateX(-120px)' }], seconds - 0.35, 0.35, 'ease-in')
  build?.({ el, move, enter, tick: (f) => s.ticks.push(f), $: (x) => el.querySelector(x), $$: (x) => [...el.querySelectorAll(x)] })
  scenes.push(s)
  length += seconds
}

const art = {
  tunnel: `<rect width="100" height="100" fill="#22384f"/>${[46, 36, 26, 17].map((r, i) => `<path d="M${50 - r} 100V62a${r} ${r} 0 0 1 ${2 * r} 0V100z" fill="${i % 2 ? '#22384f' : '#f2a65a'}" opacity="${0.6 + i * 0.12}"/>`).join('')}`,
  harbor: '<rect width="100" height="100" fill="#ffb26b"/><circle cx="50" cy="56" r="24" fill="#e4572e"/><path d="M0 60h100v40H0z" fill="#174b5c"/><path d="M34 68h32M40 78h20M46 88h8" stroke="#ffd166" stroke-width="4" stroke-linecap="round"/>',
  road: '<rect width="100" height="100" fill="#1b1b3a"/><path d="M50 40L8 100h84z" fill="#33335e"/><path d="M50 48v8M50 64v10M50 82v14" stroke="#ffd166" stroke-width="4"/><circle cx="76" cy="22" r="10" fill="#f4e9d8"/>',
  coffee: '<rect width="100" height="100" fill="#f7a541"/><path d="M26 42h40v22a16 16 0 0 1-16 16h-8a16 16 0 0 1-16-16z" fill="#fff"/><path d="M66 48h5a8 8 0 0 1 0 16h-5" fill="none" stroke="#fff" stroke-width="5"/><path d="M36 34q-5-7 0-14M46 34q-5-7 0-14M56 34q-5-7 0-14" fill="none" stroke="#7a2e1d" stroke-width="4" stroke-linecap="round"/>',
  sunday: '<rect width="100" height="100" fill="#8fd6c4"/><circle cx="50" cy="50" r="34" fill="#0f6e6e"/><circle cx="50" cy="50" r="12" fill="#ffd166"/><circle cx="50" cy="50" r="3" fill="#0f6e6e"/>',
}
const cover = (k, size) => `<svg class="cover" width="${size}" height="${size}" viewBox="0 0 100 100">${art[k]}</svg>`
const tracks = [['harbor', 0], ['tunnel', 1], ['coffee', 2], ['road', 3], ['sunday', 4]].map(([k, i]) => ({ k, title: T.tracks[i][0], artist: T.tracks[i][1] }))
const mark = (w) => `<svg class="mark" width="${w}" viewBox="12 16 40 32"><rect class="box" x="12" y="16" width="40" height="32" rx="6" fill="#e0352b"/><circle class="ring" cx="32" cy="32" r="8.5" fill="none" stroke="#fff" stroke-width="4.8" pathLength="1" stroke-dasharray="1.02" /></svg>`
const mic = (c = '#fff', w = 60) => `<svg width="${w}" height="${w}" viewBox="0 0 24 24" fill="none" stroke="${c}" stroke-width="2" stroke-linecap="round"><rect x="9" y="2" width="6" height="12" rx="3"/><path d="M5 10v1a7 7 0 0 0 14 0v-1M12 18v4"/></svg>`
const bars = (n, w, height, color, gap = 8) => `<div class="bars row" style="gap:${gap}px;height:${height}px;align-items:flex-end">${range(n, () => `<span style="display:block;width:${w}px;height:100%;background:${color};border-radius:${w / 2}px;transform-origin:bottom"></span>`)}</div>`
const dance = (els, power = () => 1) => (t) => els.forEach((e, i) => (e.style.transform = `scaleY(${(0.04 + beat(i, t) * 0.96 * power(t)).toFixed(3)})`))

// ------------------------------------------------------------------ the scenes

const W = tall ? 940 : 1000
const PADS = [['#e4572e', '1'], ['#0f6e6e', '2'], ['#c98a10', '3'], ['#7a4fa3', '4'], ['#2f6fb0', '5'], ['#b8325f', '6'], ['#3f8f4f', '7'], ['#54666a', '8']]
const TICK = '<svg width="46" height="46" viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="4" stroke-linecap="round" stroke-linejoin="round"><path d="M5 13l5 5L20 7"/></svg>'

scene('intro', 6, `<div style="display:grid;place-items:center">${[1, 2, 3].map(() => '<div class="wave" style="position:absolute;width:420px;height:336px;border:10px solid #e0352b;border-radius:64px"></div>').join('')}${mark(330)}<h1 style="font-size:${tall ? 118 : 150}px;margin-top:70px">OpenRegia</h1><p style="font-size:${tall ? 50 : 54}px;margin-top:26px;color:var(--soft)">${T.intro.text}</p></div>`, ({ move, enter, $$ }) => {
  move('.box', [{ transform: 'scale(0)' }, { transform: 'scale(1)' }], 0.1, 0.7, 'cubic-bezier(.3,1.5,.5,1)')
  $$('.box').forEach((e) => (e.style.transformOrigin = '32px 32px'))
  move('.ring', [{ strokeDashoffset: 1.02 }, { strokeDashoffset: 0 }], 0.55, 0.7)
  $$('.wave').forEach((e, i) => { e.style.marginBottom = '330px'; move(e, [{ transform: 'scale(.7)', opacity: 0 }, { opacity: 0.55, offset: 0.2 }, { transform: 'scale(2.6)', opacity: 0 }], 1 + i * 0.55, 2.2, 'ease-out') })
  enter('h1', 0.8)
  enter('p', 1.15)
}, true)

scene('install', 8, `<div class="stage"><div style="width:${tall ? 940 : 1010}px;background:#071a1e;border-radius:26px;padding:34px 44px 50px;box-shadow:0 30px 80px #0008"><div class="row" style="gap:14px;margin-bottom:34px">${['#e0352b', '#ffd166', '#8fd6c4'].map((c) => `<span style="width:22px;height:22px;border-radius:50%;background:${c}"></span>`).join('')}</div><div class="mono" style="white-space:nowrap;font-size:${tall ? 36 : 40}px"><span style="color:#8fd6c4">$</span> <span class="typed"></span><span class="caret" style="background:#fff;display:inline-block;width:20px;height:44px;vertical-align:-8px"></span>${T.install.lines.map((l) => `<div class="line"><span style="color:#8fd6c4">✓</span> ${l}</div>`).join('')}</div><div class="lamp" style="margin-top:36px;font-size:46px">${T.onair}</div></div></div>`, ({ enter, move, tick, $ }) => {
  const text = 'bash openregia.sh install'
  enter('.stage > div', 0.3)
  tick((t) => { $('.typed').textContent = text.slice(0, Math.floor(clamp((t - 0.9) / 1.6) * text.length)); $('.caret').style.opacity = t < 2.7 && (t * 2) % 1 < 0.6 ? 1 : 0 })
  enter('.line', 3, { step: 0.65, from: 'translateX(-20px)', dur: 0.35 })
  move('.lamp', [{ opacity: 0, transform: 'scale(.6)' }, { opacity: 1, transform: 'scale(1)' }], 5.4, 0.5, 'cubic-bezier(.3,1.6,.5,1)')
  move('.lamp', [{ boxShadow: '0 0 0 0 #e0352b00' }, { boxShadow: '0 0 90px 18px #e0352baa' }], 5.7, 0.7, 'ease-in-out', { times: 4, back: true })
})

scene('music', 10, `<div class="stage"><div class="card" style="width:${tall ? 940 : 980}px;padding:20px 34px">${tracks.map((x, i) => `<div class="track row" style="gap:28px;padding:18px 0;${i ? 'border-top:2px solid #d5dedb' : ''}">${cover(x.k, 104)}<div style="flex:1;min-width:0"><div style="font-weight:800;font-size:36px;white-space:nowrap">${x.title}</div><div style="font-size:28px;color:#53686b;white-space:nowrap">${x.artist}</div></div><div class="wav row" style="gap:5px;height:90px;width:300px;flex:none">${range(30, () => '<span style="flex:1;height:100%;background:#0d5c63;border-radius:4px"></span>')}</div></div>`).join('')}</div></div>`, ({ enter, tick, $$ }) => {
  enter('.track', 0.5, { step: 0.28, from: `translate(${tall ? 0 : 500}px, -420px) rotate(14deg)`, dur: 0.8 })
  const waves = $$('.wav').map((w) => [...w.children])
  tick((t) => { const k = ease((t - 4.2) / 1.6)
    waves.forEach((w, j) => { const loud = [0.35, 1, 0.55, 0.8, 0.25][j]
      w.forEach((e, i) => { const edge = i < [4, 0, 2, 0, 5][j] || i > 29 - [2, 4, 0, 3, 1][j]
        const size = (0.35 + 0.65 * noise(i, j)) * (loud + (0.72 - loud) * k)
        e.style.transform = `scaleY(${(edge ? 0.05 * (1 - k) : size).toFixed(3)})`
        e.style.background = edge ? '#e4572e' : '#0d5c63'
      }) }) })
})

scene('autodj', 10, `<div class="stage" style="flex-direction:column;gap:34px"><div class="card" style="width:${tall ? 940 : 1000}px;padding:28px 34px"><div class="row" style="gap:12px;font-size:26px;font-weight:700;color:#53686b">${T.days.map((d) => `<span style="flex:1;text-align:center">${d}</span>`).join('')}</div><div style="position:relative;height:${tall ? 420 : 270}px;margin-top:14px;display:flex;gap:12px">${range(7, () => '<span style="flex:1;background:#dfe7e4;border-radius:12px"></span>')}${[[0, 5, 0, 32, '#e9b1a4', 0], [5, 2, 38, 30, '#f0d48a', 2], [0, 5, 42, 22, '#a9d5cb', 1], [2, 1, 72, 28, '#c9b3d9', 3], [4, 1, 72, 28, '#c9b3d9', 3]].map(([d, n, top, high, c, i]) => `<div class="slot" style="position:absolute;left:calc((100% + 12px) / 7 * ${d});width:calc((100% + 12px) / 7 * ${n} - 12px);top:${top}%;height:${high}%;background:${c};border-radius:12px;padding:12px 18px;font-weight:800;font-size:27px;line-height:1.1;overflow:hidden">${T.autodj.playlists[i]}</div>`).join('')}</div></div><div style="width:${tall ? 940 : 1000}px;display:grid;gap:16px">${tracks.slice(0, 3).map((x, i) => `<div class="next card row" style="gap:26px;padding:16px 24px;border-radius:20px">${cover(x.k, 92)}<div style="flex:1"><div style="font-weight:800;font-size:34px">${x.title}</div><div class="why" style="font-size:28px;color:#0d5c63;font-weight:600">${T.autodj.why[i]}</div></div></div>`).join('')}</div></div>`, ({ enter, move }) => {
  enter('.stage > .card', 0.3)
  move('.slot', [{ opacity: 0, transform: 'scaleY(0)' }, { opacity: 1, transform: 'scaleY(1)' }], 1, 0.6, SMOOTH, { step: 0.3 })
  enter('.next', 3.4, { step: 0.7, from: 'translateY(90px)' })
  move('.why', [{ opacity: 0 }, { opacity: 1 }], 4, 0.6, 'ease', { step: 0.7 })
})

scene('smart', 9, `<div class="stage" style="flex-direction:column;gap:32px"><div style="display:grid;gap:18px;width:${W}px">${T.smart.rules.map((r) => `<div class="rule row" style="gap:18px;font-size:38px;font-weight:700;background:#0a2328;border-radius:20px;padding:26px 34px"><span style="color:#ffd166">${r[0]}</span><span style="color:var(--soft)">${r[1]}</span><span style="background:#1d5d63;border-radius:12px;padding:8px 20px">${r[2]}</span></div>`).join('')}</div><div class="card" style="width:${W}px;padding:30px 36px"><div class="row" style="justify-content:space-between;font-weight:800;font-size:38px"><span>${T.smart.name}</span><span class="count" style="color:#0d5c63;font-variant-numeric:tabular-nums"></span></div>${tracks.slice(1, 4).map((x) => `<div class="in row" style="gap:24px;padding:16px 0;border-top:2px solid #d5dedb;margin-top:12px">${cover(x.k, 84)}<div><div style="font-weight:800;font-size:33px">${x.title}</div><div style="font-size:27px;color:#53686b">${x.artist}</div></div></div>`).join('')}</div></div>`, ({ enter, tick, $ }) => {
  enter('.rule', 0.5, { step: 0.9, from: 'translateX(-90px)' }); enter('.stage > .card', 0.9)
  enter('.in', 3.4, { step: 0.4, from: 'translate(420px,-120px) rotate(8deg)' })
  tick((t) => ($('.count').textContent = `${[312, 128, 47][Math.floor(clamp((t - 0.9) / 0.9, 0, 2))]} ${T.smart.tracks}`))
})

scene('mix', 9, `<div class="stage" style="flex-direction:column;gap:40px">${[tracks[1], tracks[3]].map((x, j) => `<div class="card lane" style="width:${W}px;padding:30px 36px"><div class="row" style="gap:24px;margin-bottom:22px">${cover(x.k, 90)}<div style="flex:1;font-weight:800;font-size:36px">${x.title}</div><b style="font-size:32px;color:#0d5c63">${[122, 124][j]} BPM</b></div><svg class="beats" width="100%" height="150" viewBox="0 0 920 150" preserveAspectRatio="none"></svg></div>`).join('')}<div class="ok chip" style="background:#e0352b;font-size:38px">${T.mix.ok}</div></div>`, ({ enter, move, tick, $$ }) => {
  enter('.lane', 0.3, { step: 0.3 })
  move('.ok', [{ opacity: 0, transform: 'scale(.6)' }, { opacity: 1, transform: 'none' }], 5.2, 0.5, 'cubic-bezier(.3,1.6,.5,1)')
  const svgs = $$('.beats')
  tick((t) => svgs.forEach((e, j) => { const off = j ? 26 * (1 - ease((t - 3.2) / 1.6)) : 0, fade = (x) => (j ? clamp((x - 250) / 380) : 1 - clamp((x - 330) / 420))
    e.innerHTML = range(93, (i) => { const x = i * 10, on = i % 6 === 0, v = (on ? 1 : 0.16 + 0.34 * noise(i, j + 5)) * (0.08 + 0.92 * fade(x)), p = x + off
      return `<rect x="${p}" y="${75 - 72 * v}" width="6" height="${144 * v}" rx="3" fill="${on ? '#e4572e' : j ? '#2c7a78' : '#0d5c63'}"/>` }) + `<rect x="${60 + t * 88}" y="0" width="5" height="150" fill="#14272a"/>` }))
})

const vinyl = (c, label) => `<svg class="vinyl" width="250" height="250" viewBox="0 0 200 200"><circle cx="100" cy="100" r="98" fill="#101b1d"/>${[84, 72, 60, 50].map((r) => `<circle cx="100" cy="100" r="${r}" fill="none" stroke="#2c3d40" stroke-width="2"/>`).join('')}<circle cx="100" cy="100" r="36" fill="${c}"/><path d="M100 70v12" stroke="#fff" stroke-width="6" stroke-linecap="round"/><circle cx="100" cy="100" r="6" fill="#101b1d"/></svg><div style="font-weight:800;font-size:32px;margin-top:22px;text-align:center">${label}</div>`
scene('studio', 10, `<div class="stage" style="flex-direction:column;gap:30px"><div class="live" style="width:${tall ? 940 : 1000}px;border-radius:26px;padding:34px 44px;background:#8f1c16;display:flex;justify-content:space-between;align-items:center"><div style="font:800 52px/1.1 Anybody;font-stretch:125%"><span class="state"></span></div>${bars(14, 16, 80, '#fff', 8)}</div><div class="card row" style="width:${tall ? 940 : 1000}px;padding:44px;justify-content:space-around;gap:30px"><div class="deck">${vinyl('#e4572e', tracks[1].title)}</div><div class="deck">${vinyl('#0f6e6e', tracks[4].title)}</div></div><div class="talk row" style="width:${tall ? 940 : 1000}px;border-radius:26px;background:#e0352b;justify-content:center;gap:26px;padding:34px;font:800 46px/1 Anybody;font-stretch:125%">${mic()}<span>${T.studio.mic}</span></div></div>`, ({ enter, move, tick, $, $$ }) => {
  enter('.live', 0.3); enter('.card', 0.5); enter('.talk', 0.7)
  $$('.vinyl').forEach((e) => (e.style.margin = '0 auto'))
  const b = $$('.bars span')
  tick((t) => { const on = clamp((t - 1.8) / 0.4); $$('.vinyl').forEach((e, i) => (e.style.transform = `rotate(${(i ? Math.max(0, t - 4.6) : Math.min(t, 6)) * 198}deg)`))
    $('.live').style.background = on ? '#c4261d' : '#24474d'; $('.state').textContent = on ? T.studio.live : T.studio.ready; dance(b, () => on)(t)
    const talk = t > 3.4; $('.talk').style.background = talk ? '#e0352b' : '#24474d'; $('.talk').style.boxShadow = talk ? `0 0 ${40 + 50 * beat(3, t)}px #e0352b99` : 'none' })
})

scene('pads', 9, `<div class="stage" style="flex-direction:column;gap:36px"><div style="display:grid;grid-template-columns:repeat(${tall ? 2 : 4},1fr);gap:22px;width:${W}px">${PADS.map(([c, k], i) => `<div class="pad" style="position:relative;overflow:hidden;background:${c};border-radius:24px;height:${tall ? 170 : 210}px;padding:24px 26px;display:flex;flex-direction:column;justify-content:space-between"><div class="fill" style="position:absolute;inset:0;background:#ffffff40;transform-origin:left"></div><div style="font-weight:800;font-size:34px;line-height:1.1;position:relative">${T.pads.names[i]}</div><b style="position:relative;align-self:flex-start;background:#0006;border-radius:10px;padding:8px 16px;font-size:26px">${k}</b></div>`).join('')}</div><div class="card" style="width:${W}px;padding:30px 44px;display:flex;justify-content:center">${bars(tall ? 36 : 40, 14, 120, '#0d5c63', 10)}</div></div>`, ({ enter, tick, $$ }) => {
  enter('.pad', 0.3, { step: 0.07, from: 'scale(.7)', dur: 0.45 })
  enter('.card', 0.9)
  const hits = [[1.9, 2, 1.3], [3.5, 0, 1.6], [5.1, 5, 0.9], [6, 3, 2]] // when, which one, how long
  const pads = $$('.pad'), fills = $$('.fill')
  tick((t) => { fills.forEach((e) => (e.style.transform = 'scaleX(0)')); pads.forEach((e) => (e.style.boxShadow = 'none', e.style.scale = 1))
    let loud = 0.3
    for (const [at, i, d] of hits) if (t >= at && t < at + d) { fills[i].style.transform = `scaleX(${(t - at) / d})`; pads[i].style.boxShadow = '0 0 0 8px #fff, 0 24px 60px #0008'; pads[i].style.scale = 0.95 + 0.05 * ease((t - at) / 0.25); loud = 1 }
    dance($$('.bars span'), () => loud)(t) })
})

scene('tone', 9, `<div class="stage" style="flex-direction:column;gap:44px"><div class="card" style="width:${W}px;padding:50px"><svg class="wave" width="100%" height="${tall ? 380 : 330}" viewBox="0 0 900 300" preserveAspectRatio="none"><path class="hiss" fill="none" stroke="#c9b3a8" stroke-width="3"/><path class="line" fill="none" stroke="#0d5c63" stroke-width="9" stroke-linejoin="round" stroke-linecap="round"/></svg><div class="row" style="gap:24px;margin-top:34px;font-weight:700;font-size:36px"><span class="sw" style="position:relative;width:104px;height:58px;border-radius:99px;flex:none"><i style="position:absolute;top:7px;left:7px;width:44px;height:44px;border-radius:50%;background:#fff"></i></span>${T.tone.clean}</div></div><div style="display:grid;grid-template-columns:repeat(${tall ? 2 : 4},1fr);gap:18px;width:${W}px">${T.tone.names.map((x) => `<span class="chip" style="text-align:center;white-space:nowrap;padding:26px 10px">${x}</span>`).join('')}</div></div>`, ({ enter, tick, $, $$ }) => {
  enter('.stage > .card', 0.3); enter('.chip', 0.8, { step: 0.1 })
  tick((t) => { const clean = ease((t - 2.2) / 0.7), n = Math.floor(clamp((t - 3.6) / 1.2, -1, 3)), body = n < 0 ? 0.55 : [0.7, 0.82, 0.78, 1][n]
    $('.sw').style.background = clean > 0.2 ? '#0d5c63' : '#b7c4c2'; $('.sw i').style.transform = `translateX(${46 * clean}px)`
    $$('.chip').forEach((e, i) => (e.style.background = i === n ? '#e0352b' : '#ffffff14'))
    const say = (x) => Math.max(0, Math.sin(x * 0.012 + t * 2.4)) ** 0.6 * (0.5 + 0.5 * Math.sin(x * 0.031 - t * 3))
    $('.line').setAttribute('d', 'M' + range(151, (i) => `${i ? 'L' : ''}${i * 6} ${150 + (i % 2 ? 1 : -1) * 132 * body * Math.abs(say(i * 6)) * (0.6 + 0.4 * noise(i))} `))
    $('.hiss').setAttribute('d', 'M' + range(301, (i) => `${i ? 'L' : ''}${i * 3} ${150 + (noise(i, Math.floor(t * 15)) - 0.5) * 120 * (1 - clean)} `)) })
})

scene('guests', 12, `<div class="stage" style="gap:${tall ? 60 : 36}px"><div class="phone host" style="width:${tall ? 420 : 400}px;height:${tall ? 860 : 800}px;padding:60px 34px;text-align:center"><div style="font:800 40px/1.1 Anybody;font-stretch:115%">${T.guests.you}</div><div class="face" style="margin:46px auto;width:220px;height:220px;border-radius:50%;background:#0d5c63;display:grid;place-items:center">${mic('#fff', 110)}</div><div class="guestcard" style="border:4px solid #d5dedb;border-radius:24px;padding:24px"><div style="font-weight:800;font-size:34px">${T.guests.name}</div><div class="where" style="font-size:25px;color:#53686b;margin:6px 0 18px;min-height:62px"></div><div class="press" style="border-radius:16px;background:#0d5c63;color:#fff;font-weight:800;font-size:29px;padding:22px 10px">${T.guests.button}</div></div></div><svg class="link" width="${tall ? 100 : 140}" height="200" viewBox="0 0 140 200"><path class="v" fill="none" stroke="#8fd6c4" stroke-width="9" stroke-linecap="round"/></svg><div class="phone guest" style="width:${tall ? 420 : 400}px;height:${tall ? 860 : 800}px;padding:60px 34px;text-align:center"><div style="font:800 40px/1.1 Anybody;font-stretch:115%">${T.guests.name}</div><div class="ask"><div style="margin:70px 0 30px;font-size:33px;line-height:1.3">${T.guests.invited}</div><div class="join" style="border-radius:18px;background:#0d5c63;color:#fff;font-weight:800;font-size:36px;padding:30px 10px">${T.guests.join}</div></div><div class="in" style="position:absolute;left:28px;right:28px;top:190px;border-radius:26px;padding:44px 24px;color:#fff"><div class="msg" style="font:800 44px/1.12 Anybody;font-stretch:115%;min-height:104px"></div><div style="display:flex;justify-content:center;margin-top:36px">${bars(11, 14, 150, '#fff', 9)}</div></div></div></div>`, ({ enter, move, tick, $, $$ }) => {
  enter('.host', 0.3, { from: 'translateY(120px)' }); enter('.guest', 0.6, { from: 'translateY(120px)' })
  move('.join', [{ transform: 'none' }, { transform: 'scale(.93)' }, { transform: 'none' }], 2.6, 0.35)
  move('.ask', [{ opacity: 1 }, { opacity: 0 }], 2.9, 0.25); move('.in', [{ opacity: 0, transform: 'translateY(40px)' }, { opacity: 1, transform: 'none' }], 3.1, 0.5)
  move('.guestcard', [{ opacity: 0 }, { opacity: 1 }], 3.3, 0.5)
  move('.press', [{ transform: 'none' }, { transform: 'scale(.93)' }, { transform: 'none' }], 6.3, 0.35)
  const b = $$('.in .bars span')
  tick((t) => { const air = t > 6.5; $('.where').textContent = air ? T.guests.onair : T.guests.hears; $('.msg').textContent = air ? T.guests.air : T.guests.in
    $('.in').style.background = air ? '#c4261d' : '#10343a'; $('.press').textContent = air ? T.guests.off : T.guests.button; $('.press').style.background = air ? '#c4261d' : '#0d5c63'; $('.guestcard').style.borderColor = air ? '#c4261d' : '#d5dedb'
    dance(b, () => 1)(t); $('.link').style.opacity = clamp((t - 3.2) / 0.5); $('.v').setAttribute('stroke', air ? '#e0352b' : '#8fd6c4')
    $('.v').setAttribute('d', 'M4 100' + range(12, (i) => `L${4 + (i + 1) * 11} ${100 + (i === 11 ? 0 : 70 * Math.sin(i * 1.3 + t * 9) * beat(i, t))}`)) })
})

scene('inbox', 10, `<div class="stage" style="gap:${tall ? 36 : 60}px;${tall ? 'flex-direction:column' : ''}"><div class="phone" style="width:${tall ? 560 : 390}px;height:${tall ? 610 : 780}px;padding:${tall ? 40 : 60}px 34px;text-align:center"><div style="font:800 36px/1.15 Anybody;font-stretch:112%">${T.inbox.ask}</div><div class="rec" style="margin:${tall ? 30 : 60}px auto;width:${tall ? 160 : 190}px;height:${tall ? 160 : 190}px;border-radius:50%;background:#e0352b;display:grid;place-items:center">${mic('#fff', 90)}</div><div style="display:flex;justify-content:center">${bars(15, 10, 70, '#e0352b', 7)}</div><div class="time" style="font:700 44px/1 Archivo;margin-top:24px;font-variant-numeric:tabular-nums"></div></div><div class="card msg" style="width:${tall ? 900 : 560}px;padding:40px 44px"><div class="row" style="gap:22px"><span style="width:76px;height:76px;border-radius:50%;background:#0d5c63;display:grid;place-items:center">${mic('#fff', 40)}</span><div><b style="font-size:38px">Anna</b><div style="font-size:28px;color:#53686b">0:09</div></div></div><div class="said" style="font-size:38px;line-height:1.35;margin:28px 0 32px;font-weight:600">${T.inbox.said.split(' ').map((w) => `<span class="w">${w}</span>`).join(' ')}</div><div class="go" style="border-radius:18px;background:#0d5c63;color:#fff;font-weight:800;font-size:36px;padding:28px;text-align:center"></div></div></div>`, ({ enter, move, tick, $, $$ }) => {
  enter('.phone', 0.3, { from: 'translateY(160px)' })
  enter('.msg', 4, { from: tall ? 'translateY(140px)' : 'translateX(260px)' })
  move('.w', [{ opacity: 0.12 }, { opacity: 1 }], 4.7, 0.2, 'ease', { step: 1.6 / $$('.w').length })
  move('.go', [{ transform: 'none' }, { transform: 'scale(.94)' }, { transform: 'none' }], 7, 0.35)
  const b = $$('.phone .bars span')
  tick((t) => { const on = t > 1 && t < 3.7, air = t > 7.15; $('.time').textContent = `0:0${Math.floor(clamp((t - 1) / 2.7) * 9)}`; dance(b, () => (on ? 1 : 0))(t)
    $('.rec').style.boxShadow = on ? `0 0 0 ${14 + 16 * beat(2, t)}px #e0352b33` : 'none'; $('.go').textContent = air ? T.inbox.air : T.inbox.play; $('.go').style.background = air ? '#c4261d' : '#0d5c63' })
})

scene('video', 12, `<div class="stage" style="flex-direction:column;gap:${tall ? 60 : 44}px"><div class="screen" style="position:relative;width:${tall ? 940 : 1040}px;height:${tall ? 1000 : 585}px;border-radius:30px;overflow:hidden;background:#22384f;box-shadow:0 34px 90px #0009;display:flex;flex-direction:${tall ? 'column' : 'row'};gap:${tall ? 30 : 50}px;padding:${tall ? 50 : 54}px">${cover('tunnel', tall ? 420 : 340)}<div style="flex:1;min-width:0;position:relative"><div style="font:800 ${tall ? 54 : 50}px/1.08 Anybody;font-stretch:120%">${tracks[1].title}</div><div style="font-size:32px;color:#f2c79a;margin-top:10px">${tracks[1].artist}</div><div class="lyrics" style="position:absolute;left:0;right:0;top:${tall ? 165 : 185}px;height:210px;overflow:hidden"><div class="roll">${T.video.lyrics.map((l) => `<div class="verse" style="font-weight:800;font-size:40px;line-height:70px;white-space:nowrap">${l}</div>`).join('')}</div></div></div><div style="position:absolute;left:54px;right:54px;bottom:${tall ? 44 : 34}px">${bars(tall ? 38 : 44, 14, tall ? 110 : 80, '#f2a65a', tall ? 8 : 7.5)}</div></div><div class="row" style="flex-wrap:wrap;gap:18px;justify-content:center;width:${tall ? 940 : 1040}px">${['YouTube', 'Twitch', 'Telegram', 'Instagram', 'Facebook', 'Kick', 'TikTok'].map((x) => `<span class="chip">${x}</span>`).join('')}</div></div>`, ({ enter, move, tick, $, $$ }) => {
  enter('.screen', 0.3, { from: 'scale(.86)' })
  enter('.chip', 1.6, { step: 0.18, from: 'scale(.5)', dur: 0.4 })
  $$('.chip').forEach((e, i) => move(e, [{ background: '#ffffff14' }, { background: '#e0352b' }], 3.4 + i * 0.75, 0.35))
  const b = $$('.bars span'), v = $$('.verse')
  tick((t) => { const at = clamp((t - 1.2) / 2.1, 0, 4.4), n = Math.floor(at), k = n + ease((at - n) * 2.4 - 1.4) * (at - n > 0.58 ? 1 : 0)
    $('.roll').style.transform = `translateY(${70 - k * 70}px)`; v.forEach((e, i) => { e.style.opacity = Math.abs(i - k) < 0.5 ? 1 : 0.38 }); dance(b)(t) })
})

/** Somebody in front of a camera: `talk` moves the mouth. */
const person = (skin, hair, shirt, bg, long) => `<svg class="person" viewBox="0 0 400 440" preserveAspectRatio="xMidYMax slice" style="width:100%;height:100%;background:${bg}">${long ? `<path d="M118 190a82 92 0 0 1 164 0v130H118z" fill="${hair}"/>` : ''}<g class="body"><path d="M60 440c0-84 62-118 140-118s140 34 140 118z" fill="${shirt}"/><path d="M172 270h56v62a28 28 0 0 1-56 0z" fill="${skin}" style="filter:brightness(.9)"/></g><g class="head"><ellipse cx="200" cy="202" rx="68" ry="84" fill="${skin}"/><path d="${long ? 'M130 200c-4-72 34-96 72-96s74 26 68 96c-14-40-40-54-64-56-30 4-60 18-76 56z' : 'M130 184c-6-58 30-84 72-84s76 24 68 84c-10-26-24-36-34-40-32 8-76 6-88 0-8 8-14 22-18 40z'}" fill="${hair}"/><circle cx="174" cy="204" r="7" fill="#14272a"/><circle cx="226" cy="204" r="7" fill="#14272a"/><ellipse class="mouth" cx="200" cy="246" rx="17" ry="11" fill="#7a2320" style="transform-origin:200px 246px"/><path d="M126 206a74 82 0 0 1 148 0" fill="none" stroke="#14272a" stroke-width="11"/><rect x="114" y="188" width="26" height="50" rx="13" fill="#e0352b"/><rect x="260" y="188" width="26" height="50" rx="13" fill="#e0352b"/></g></svg>`
const talks = (el, i, on) => (t) => { const p = on(t) ? Math.abs(Math.sin(t * 11 + i * 2)) * (0.4 + 0.6 * noise(Math.floor(t * 7), i)) : 0.12
  el.querySelector('.mouth').style.transform = `scaleY(${(0.15 + p).toFixed(3)})`
  el.querySelector('.head').style.transform = `translate(${(Math.sin(t * 1.7 + i) * 4).toFixed(2)}px,${(Math.sin(t * 2.3 + i * 3) * 4 - p * 3).toFixed(2)}px)` }

scene('camera', 11, `<div class="stage" style="flex-direction:column;gap:${tall ? 56 : 44}px"><div class="screen" style="position:relative;width:${tall ? 940 : 1040}px;height:${tall ? 900 : 585}px;border-radius:30px;overflow:hidden;background:#f7a541;box-shadow:0 34px 90px #0009"><div class="card0 row" style="position:absolute;inset:0;padding:54px;gap:50px;color:#3a1a0c;${tall ? 'flex-direction:column;justify-content:center;text-align:center' : ''}">${cover('coffee', tall ? 460 : 400)}<div><div style="font:800 58px/1.08 Anybody;font-stretch:120%">${tracks[2].title}</div><div style="font-size:34px;margin-top:14px">${tracks[2].artist}</div></div></div><div class="faces" style="position:absolute;inset:0;display:flex;gap:6px;background:#06171a"><div class="one" style="flex:1;position:relative;overflow:hidden">${person('#e8b08a', '#5a2d1a', '#0d5c63', '#244b52', true)}</div><div class="two" style="flex:1;position:relative;overflow:hidden">${person('#8d5a3b', '#1c1512', '#ffd166', '#3a5a4c')}<span class="tag" style="position:absolute;left:26px;bottom:26px;background:#06171acc;border-radius:10px;padding:12px 20px;font:700 30px/1 Archivo">${T.camera.guest}</span></div></div><span class="lamp" style="position:absolute;right:28px;top:28px">${T.onair}</span></div><div class="row says" style="gap:26px;font:700 38px/1.2 Archivo"><span class="micro" style="display:grid;place-items:center;width:92px;height:92px;border-radius:50%;background:#e0352b">${mic('#fff', 50)}</span><span class="state" style="width:${tall ? 720 : 620}px"></span></div></div>`, ({ enter, move, tick, $, $$ }) => {
  enter('.screen', 0.3, { from: 'scale(.86)' })
  enter('.says', 0.8)
  move('.faces', [{ opacity: 0 }, { opacity: 1 }], 2.2, 0.45, 'ease')
  move('.two', [{ flexGrow: 0.0001 }, { flexGrow: 1 }], 4.4, 0.7)
  enter('.tag', 5, { dur: 0.4 })
  move('.lamp', [{ opacity: 0, transform: 'scale(.6)' }, { opacity: 1, transform: 'none' }], 2.3, 0.4)
  move('.faces .one, .faces .two', [{ opacity: 1 }, { opacity: 0 }], 8.9, 0.5, 'ease')
  tick((t) => { $('.faces').style.visibility = t < 9.4 ? 'visible' : 'hidden'; $('.lamp').style.visibility = t < 9 ? 'visible' : 'hidden'
    $('.micro').style.background = t > 2.2 && t < 8.9 ? '#e0352b' : '#1d5d63'
    $('.state').textContent = t < 2.2 || t > 8.9 ? T.camera.music : T.camera.talk })
  const p = $$('.person'); tick(talks(p[0], 0, (t) => t > 2.2 && (t < 5.6 || t > 7.4))); tick(talks(p[1], 1, (t) => t > 5.6 && t < 7.4))
})

scene('look', 11, `<div class="stage"><div class="screen" style="position:relative;width:${tall ? 940 : 1040}px;height:${tall ? 1020 : 640}px;border-radius:30px;overflow:hidden;background:#22384f;box-shadow:0 34px 90px #0009"><div class="pc p1" style="position:absolute;left:54px;top:54px">${cover('harbor', 300)}</div><div class="pc p2" style="position:absolute;left:${tall ? 54 : 400}px;top:${tall ? 390 : 70}px;font:800 ${tall ? 46 : 54}px/1.08 Anybody;font-stretch:120%;width:${tall ? 500 : 560}px">${tracks[0].title}<div style="font:500 32px/1.4 Archivo;color:#ffb26b;margin-top:10px">${tracks[0].artist}</div></div><div class="pc p3" style="position:absolute;left:54px;bottom:44px">${bars(tall ? 30 : 34, 14, 110, '#ffb26b', 12)}</div><div class="box" style="position:absolute;border:4px solid #fff;border-radius:16px"><span style="position:absolute;right:-16px;bottom:-16px;width:30px;height:30px;border-radius:50%;background:#fff"></span></div><div class="comment" style="position:absolute;left:54px;right:${tall ? 54 : 430}px;bottom:${tall ? 196 : 184}px;background:#fff;color:#14272a;border-radius:24px;padding:30px 36px"><div class="row" style="gap:18px;font-weight:800;font-size:32px"><span style="background:#e0352b;color:#fff;border-radius:10px;padding:8px 16px;font-size:24px">Twitch</span>Anna</div><div style="font-size:${tall ? 44 : 36}px;line-height:1.25;margin-top:14px;font-weight:600">${T.look.comment}</div></div><svg class="hand" width="70" height="70" viewBox="0 0 24 24" style="position:absolute;left:0;top:0;filter:drop-shadow(0 6px 10px #0008)"><path d="M5 3l14 8.5-6.3 1.4L9.6 19z" fill="#fff" stroke="#14272a" stroke-width="1.4" stroke-linejoin="round"/></svg></div></div>`, ({ enter, move, tick, $, $$ }) => {
  enter('.screen', 0.3, { from: 'scale(.86)' })
  const W = tall ? 940 : 1040, a = tall ? [586, 54] : [686, 54], c = tall ? [-0, -330] : [-346, 0]
  tick((t) => { const k = ease((t - 1.5) / 1.1), j = ease((t - 3.4) / 1.1), z = ease((t - 5) / 0.7), x = 54 + (a[0] - 54) * k
    $('.p1').style.transform = `translate(${x - 54}px,0) scale(${1 + (tall ? 0.04 : 0.12) * z})`; $('.p1').style.transformOrigin = '100% 0'
    $('.p2').style.transform = `translate(${c[0] * j}px,${c[1] * j}px)`
    const first = t < 3 || (t > 4.6 && t < 6), b = $('.box'), s = 300 * (1 + (tall ? 0.04 : 0.12) * z), r = first ? [x - 12 - (s - 300), 42, s + 24, s + 24] : [(tall ? 54 : 400) + c[0] * j - 16, (tall ? 390 : 70) + c[1] * j - 14, tall ? 520 : 600, 200]
    b.style.cssText += `;left:${r[0]}px;top:${r[1]}px;width:${r[2]}px;height:${r[3]}px;opacity:${t > 1 && t < 6.1 ? 1 : 0}`
    const corner = t > 4.6, hx = corner ? r[0] + 10 : r[0] + r[2] * 0.55, hy = corner ? r[1] + r[3] - 30 : r[1] + r[3] * 0.6
    $('.hand').style.transform = `translate(${hx}px,${hy}px)`; $('.hand').style.opacity = t > 0.9 && t < 6.2 ? 1 : 0 })
  $('.box span').style.cssText += ';right:auto;left:-16px'
  move('.comment', [{ opacity: 0, transform: 'translateY(300px)' }, { opacity: 1, transform: 'none' }], 6.7, 0.7)
  tick(dance($$('.bars span')))
})

scene('vote', 10, `<div class="stage"><div class="card" style="width:${W}px;padding:40px 44px"><div class="row" style="justify-content:space-between;font-weight:800;font-size:36px;margin-bottom:26px"><span>${T.vote.head}</span><span class="left" style="color:#c4261d;font-variant-numeric:tabular-nums"></span></div>${[0, 3, 4].map((n) => tracks[n]).map((x, i) => `<div class="pick row" style="position:relative;overflow:hidden;gap:28px;padding:22px;border-radius:22px;border:4px solid #d5dedb;margin-top:${i ? 20 : 0}px"><div class="fill" style="position:absolute;inset:0;background:#bfe0d8;transform-origin:left"></div><div style="position:relative">${cover(x.k, 120)}</div><div style="flex:1;position:relative"><div style="font-weight:800;font-size:40px">${x.title}</div><div style="font-size:30px;color:#53686b">${x.artist}</div></div><b class="n" style="position:relative;font:800 56px/1 Anybody;font-variant-numeric:tabular-nums"></b></div>`).join('')}</div></div>`, ({ enter, tick, $, $$ }) => {
  enter('.stage > .card', 0.3); enter('.pick', 0.7, { step: 0.18 })
  const end = [17, 42, 26]
  tick((t) => { const k = end.map((n, i) => Math.round(n * ease((t - 1.6 - i * 0.2) / 5.2))), sum = Math.max(1, k[0] + k[1] + k[2]), won = t > 7.2
    $('.left').textContent = won ? T.vote.won : `0:${String(Math.max(0, Math.ceil(12 - (t - 1) * 1.9))).padStart(2, '0')}`
    $$('.pick').forEach((e, i) => { e.querySelector('.n').textContent = k[i]; e.querySelector('.fill').style.transform = `scaleX(${k[i] / sum})`; e.style.borderColor = won && i === 1 ? '#e0352b' : '#d5dedb'; e.style.opacity = won && i !== 1 ? 0.45 : 1; e.style.scale = won && i === 1 ? 1 + 0.02 * ease((t - 7.2) / 0.4) : 1 }) })
})

scene('calls', 10, `<div class="stage"><div class="card" style="width:${tall ? 900 : 880}px;padding:44px;background:#dce8e4"><div class="bub row" style="justify-content:flex-end"><span class="cmd mono" style="background:#0d5c63;color:#fff;border-radius:28px 28px 6px 28px;padding:16px 34px;font-size:46px">/play</span></div><div class="ans" style="margin-top:34px;background:#fff;border-radius:28px 28px 28px 6px;padding:34px;display:flex;gap:30px;align-items:center;max-width:760px">${cover('harbor', 130)}<div><div style="font-weight:800;font-size:38px">${T.calls.playing}</div><div style="font-size:32px;color:#53686b;margin-top:6px">${tracks[0].artist} – ${tracks[0].title}</div></div></div><div class="call" style="margin-top:44px;background:#10343a;border-radius:28px;padding:40px;color:#fff"><div class="row" style="justify-content:space-between"><div style="font:800 40px/1.1 Anybody;font-stretch:120%">${T.calls.chat}</div>${bars(9, 14, 60, '#8fd6c4', 8)}</div><div class="row" style="margin-top:36px;gap:22px">${['#e4572e', '#ffd166', '#8fd6c4', '#c9b3d9', '#f2a65a', '#7fb7d6'].map((c, i) => `<span class="who" style="width:104px;height:104px;border-radius:50%;background:${c};display:grid;place-items:center;font:800 40px/1 Anybody;color:#10343a">${'MLSNAR'[i]}</span>`).join('')}</div></div></div></div>`, ({ enter, tick, $$ }) => {
  enter('.stage > .card', 0.3); enter('.cmd', 1.2, { from: 'scale(.4)', dur: 0.35 }); enter('.ans', 2.1, { from: 'translateX(-60px)' }); enter('.call', 3.1)
  enter('.who', 3.6, { step: 0.3, from: 'scale(0)', dur: 0.4 }); tick(dance($$('.bars span')))
})

scene('remote', 11, `<div class="stage"><div class="phone" style="width:${tall ? 640 : 520}px;height:${tall ? 1080 : 850}px;background:#cfe0dc;padding:${tall ? 40 : 28}px 26px;display:flex;flex-direction:column;justify-content:flex-end;gap:20px;font-size:${tall ? 34 : 29}px"><div class="m1" style="background:#fff;border-radius:26px;padding:26px 28px;line-height:1.5"><b>Demo Radio</b><br><span style="display:inline-block;width:.6em;height:.6em;border-radius:50%;background:#e0352b;margin-right:.4em"></span>${T.remote.onair}<br><span class="song"></span><br>${T.remote.listeners}: <b class="many"></b></div><div class="keys" style="display:grid;grid-template-columns:1fr 1fr;gap:12px">${T.remote.keys.map((x, i) => `<div class="key k${i}" style="background:#0d5c63;color:#fff;border-radius:18px;padding:${tall ? 26 : 21}px 10px;text-align:center;font-weight:700">${x}</div>`).join('')}</div><div class="m2 row" style="align-self:flex-end;background:#0d5c63;border-radius:26px;padding:20px 26px;gap:20px">${mic('#fff', 50)}${bars(16, 8, 54, '#fff', 7)}<b style="color:#fff">0:12</b></div><div class="m3" style="align-self:flex-start;background:#fff;border-radius:26px;padding:22px 28px;font-weight:700">${T.remote.after}</div></div></div>`, ({ enter, move, tick, $, $$ }) => {
  enter('.phone', 0.3, { from: 'translateY(300px)' })
  enter('.m1', 0.9); enter('.keys', 1.2)
  move('.k0', [{ transform: 'scale(1)', background: '#0d5c63' }, { transform: 'scale(.92)', background: '#e4572e' }], 2.6, 0.18, 'ease', { times: 2, back: true })
  tick((t) => { $('.song').textContent = `${tracks[t < 3 ? 0 : 3].title}`; $('.many').textContent = Math.round(48 + 9 * ease((t - 1.4) / 6)) })
  for (const [x, at] of [['.m2', 5], ['.m3', 7]]) { move(x, [{ marginBottom: tall ? '-126px' : '-114px', opacity: 0 }, { marginBottom: '0px', opacity: 1 }], at, 0.5) }
  tick(dance($$('.m2 .bars span'), (t) => (t > 5 ? 1 : 0)))
})

scene('auto', 9, `<div class="stage" style="flex-direction:column;gap:0">${T.auto.steps.map((x, i) => `${i ? '<div style="width:10px;height:64px;background:#1d5d63;position:relative;overflow:hidden"><span class="run" style="position:absolute;inset:0;background:#8fd6c4;transform-origin:top"></span></div>' : ''}<div class="step card row" style="width:${tall ? 900 : 860}px;gap:30px;padding:32px 40px"><span class="dot" style="flex:none;width:84px;height:84px;border-radius:50%;display:grid;place-items:center">${TICK}</span><div><div style="font-size:28px;color:#53686b;font-weight:700">${i ? T.auto.then : T.auto.when}</div><div style="font-size:40px;font-weight:800;line-height:1.15">${x}</div></div></div>`).join('')}</div>`, ({ enter, move, tick, $$ }) => {
  enter('.step', 0.3, { step: 0.2 })
  move('.run', [{ transform: 'scaleY(0)' }, { transform: 'scaleY(1)' }], 3, 0.4, 'linear', { step: 1.3 })
  const d = $$('.dot')
  tick((t) => d.forEach((e, i) => { const on = t > 2.3 + i * 1.3; e.style.background = on ? (i ? '#0f7a55' : '#e0352b') : '#c3cfcc'; e.style.scale = on ? 1 + 0.25 * Math.max(0, 1 - (t - 2.3 - i * 1.3) / 0.4) : 1 }))
})

scene('themes', 12, `<div class="stage"><div class="themes" style="position:relative;width:${tall ? 940 : 1040}px;height:${tall ? 900 : 660}px;border-radius:26px;box-shadow:0 34px 90px #0009">${['classic', 'dial', 'poster', 'cassette', 'sky', 'sleeve'].map((k) => `<div class="look" style="position:absolute;inset:0;border-radius:26px;background:url(looks/${q.get('lang') ?? 'en'}-${k}.jpg) top center/cover"></div>`).join('')}</div></div>`, ({ enter, move, $$ }) => {
  enter('.themes', 0.3)
  $$('.look').forEach((e, i) => { if (i) move(e, [{ transform: 'translate(70px, 60px) scale(.8) rotate(5deg)', opacity: 0 }, { transform: 'none', opacity: 1 }], 1.5 + (i - 1) * 1.55, 0.7) })
})

scene('alarm', 9, `<div class="stage"><div class="phone" style="width:${tall ? 600 : 420}px;height:${tall ? 1000 : 830}px;color:#fff;text-align:center;background:#0a1a30"><div class="sky" style="position:absolute;inset:0;background:linear-gradient(#f7a541,#e4572e 70%)"></div><div class="sun" style="position:absolute;left:50%;bottom:-60px;width:300px;height:300px;margin-left:-150px;border-radius:50%;background:#ffd166"></div><div style="position:relative;padding:90px 26px 0"><div class="hour" style="font:800 ${tall ? 150 : 116}px/1 Anybody;font-stretch:110%;font-variant-numeric:tabular-nums"></div><div class="gone"><div class="note" style="background:#ffffffee;color:#14272a;border-radius:28px;padding:26px 28px;margin-top:60px;text-align:left"><div class="row" style="gap:18px">${mark(64)}<b style="font-size:32px">Demo Radio</b></div><div style="font-size:31px;line-height:1.3;margin-top:12px">${T.alarm.wake}</div></div></div><div class="playing" style="margin-top:-150px"><div style="font-weight:800;font-size:38px">${tracks[2].title}</div><div style="display:flex;justify-content:center;margin-top:34px">${bars(tall ? 24 : 18, 12, 150, '#fff', 8)}</div></div></div></div></div>`, ({ enter, move, tick, $, $$ }) => {
  enter('.phone', 0.3, { from: 'translateY(300px)' })
  move('.sky', [{ opacity: 0 }, { opacity: 1 }], 2, 3.6, 'ease'); move('.sun', [{ transform: 'translateY(300px)' }, { transform: 'translateY(-60px)' }], 2.4, 4.6, 'ease-out')
  enter('.note', 2.3, { from: 'translateY(-160px) scale(.9)' })
  move('.gone', [{ transform: 'none', opacity: 1 }, { transform: 'scale(.93)', opacity: 1, offset: 0.4 }, { transform: 'scale(1.1)', opacity: 0 }], 4.6, 0.5, 'ease')
  move('.playing', [{ opacity: 0, transform: 'translateY(60px)' }, { opacity: 1, transform: 'none' }], 5.1, 0.6)
  tick((t) => ($('.hour').textContent = t < 1.9 ? '6:59' : '7:00')); tick(dance($$('.bars span'), (t) => (t > 5.1 ? 1 : 0)))
})

scene('shows', 10, `<div class="stage"><div class="phone" style="width:${tall ? 560 : 440}px;height:${tall ? 1060 : 850}px"><div style="background:#e4572e;color:#1a1210;padding:${tall ? '130px 40px 44px' : '110px 34px 34px'}">${cover('coffee', tall ? 280 : 190)}<div style="font:800 ${tall ? 56 : 46}px/1.06 Anybody;font-stretch:115%;margin-top:26px">${T.shows.name}</div><div style="font-size:30px;margin-top:12px">${T.shows.when}</div><div class="bell" style="display:inline-block;border:5px solid #1a1210;border-radius:99px;font-weight:800;font-size:${tall ? 32 : 28}px;padding:18px 28px;margin-top:26px">${T.shows.tell}</div></div><div style="padding:30px 34px">${T.shows.past.map((x) => `<div class="old row" style="gap:20px;padding:12px 0;font-size:${tall ? 30 : 27}px;font-weight:700;white-space:nowrap"><svg width="54" height="54" viewBox="0 0 54 54"><circle cx="27" cy="27" r="27" fill="#0d5c63"/><path d="M21 16l18 11-18 11z" fill="#fff"/></svg>${x}</div>`).join('')}</div><div class="note row" style="position:absolute;left:18px;right:18px;top:22px;background:#fff;border-radius:28px;padding:22px;gap:18px;box-shadow:0 18px 50px #0006">${cover('coffee', 76)}<div><div style="font-weight:800;font-size:28px">${T.shows.now}</div><div style="font-size:26px;color:#53686b">${T.shows.name}</div></div></div></div></div>`, ({ enter, move }) => {
  enter('.phone', 0.3, { from: 'translateY(140px)' }); enter('.old', 1, { step: 0.2 })
  move('.bell', [{ transform: 'none' }, { transform: 'scale(.93)', background: '#1a1210', color: '#e4572e', offset: 0.4 }, { transform: 'none', background: '#1a1210', color: '#fff' }], 2.6, 0.5)
  move('.note', [{ opacity: 0, transform: 'translateY(-180px)' }, { opacity: 1, transform: 'none' }], 4.6, 0.7, 'cubic-bezier(.3,1.4,.5,1)')
})

scene('shifts', 9, `<div class="stage"><div class="card" style="width:${W}px;padding:36px 44px">${T.shifts.days.map((x, i) => `<div class="turn row" style="gap:26px;padding:28px 0;${i ? 'border-top:2px solid #d5dedb' : ''}"><div style="flex:1"><div style="font-weight:800;font-size:38px">${x}</div><div class="who" style="font-size:31px;color:#53686b;margin-top:6px">${['Maya', 'Maya', 'Leo'][i]}</div></div>${i === 1 ? `<div class="btn" style="border-radius:16px;font-weight:800;font-size:32px;padding:22px 30px;white-space:nowrap"></div>` : ''}</div>`).join('')}<div class="bell row" style="gap:24px;background:#10343a;color:#fff;border-radius:22px;padding:28px 32px;margin-top:20px;font-size:33px;font-weight:700">${mic('#8fd6c4', 48)}<span>${T.shifts.remind}</span></div></div></div>`, ({ enter, move, tick, $, $$ }) => {
  enter('.stage > .card', 0.3); enter('.turn', 0.6, { step: 0.18 }); enter('.bell', 6.2, { from: 'translateY(80px)' })
  move('.btn', [{ transform: 'none' }, { transform: 'scale(.92)' }, { transform: 'none' }], 2.4, 0.3); move('.btn', [{ transform: 'none' }, { transform: 'scale(.92)' }, { transform: 'none' }], 4.5, 0.3)
  tick((t) => { const st = t < 2.6 ? 0 : t < 4.7 ? 1 : 2, b = $('.btn'); b.textContent = [T.shifts.cannot, T.shifts.take, T.shifts.done][st]; b.style.background = ['#dfe7e4', '#0d5c63', '#0f7a55'][st]; b.style.color = st ? '#fff' : '#14272a'
    const w = $$('.who')[1]; w.textContent = [`Maya`, T.shifts.asks, T.shifts.for][st]; w.style.color = st ? '#0d5c63' : '#53686b'; w.style.fontWeight = st ? 700 : 400 })
})

const poster = (w, hgt) => `<div class="poster" style="width:${w}px;height:${hgt}px;border-radius:26px;overflow:hidden;background:#e4572e;box-shadow:0 34px 90px #0008;padding:${w * 0.08}px;display:flex;flex-direction:column;position:relative"><div class="row" style="gap:18px;font-weight:800;font-size:${w * 0.05}px">${mark(w * 0.11)}Demo Radio</div><div style="font:800 ${w * Math.min(0.135, 1.02 / Math.max(...T.shows.name.split(' ').map((x) => x.length)))}px/1.02 Anybody;font-stretch:122%;margin-top:${hgt * 0.07}px">${T.shows.name}</div><div style="font:700 ${w * 0.064}px/1.3 Archivo;margin-top:${hgt * 0.035}px">${T.posters.when}</div><div style="flex:1"></div><div style="align-self:flex-end;margin:0 -${w * 0.08}px -${w * 0.08}px 0">${cover('coffee', w * 0.44)}</div></div>`
scene('posters', 9, `<div class="stage" style="gap:${tall ? 50 : 60}px;${tall ? 'flex-direction:column' : ''}">${poster(tall ? 620 : 520, tall ? 700 : 660)}<div style="display:flex;flex-direction:${tall ? 'row' : 'column'};flex-wrap:wrap;gap:22px;justify-content:center;width:${tall ? 900 : 380}px">${['Telegram', 'Discord', 'Mastodon', 'Bluesky', 'Slack', 'Email'].map((x) => `<span class="chip" style="text-align:center">${x}</span>`).join('')}</div></div>`, ({ enter, move, $$ }) => {
  enter('.poster', 0.4, { from: 'translateY(120px) rotate(-6deg)', dur: 0.8 })
  enter('.chip', 1.8, { step: 0.2, from: 'scale(.5)', dur: 0.4 })
  $$('.chip').forEach((e, i) => move(e, [{ background: '#ffffff14' }, { background: '#e0352b' }], 3.4 + i * 0.5, 0.35))
})

scene('clips', 11, `<div class="stage" style="gap:${tall ? 40 : 56}px">${tall ? '' : `<div class="card said" style="width:500px;padding:40px 44px;font-size:33px;line-height:1.6">${T.clips.said.map((x, i) => `<span class="s${i}" style="border-radius:10px;padding:4px 8px;-webkit-box-decoration-break:clone">${x}</span> `).join('')}</div>`}<div class="phone" style="width:${tall ? 620 : 450}px;height:${tall ? 1080 : 850}px;background:#e4572e;color:#14272a;padding:${tall ? 80 : 60}px 40px;display:flex;flex-direction:column"><div class="row" style="gap:20px;font:800 ${tall ? 34 : 27}px/1.15 Anybody;font-stretch:115%">${mark(tall ? 84 : 66)}${T.shows.name}</div><div class="words2" style="flex:1;display:grid;align-content:center;text-align:center;font:800 ${Math.min(tall ? 84 : 62, Math.floor((tall ? 540 : 370) / 0.82 / Math.max(...T.clips.words.map((x) => x.trim().length))))}px/1.12 Anybody;font-stretch:120%"></div><div style="display:flex;justify-content:center">${bars(16, tall ? 18 : 13, tall ? 150 : 110, '#14272a', tall ? 11 : 8)}</div></div></div>`, ({ enter, move, tick, $, $$ }) => {
  enter('.said', 0.4); enter('.phone', 1.6, { from: 'translateX(300px)' })
  if ($('.said')) move('.s1', [{ background: '#ffffff00' }, { background: '#8fd6c4' }], 1.1, 0.5)
  const w = T.clips.words, start = 2.4, each = 0.42
  tick((t) => { const n = clamp(Math.floor((t - start) / each), 0, w.length - 1), from = Math.floor(n / 4) * 4
    $('.words2').innerHTML = `<div>${w.slice(from, from + 4).map((x, i) => `<span style="opacity:${from + i === n ? 1 : 0.5}">${x}</span>`).join(' ')}</div>` })
  tick(dance($$('.bars span'), (t) => clamp((t - start) * 3)))
})

scene('voice', 12, `<div class="stage" style="flex-direction:column;gap:44px"><div class="card" style="width:${tall ? 940 : 1000}px;padding:50px 54px"><div style="display:flex;justify-content:center">${bars(34, 14, 170, '#0d5c63', 11)}</div><div class="say" style="font:800 ${tall ? 54 : 50}px/1.3 Anybody;font-stretch:110%;margin-top:40px;text-wrap:balance;text-align:center">${T.voice.say.split(' ').map((w) => `<span class="w">${w}</span>`).join(' ')}</div></div><div class="day" style="width:${tall ? 940 : 1000}px;background:#0a2328;border-radius:26px;padding:36px 44px"><div style="font-weight:700;font-size:32px;color:var(--soft)">${T.voice.day}</div><div style="position:relative;height:74px;margin-top:22px;background:#1d5d63;border-radius:14px">${range(8, (i) => `<span class="spot" style="position:absolute;top:0;bottom:0;width:30px;border-radius:9px;left:${5 + i * 12.3}%;background:${['#ffd166', '#e4572e', '#8fd6c4'][i % 3]}"></span>`)}</div><div class="row" style="gap:44px;margin-top:26px;font-size:30px;font-weight:700">${T.voice.sponsors.map((x, i) => `<span class="row" style="gap:14px"><i style="width:26px;height:26px;border-radius:8px;background:${['#ffd166', '#e4572e', '#8fd6c4'][i]}"></i>${x}</span>`).join('')}</div></div></div>`, ({ enter, move, tick, $$ }) => {
  enter('.stage > .card', 0.3); enter('.day', 1.8 + T.voice.seconds)
  const n = $$('.w').length
  move('.w', [{ opacity: 0.18 }, { opacity: 1 }], 1.2, 0.25, 'ease', { step: (T.voice.seconds - 0.2) / n })
  move('.spot', [{ transform: 'translateY(-110px)', opacity: 0 }, { transform: 'none', opacity: 1 }], 2.4 + T.voice.seconds, 0.5, 'cubic-bezier(.3,1.5,.5,1)', { step: 0.16 })
  tick(dance($$('.bars span'), (t) => (t > 1.2 && t < 1.2 + T.voice.seconds ? 1 : 0.22)))
})

scene('host', 9, `<div class="stage" style="flex-direction:column;gap:40px"><div class="card" style="width:${W}px;padding:44px 50px"><div style="display:flex;justify-content:center">${bars(34, 14, 130, '#0d5c63', 11)}</div><div style="font:800 ${tall ? 46 : 44}px/1.3 Anybody;font-stretch:110%;margin-top:34px;text-align:center;text-wrap:balance">${T.host.say.split(' ').map((w) => `<span class="w">${w}</span>`).join(' ')}</div></div><div class="news" style="width:${W}px;background:#0a2328;border-radius:26px;padding:36px 44px"><div style="font-weight:800;font-size:34px;color:#ffd166">${T.host.news}</div>${T.host.lines.map((x) => `<div class="hl" style="font-size:34px;font-weight:600;border-top:2px solid #1d5d63;margin-top:20px;padding-top:20px">${x}</div>`).join('')}</div></div>`, ({ enter, move, tick, $$ }) => {
  enter('.stage > .card', 0.3); enter('.news', 4.2); enter('.hl', 4.7, { step: 0.5, from: 'translateX(-40px)' })
  move('.w', [{ opacity: 0.18 }, { opacity: 1 }], 0.9, 0.22, 'ease', { step: 3 / $$('.w').length })
  tick(dance($$('.bars span'), (t) => (t > 0.9 ? 1 : 0.2)))
})

const curve = [22, 18, 14, 16, 30, 44, 40, 52, 66, 58, 74, 92, 84]
scene('stats', 10, `<div class="stage"><div class="card" style="width:${tall ? 940 : 1020}px;padding:44px 50px"><div class="row" style="gap:60px;align-items:baseline"><div><div class="n1" style="font:800 96px/1 Anybody;font-stretch:120%"></div><div style="font-size:30px;color:#53686b;margin-top:8px">${T.stats.people}</div></div><div><div class="n2" style="font:800 96px/1 Anybody;font-stretch:120%"></div><div style="font-size:30px;color:#53686b;margin-top:8px">${T.stats.hours}</div></div></div><svg style="margin-top:34px" width="100%" height="${tall ? 360 : 260}" viewBox="0 0 920 260" preserveAspectRatio="none"><path class="area" d="M0 260${curve.map((v, i) => `L${(i * 920) / 12} ${255 - v * 2.6}`).join('')}L920 260z" fill="#0d5c63" opacity=".16"/><path class="trend" d="M${curve.map((v, i) => `${(i * 920) / 12} ${255 - v * 2.6}`).join('L')}" fill="none" stroke="#0d5c63" stroke-width="8" stroke-linejoin="round" stroke-linecap="round" pathLength="1" stroke-dasharray="1"/></svg><div style="display:grid;gap:18px;margin-top:38px">${[[T.stats.page, 100, '#0d5c63'], ['Telegram', 64, '#2a87b8'], ['YouTube', 41, '#e0352b'], ['Twitch', 23, '#7a55c7']].map(([l, w, c]) => `<div class="row" style="gap:20px;font-size:30px;font-weight:700"><span style="width:240px;white-space:nowrap">${l}</span><span style="flex:1"><i class="bar" style="display:block;height:36px;width:${w}%;border-radius:0 10px 10px 0;background:${c};transform-origin:left"></i></span></div>`).join('')}</div></div></div>`, ({ enter, move, tick, $ }) => {
  enter('.stage > .card', 0.3)
  move('.trend', [{ strokeDashoffset: 1 }, { strokeDashoffset: 0 }], 1, 2.2, 'ease-in-out'); move('.area', [{ opacity: 0 }, { opacity: 0.16 }], 2.6, 0.8)
  move('.bar', [{ transform: 'scaleX(0)' }, { transform: 'scaleX(1)' }], 3.4, 0.9, SMOOTH, { step: 0.25 })
  const f = new Intl.NumberFormat(q.get('lang') ?? 'en')
  tick((t) => { const k = ease((t - 0.8) / 2.6); $('.n1').textContent = f.format(Math.round(1284 * k)); $('.n2').textContent = f.format(Math.round(3917 * k)) })
})

scene('sound', 10, `<div class="stage" style="flex-direction:column;gap:${tall ? 50 : 40}px">${T.sound.steps.map((x, i) => `<div class="step row card" style="width:${tall ? 900 : 940}px;padding:34px 40px;gap:36px;${i === 1 ? 'background:#e0352b;color:#fff' : ''}"><div style="width:240px;display:flex;justify-content:center">${i === 1 ? mark(130).replace('#e0352b', '#a71f17') : bars(12, 11, 90, i ? '#e4572e' : '#0d5c63', 7)}</div><div style="flex:1"><div style="font:800 42px/1.15 Anybody;font-stretch:115%">${x[0]}</div><div style="font-size:31px;margin-top:8px;opacity:.8">${x[1]}</div></div></div>`).join('')}</div>`, ({ enter, tick, $$ }) => {
  enter('.step', 0.5, { step: 1.1, from: 'translateY(-70px)' })
  const all = $$('.bars').map((x) => [...x.children]); tick((t) => all.forEach((x) => dance(x)(t)))
})

const server = (name, cls) => `<div class="srv ${cls}" style="width:${tall ? 420 : 400}px;border-radius:30px;padding:40px;background:#0a2328;border:6px solid #2c7a78"><div style="font:800 38px/1.1 Anybody;font-stretch:115%">${name}</div>${range(3, () => '<div class="row" style="gap:16px;margin-top:24px;background:#1d5d63;border-radius:14px;height:74px;padding:0 22px"><i class="led" style="width:22px;height:22px;border-radius:50%"></i><span style="flex:1;height:10px;border-radius:5px;background:#0a2328"></span></div>')}<div class="lamp" style="margin-top:30px">${T.onair}</div></div>`
scene('standby', 10, `<div class="stage" style="gap:80px">${server(T.standby.first, 'one')}<svg class="copy" width="70" height="60" viewBox="0 0 70 60" style="margin:0 -20px"><path d="M4 30h56M42 10l20 20-20 20" fill="none" stroke="#8fd6c4" stroke-width="9" stroke-linecap="round" stroke-linejoin="round"/></svg>${server(T.standby.second, 'two')}</div>`, ({ enter, tick, $, $$ }) => {
  enter('.one', 0.3); enter('.copy', 0.8); enter('.two', 0.6)
  tick((t) => { const down = t > 4, up = t > 5.6
    $$('.one .led').forEach((e, i) => (e.style.background = down ? '#4a2622' : noise(i, Math.floor(t * 6)) > 0.35 ? '#8fd6c4' : '#2c7a78')); $$('.two .led').forEach((e, i) => (e.style.background = noise(i + 9, Math.floor(t * (up ? 6 : 2))) > 0.35 ? '#8fd6c4' : '#2c7a78'))
    $('.one').style.opacity = down ? 0.45 : 1; $('.one').style.borderColor = down ? '#6b3a35' : '#2c7a78'; $('.one').style.transform = down && t < 4.5 ? `translateX(${Math.sin(t * 60) * 7}px)` : $('.one').style.transform = 'none'
    $('.one .lamp').style.opacity = down ? 0 : 1; $('.two .lamp').style.opacity = up ? 1 : 0.12; $('.two').style.borderColor = up ? '#e0352b' : '#2c7a78'; $('.two').style.boxShadow = up ? `0 0 ${60 + 30 * Math.sin(t * 5)}px #e0352b77` : 'none'
    $('.copy').style.translate = `${Math.sin(t * 5) * 8}px`; $('.copy').style.visibility = down ? 'hidden' : 'visible' })
})

scene('checkup', 10, `<div class="stage"><div class="card" style="width:${tall ? 940 : 980}px;padding:44px 50px"><div style="font:800 46px/1.1 Anybody;font-stretch:120%;margin-bottom:26px">${T.checkup.head}</div>${T.checkup.lines.map((x, i) => `<div class="ck row" style="gap:26px;padding:21px 0;border-top:2px solid #d5dedb;font-size:35px;font-weight:600"><svg width="50" height="50" viewBox="0 0 24 24"><circle cx="12" cy="12" r="11" fill="${i === 3 ? '#e4572e' : '#0f7a5a'}"/><path d="${i === 3 ? 'M12 6v7M12 16.6v.6' : 'M7 12.5l3.4 3.4L17 9'}" fill="none" stroke="#fff" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/></svg>${x}</div>`).join('')}<div class="up row" style="margin-top:30px;gap:26px;background:#0d5c63;color:#fff;border-radius:20px;padding:26px 32px;font-weight:800;font-size:36px;justify-content:space-between"><span class="upt"></span><span style="width:220px;height:16px;border-radius:8px;background:#ffffff33;overflow:hidden"><i class="bar" style="display:block;height:100%;background:#8fd6c4;transform-origin:left"></i></span></div></div></div>`, ({ enter, move, tick, $ }) => {
  enter('.stage > .card', 0.3)
  enter('.ck', 1.1, { step: 0.5, from: 'translateX(-20px)', dur: 0.35 })
  enter('.up', 4.4)
  tick((t) => { const k = clamp((t - 5.4) / 2.6); $('.bar').style.transform = `scaleX(${ease(k)})`; $('.upt').textContent = k >= 1 ? T.checkup.done : T.checkup.update })
})

scene('back', 9, `<div class="stage"><div class="card" style="width:${W}px;padding:44px 50px"><div class="row" style="gap:36px"><div class="covers" style="position:relative;width:210px;height:210px;flex:none">${tracks.slice(0, 3).map((x) => `<div class="cv" style="position:absolute;inset:0">${cover(x.k, 210)}</div>`).join('')}</div><div style="flex:1;min-width:0"><div class="ttl" style="font:800 46px/1.1 Anybody;font-stretch:112%"></div><div class="art" style="font-size:32px;color:#53686b;margin-top:10px"></div></div></div><div style="position:relative;height:96px;margin-top:44px"><div class="row" style="gap:7px;height:96px;align-items:center">${range(58, (i) => `<span class="pk" style="flex:1;height:${18 + 74 * noise(i, 4)}px;border-radius:5px"></span>`)}</div>${[0.3, 0.66].map((x) => `<span style="position:absolute;left:${x * 100}%;top:-6px;bottom:-6px;width:4px;border-radius:2px;background:#14272a66"></span>`).join('')}<span class="knob" style="position:absolute;top:50%;width:52px;height:52px;margin:-26px 0 0 -26px;border-radius:50%;background:#e0352b;box-shadow:0 0 0 8px #edf1ef,0 10px 24px #0006"></span></div><div class="row" style="justify-content:space-between;margin-top:36px"><b class="when" style="font-size:36px;font-variant-numeric:tabular-nums"></b><span class="live" style="border-radius:99px;font-weight:800;font-size:32px;padding:20px 34px"></span></div></div></div>`, ({ enter, move, tick, $, $$ }) => {
  enter('.stage > .card', 0.3)
  move('.live', [{ transform: 'none' }, { transform: 'scale(.93)' }, { transform: 'none' }], 6.9, 0.35)
  const spots = [[1.6, 1], [3.1, 0.12], [6.9, 0.12], [7.5, 1]], where = (t) => { const i = spots.findIndex((s) => s[0] > t); if (i < 1) return i ? 1 : spots[0][1]; const [a, b] = [spots[i - 1], spots[i]], k = clamp((t - a[0]) / (b[0] - a[0])); return a[1] + (b[1] - a[1]) * k * k * (3 - 2 * k) }
  tick((t) => { const x = where(t), n = Math.round((1 - x) * 26), on = x < 0.3 ? 2 : x < 0.66 ? 1 : 0, live = x > 0.985
    $('.knob').style.left = `${x * 100}%`; $$('.pk').forEach((e, i) => (e.style.background = i / 57 <= x ? '#0d5c63' : '#c3cfcc')); $$('.cv').forEach((e, i) => (e.style.opacity = i === on ? 1 : 0))
    $('.ttl').textContent = tracks[on].title; $('.art').textContent = tracks[on].artist; $('.when').textContent = live ? '' : T.back.ago[n === 1 ? 0 : 1].replace('{n}', n)
    $('.live').textContent = live ? T.back.live : T.back.button; $('.live').style.background = live ? '#e0352b' : '#0d5c63'; $('.live').style.color = '#fff' })
})

scene('which', 9, `<div class="stage" style="flex-direction:column;gap:32px"><div class="ask row" style="width:${W}px;background:#fff;color:#14272a;border-radius:24px;padding:34px 40px;gap:26px;font-size:46px;font-weight:700"><svg width="54" height="54" viewBox="0 0 24 24" fill="none" stroke="#0d5c63" stroke-width="2.6" stroke-linecap="round"><circle cx="10.5" cy="10.5" r="6.5"/><path d="M15.5 15.5L21 21"/></svg><span><span class="typed"></span><span class="caret" style="color:#e0352b">|</span></span></div><div class="card list" style="width:${W}px;padding:28px 36px"><div style="font-weight:800;font-size:34px;padding:8px 14px 18px">${T.which.day}</div>${[4, 3, 1, 2].map((n, i) => `<div class="hit row" style="gap:26px;padding:18px 14px;border-radius:20px"><b style="width:${tall ? 170 : 180}px;font-size:32px;color:#53686b;font-variant-numeric:tabular-nums;white-space:nowrap">${T.which.times[i]}</b>${cover(tracks[n].k, 92)}<div style="flex:1;min-width:0"><div style="font-weight:800;font-size:36px;white-space:nowrap">${tracks[n].title}</div><div style="font-size:28px;color:#53686b">${tracks[n].artist}</div></div></div>`).join('')}</div></div>`, ({ enter, move, tick, $, $$ }) => {
  enter('.ask', 0.3); enter('.list', 3.3); enter('.hit', 3.5, { step: 0.15, from: 'translateY(30px)', dur: 0.4 })
  const hit = $$('.hit')[2]
  move(hit, [{ background: '#ffffff00', transform: 'none' }, { background: '#ffd166', transform: 'scale(1.03)' }], 4.9, 0.4)
  tick((t) => { $('.typed').textContent = T.which.ask.slice(0, Math.floor(clamp((t - 0.9) / 1.9) * T.which.ask.length)); $('.caret').style.opacity = t < 3.2 && (t * 2) % 1 < 0.6 ? 1 : 0 })
})

scene('quiz', 10, `<div class="stage"><div class="card" style="position:relative;width:${W}px;padding:44px 50px"><div style="font:800 48px/1.12 Anybody;font-stretch:115%;text-wrap:balance">${T.quiz.ask}</div><div class="row" style="gap:14px;margin:18px 0 30px;font-size:31px;font-weight:700;color:#53686b"><svg width="38" height="38" viewBox="0 0 24 24" fill="none" stroke="#c98a10" stroke-width="2.4" stroke-linejoin="round"><path d="M4 11h16v9H4zM3 7h18v4H3zM12 7v13M12 7c-5 0-6-4-3.500-4S12 7 12 7s1-4 3.500-4S17 7 12 7z"/></svg>${T.quiz.prize}</div>${T.quiz.choices.map((x) => `<div class="pick row" style="position:relative;overflow:hidden;justify-content:space-between;font-size:38px;font-weight:700;border:4px solid #d5dedb;border-radius:22px;padding:30px 34px;margin-top:18px"><i class="fill" style="position:absolute;inset:0;background:#bfe0d8;transform-origin:left"></i><span style="position:relative">${x}</span><b class="n" style="position:relative;font-variant-numeric:tabular-nums"></b></div>`).join('')}<div class="won row" style="margin-top:30px;gap:24px;background:#e0352b;color:#fff;border-radius:22px;padding:28px 34px;font:800 44px/1.1 Anybody;font-stretch:115%"><span style="width:76px;height:76px;border-radius:50%;background:#ffd166;color:#14272a;display:grid;place-items:center;font-size:40px">A</span>${T.quiz.win}</div></div></div>`, ({ enter, move, tick, $$ }) => {
  enter('.stage > .card', 0.3); enter('.pick', 0.8, { step: 0.16 })
  move('.won', [{ opacity: 0, transform: 'scale(.7)' }, { opacity: 1, transform: 'none' }], 7, 0.5, 'cubic-bezier(.3,1.5,.5,1)')
  const end = [9, 61, 14]
  tick((t) => { const k = end.map((n, i) => Math.round(n * ease((t - 1.8 - i * 0.2) / 4))), over = t > 6.2
    $$('.pick').forEach((e, i) => { e.querySelector('.n').textContent = k[i]; e.querySelector('.fill').style.transform = `scaleX(${k[i] / 84})`; e.style.borderColor = over && i === 1 ? '#0f7a55' : '#d5dedb'; e.style.opacity = over && i !== 1 ? 0.45 : 1 }) })
})

scene('chart', 10, `<div class="stage"><div class="card" style="width:${W}px;padding:38px 46px"><div style="font:800 44px/1.1 Anybody;font-stretch:118%;margin-bottom:20px">${T.chart.head}</div>${[[2, 1], [0, -1], [4, 2], [1, 0], [3, -2]].map(([n, up], i) => `<div class="pos row" style="gap:28px;padding:16px 18px;border-radius:20px;margin-top:6px"><b style="width:70px;font:800 60px/1 Anybody;text-align:center;color:${i ? '#0d5c63' : '#e0352b'}">${i + 1}</b>${cover(tracks[n].k, 100)}<div style="flex:1;min-width:0"><div style="font-weight:800;font-size:38px;white-space:nowrap">${tracks[n].title}</div><div style="font-size:29px;color:#53686b">${tracks[n].artist}</div></div><span style="font-weight:800;font-size:32px;color:${up > 0 ? '#0f7a55' : up < 0 ? '#c4261d' : '#53686b'}">${up ? `${up > 0 ? '▲' : '▼'} ${Math.abs(up)}` : T.chart.new}</span></div>`).join('')}</div></div>`, ({ enter, move, $$ }) => {
  enter('.stage > .card', 0.3)
  const rows = $$('.pos').reverse()
  enter(rows, 1.1, { step: 0.95, from: 'translateX(320px)', dur: 0.6 })
  move(rows.at(-1), [{ background: '#ffffff00', transform: 'none' }, { background: '#ffd166', transform: 'scale(1.04)' }], 6.1, 0.5, 'cubic-bezier(.3,1.5,.5,1)')
})

scene('words', 11, `<div class="stage"><div class="card" style="width:${W}px;padding:44px 50px"><div class="row" style="gap:5px;height:120px">${range(80, (i) => `<span class="pk${i >= 14 && i < 36 ? ' out' : [6, 7, 66, 67].includes(i) ? ' um' : ''}" style="height:${20 + 96 * noise(i, 9)}px;border-radius:4px;background:#0d5c63"></span>`)}</div><div style="font-size:${tall ? 40 : 38}px;line-height:1.5;margin:34px 0;font-weight:600">${T.words.said.map((x, i) => `<span class="s${i}" style="border-radius:10px;padding:2px 6px;-webkit-box-decoration-break:clone">${x.replace(T.words.um, `<span class="umm" style="border-radius:8px;padding:0 4px">${T.words.um}</span>`)}</span> `).join('')}</div><div class="row" style="justify-content:space-between"><span class="go" style="background:#0d5c63;color:#fff;border-radius:18px;padding:24px 34px;font-weight:800;font-size:32px">${T.words.button}</span><b class="len" style="font:800 56px/1 Anybody;font-variant-numeric:tabular-nums"></b></div></div></div>`, ({ enter, move, tick, $, $$ }) => {
  enter('.stage > .card', 0.3)
  const gone = [{ background: '#e4572e00', color: '#14272a', textDecoration: 'none' }, { background: '#e4572e44', color: '#8c3a22', textDecoration: 'line-through' }]
  move('.s1', gone, 1.8, 0.3); move('.umm', gone, 6.1, 0.3, 'ease', { step: 0.15 })
  move('.go', [{ transform: 'none' }, { transform: 'scale(.94)' }, { transform: 'none' }], 5.8, 0.35)
  const secs = T.words.times.map((x) => x.split(':').reduce((a, b) => a * 60 + +b, 0))
  tick((t) => { const a = ease((t - 2.6) / 0.9), b = ease((t - 6.7) / 0.7), left = Math.round(secs[0] - (secs[0] - secs[1]) * (a * 0.7 + b * 0.3))
    $$('.pk').forEach((e) => { const k = e.classList.contains('out') ? 1 - a : e.classList.contains('um') ? 1 - b : 1, o = e.classList.contains('out') ? t > 1.8 : e.classList.contains('um') && t > 6.1; e.style.flex = `${k.toFixed(3)} 1 0`; e.style.marginRight = `${-5 * (1 - k)}px`; e.style.opacity = k < 0.02 ? 0 : 1; e.style.background = o ? '#e4572e' : '#0d5c63' })
    $('.len').textContent = `${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}` })
})

scene('together', 10, `<div class="stage" style="flex-direction:column;gap:0">${[T.together.first, T.together.second].map((x, i) => `${i ? '<div style="position:relative;width:12px;height:110px;background:#1d5d63;overflow:hidden"><i class="flow" style="position:absolute;inset:0;background:#8fd6c4;transform-origin:top"></i></div>' : ''}<div class="card st" style="width:${W}px;padding:36px 42px"><div class="row" style="justify-content:space-between"><b style="font:800 42px/1.1 Anybody;font-stretch:118%">${x}</b><div class="b${i}">${bars(12, 13, 64, i ? '#0d5c63' : '#e0352b', 7)}</div></div><div style="position:relative;height:130px;margin-top:26px"><div class="own row" style="position:absolute;inset:0;gap:26px;visibility:${i ? 'visible' : 'hidden'}">${cover('road', 120)}<div><div style="font-weight:800;font-size:38px">${tracks[3].title}</div><div style="font-size:30px;color:#53686b">${T.together.own}</div></div></div><div class="sh sh${i} row" style="position:absolute;inset:0;gap:26px;background:#edf1ef">${cover('coffee', 120)}<div><div style="font-weight:800;font-size:38px">${T.shows.name}</div><div style="font-size:30px;color:#c4261d;font-weight:700">${T.onair}</div></div></div></div></div>`).join('')}<div class="lamp both" style="margin-top:40px">${T.together.both}</div></div>`, ({ enter, move, tick, $$ }) => {
  enter('.st', 0.3, { step: 0.25 })
  enter('.sh0', 1.8, { from: 'translateX(120px)' }); move('.flow', [{ transform: 'scaleY(0)' }, { transform: 'scaleY(1)' }], 3.2, 0.6, 'ease-in-out'); enter('.sh1', 3.8, { from: 'translateY(-60px)' })
  move('.both', [{ opacity: 0, transform: 'scale(.7)' }, { opacity: 1, transform: 'none' }], 4.7, 0.5, 'cubic-bezier(.3,1.5,.5,1)')
  tick(dance($$('.bars span')))
})

const TIP = { up: ['#0f7a55', 'M6 16l5-5 4 4 5-7M15 8h5v5'], down: ['#c4261d', 'M6 8l5 5 4-4 5 7M15 16h5v-5'], show: ['#c98a10', 'M9 5a3 3 0 0 1 6 0v6a3 3 0 0 1-6 0zM5 11a7 7 0 0 0 14 0M12 18v3'] }
scene('advice', 10, `<div class="stage" style="flex-direction:column;gap:30px">${T.advice.lines.map(([k, x]) => `<div class="tip card row" style="width:${W}px;gap:34px;padding:38px 42px"><span class="ic" style="flex:none;width:112px;height:112px;border-radius:30px;background:${TIP[k][0]};display:grid;place-items:center"><svg width="70" height="70" viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="${TIP[k][1]}"/></svg></span><b style="font-size:40px;line-height:1.25;text-wrap:balance">${x}</b></div>`).join('')}</div>`, ({ enter, move }) => {
  enter('.tip', 0.6, { step: 1.5, from: 'translateY(90px)' })
  move('.ic', [{ transform: 'scale(0) rotate(-30deg)' }, { transform: 'none' }], 0.9, 0.5, 'cubic-bezier(.3,1.6,.5,1)', { step: 1.5 })
})

scene('steady', 11, `<div class="stage" style="flex-direction:column;gap:34px"><div class="screen" style="position:relative;width:${tall ? 940 : 1000}px;height:${tall ? 560 : 500}px;border-radius:30px;overflow:hidden;background:#22384f;box-shadow:0 34px 90px #0009;padding:50px"><div class="row" style="gap:44px">${cover('tunnel', 250)}<div><div style="font:800 48px/1.08 Anybody;font-stretch:120%">${tracks[1].title}</div><div style="font-size:32px;color:#f2c79a;margin-top:10px">${tracks[1].artist}</div></div></div><div style="position:absolute;left:50px;right:50px;bottom:40px">${bars(tall ? 38 : 41, 14, 100, '#f2a65a', 8)}</div><div class="soon" style="position:absolute;inset:0;background:#0a2328;display:grid;place-items:center;text-align:center"><div>${mark(170)}<div style="font:800 54px/1.1 Anybody;font-stretch:120%;margin-top:36px">${T.steady.soon}</div></div></div><div class="lamp" style="position:absolute;right:30px;top:30px;font-size:26px;padding:14px 20px">${T.onair}</div></div><div class="up row" style="width:${W}px;gap:26px;background:#0a2328;border-radius:22px;padding:28px 36px;font-weight:800;font-size:36px;justify-content:space-between"><span class="upt"></span><span style="width:300px;height:18px;border-radius:9px;background:#ffffff33;overflow:hidden"><i class="bar" style="display:block;height:100%;background:#8fd6c4;transform-origin:left"></i></span></div><div class="row" style="gap:20px;justify-content:center;flex-wrap:wrap;width:${W}px">${['YouTube', 'Twitch', 'Telegram'].map((x) => `<span class="chip row" style="gap:16px"><i class="led" style="width:24px;height:24px;border-radius:50%;background:#4fd18b"></i>${x}</span>`).join('')}</div></div>`, ({ enter, move, tick, $, $$ }) => {
  enter('.screen', 0.3, { from: 'scale(.86)' }); enter('.chip', 0.8, { step: 0.15, from: 'scale(.5)', dur: 0.4 }); enter('.up', 1.7)
  $$('.soon .mark').forEach((e) => (e.style.margin = '0 auto'))
  move('.soon', [{ opacity: 0 }, { opacity: 1, offset: 0.05 }, { opacity: 1, offset: 0.95 }, { opacity: 0 }], 3, 4.4, 'linear')
  move('.led', [{ boxShadow: '0 0 0 0 #4fd18b99' }, { boxShadow: '0 0 0 12px #4fd18b00' }], 3, 1.1, 'ease-out', { times: 5 })
  const b = $$('.bars span')
  tick((t) => { const k = clamp((t - 2.6) / 4.4); $('.bar').style.transform = `scaleX(${k})`; $('.upt').textContent = k >= 1 ? T.steady.done : T.steady.update; dance(b)(t) })
})

const SECRET = '0123456789abcdefghijkmnpqrstuvwxyz'
scene('keys', 11, `<div class="stage" style="flex-direction:column;gap:40px"><div class="card" style="width:${W}px;padding:30px 44px">${T.keys.rows.map((x, i) => `<div class="kr row" style="gap:28px;padding:26px 0;${i ? 'border-top:2px solid #d5dedb' : ''}"><span class="lock" style="flex:none;width:84px;height:84px;border-radius:22px;display:grid;place-items:center"><svg width="48" height="48" viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><rect x="5" y="11" width="14" height="10" rx="2.500"/><path class="arc" d="M8 11V7.500a4 4 0 0 1 8 0V11"/></svg></span><div style="flex:1;min-width:0"><div style="font-weight:800;font-size:34px">${x}</div><div class="sec mono" style="font-size:33px;line-height:1.3;color:#53686b;white-space:nowrap;overflow:hidden"></div></div></div>`).join('')}</div><div class="code" style="width:${tall ? 860 : 820}px;background:#f7efd9;color:#14272a;padding:38px 46px;border-radius:10px;box-shadow:0 30px 70px #0008"><div style="font-weight:800;font-size:34px">${T.keys.code}</div><div class="mono" style="font-size:${tall ? 44 : 42}px;font-weight:700;letter-spacing:.04em;margin-top:14px;white-space:nowrap">7KQ4-M2XR-9TBW-HC5E-<br>T8VA-3JNP-Q6DZ</div></div></div>`, ({ enter, move, tick, $$ }) => {
  enter('.stage > .card', 0.3); enter('.kr', 0.6, { step: 0.15 })
  move('.arc', [{ transform: 'translateY(-4px)' }, { transform: 'none' }], 2.4, 0.25, 'ease-in', { step: 0.7 })
  enter('.code', 6, { from: 'translateY(160px) rotate(5deg)' })
  const plain = ['x7f2-q9kd-81mz-aa40', '7213:AAF-9dk2LmQx8r', 'MTk4.Gx2p.f8Kq0wZs']
  tick((t) => $$('.sec').forEach((e, i) => { const k = clamp((t - 2.5 - i * 0.7) / 0.7), n = Math.floor(k * 19), step = Math.floor(t * 14)
    e.textContent = [...plain[i]].map((c, j) => (j < n ? '•' : k > 0 && k < 1 ? SECRET[Math.floor(noise(i * 40 + j, step) * 34)] : c)).join('').slice(0, 19); $$('.lock')[i].style.background = k > 0.2 ? '#0f7a55' : '#c3cfcc' }))
})

scene('find', 11, `<div class="stage"><div class="card" style="width:${W}px;padding:40px 46px"><div class="row" style="gap:20px;border:4px solid #0d5c63;border-radius:22px;padding:24px 30px;font-size:36px;font-weight:600"><svg style="flex:none" width="44" height="44" viewBox="0 0 24 24" fill="none" stroke="#0d5c63" stroke-width="2.6" stroke-linecap="round"><circle cx="10.500" cy="10.500" r="6.500"/><path d="M15.500 15.500L21 21"/></svg><span style="white-space:nowrap;overflow:hidden"><span class="typed"></span><i class="caret" style="display:inline-block;width:4px;height:38px;background:#e0352b;margin-left:3px;vertical-align:-6px"></i></span></div><div class="top row" style="justify-content:space-between;margin:30px 4px 6px"><b style="font:800 40px/1.1 Anybody;font-stretch:118%">${T.find.list}</b><b class="n" style="font-size:32px;color:#0f7a55;font-variant-numeric:tabular-nums"></b></div>${tracks.slice(0, 4).map((x) => `<div class="fr row" style="gap:26px;padding:18px 4px;border-top:2px solid #d5dedb"><span class="tk" style="flex:none;width:60px;height:60px;border-radius:16px;display:grid;place-items:center">${TICK}</span>${cover(x.k, 92)}<div style="flex:1;min-width:0"><div style="font-weight:800;font-size:36px;white-space:nowrap">${x.title}</div><div style="font-size:28px;color:#53686b">${x.artist}</div></div><b class="st" style="font-size:28px;color:#0f7a55;white-space:nowrap"></b></div>`).join('')}</div></div>`, ({ enter, tick, $, $$ }) => {
  enter('.stage > .card', 0.3); enter('.top', 3); enter('.fr', 3.2, { step: 0.3, from: 'translateX(120px)', dur: 0.5 })
  const rows = $$('.fr').length
  tick((t) => { $('.typed').textContent = T.find.ask.slice(0, Math.floor(clamp((t - 0.9) / 1.6) * T.find.ask.length)); $('.caret').style.opacity = t < 2.8 && (t * 2) % 1 < 0.6 ? 1 : 0
    $$('.tk').forEach((e, i) => { const on = t > 3.8 + i * 0.3; e.style.background = on ? '#0d5c63' : '#d5dedb'; e.firstElementChild.style.opacity = on ? 1 : 0 })
    let n = 0; $$('.st').forEach((e, i) => { const k = (t - 5.6 - i * 0.75) / 1.1; n += k >= 1; e.textContent = k >= 1 ? T.find.done : k > 0 ? `${Math.floor(k * 100)}%` : ''; e.style.color = k >= 1 ? '#0f7a55' : '#53686b' })
    $('.n').textContent = t > 5.4 ? `${n} / ${rows}` : '' })
})

scene('frames', 10, `<div class="stage" style="flex-direction:column;gap:34px">${[30, 60].map((n) => `<div class="sc" style="position:relative;width:${W}px;height:${tall ? 370 : 360}px;border-radius:30px;overflow:hidden;background:${n > 30 ? '#0d5c63' : '#22384f'};box-shadow:0 34px 90px #0009"><div style="position:absolute;left:44px;right:44px;bottom:36px">${bars(tall ? 40 : 43, 14, 120, n > 30 ? '#8fd6c4' : '#f2a65a', 8)}</div><div class="run" style="position:absolute;left:0;top:34px">${cover(n > 30 ? 'coffee' : 'road', 130)}</div><div style="position:absolute;right:36px;top:30px;font:800 74px/1 Anybody;font-stretch:115%;text-align:right;text-shadow:0 4px 20px #0008">${n}<div style="font:700 26px/1.2 Archivo">${T.frames.unit}</div></div></div>`).join('')}<div class="row" style="gap:18px;justify-content:center;flex-wrap:wrap;width:${W}px">${['YouTube', 'Twitch', 'Facebook', 'Kick'].map((x) => `<span class="chip">${x}</span>`).join('')}</div></div>`, ({ enter, tick, $$ }) => {
  enter('.sc', 0.3, { step: 0.25, from: 'scale(.9)' }); enter('.chip', 1.4, { step: 0.12, from: 'scale(.5)', dur: 0.4 })
  const parts = $$('.sc').map((e, i) => [e.querySelector('.run'), dance([...e.querySelectorAll('.bars span')]), [30, 60][i]])
  tick((t) => { for (const [run, bar, n] of parts) { const at = Math.floor(t * n + 1e-6) / n, x = (at * 0.42) % 2; run.style.transform = `translateX(${44 + (x > 1 ? 2 - x : x) * (W - 490)}px)`; bar(at) } })
})

const screen = (inner, high) => `<div class="sc" style="position:relative;width:${W}px;height:${high}px;border-radius:30px;overflow:hidden;box-shadow:0 34px 90px #0009;background:#22384f">${inner}</div>`
const near = (x) => x.replace('0 0 400 440', '0 84 400 250') // from the hair to the shoulders, for a picture that is wide
const LEO = () => near(person('#8d5a3b', '#1c1512', '#ffd166', '#3a5a4c')), NINA = () => near(person('#e8b08a', '#5a2d1a', '#0d5c63', '#7a4fa3', true))

scene('pc', 10, `<div class="stage" style="flex-direction:column;gap:46px">${['server', 'computer'].map((k) => `<div class="card box ${k}" style="width:${W}px;padding:42px 48px"><div class="row" style="justify-content:space-between"><b style="font:800 50px/1.1 Anybody;font-stretch:118%">${T.pc[k]}</b><b class="num" style="font:800 74px/1 Anybody;font-stretch:112%;font-variant-numeric:tabular-nums"></b></div><div style="height:34px;border-radius:17px;background:#d5dedb;margin:30px 0 24px;overflow:hidden"><i class="fill" style="display:block;height:100%;width:100%;border-radius:17px;transform-origin:left"></i></div><div class="does" style="font-size:36px;font-weight:600;color:#53686b;min-height:44px"></div></div>`).join('')}</div>`, ({ enter, tick, $$ }) => {
  enter('.box', 0.3, { step: 0.4 })
  tick((t) => { const k = ease((t - 3.2) / 1.4), gone = ease((t - 7.2) / 0.7), on = k * (1 - gone), v = [64 - 40 * on, 32 * on]
    v.forEach((x, i) => { $$('.num')[i].innerHTML = i && on < 0.02 ? '' : `${Math.round(x)}<span style="font-size:40px"> %</span>`; $$('.fill')[i].style.transform = `scaleX(${x / 100})`; $$('.fill')[i].style.background = x > 50 ? '#e0352b' : '#0d5c63' })
    $$('.does')[0].textContent = T.pc.does[on > 0.5 ? 1 : 0]; $$('.does')[1].textContent = on > 0.5 ? T.pc.busy : T.pc.idle; $$('.box')[1].style.opacity = t > 0.8 ? 0.45 + 0.55 * on : '' })
})

scene('obs', 10, `<div class="stage" style="flex-direction:column;gap:26px"><div class="win" style="width:${W}px;background:#1a1f2b;border-radius:26px;padding:26px;box-shadow:0 34px 90px #0009"><div class="row" style="gap:12px;margin-bottom:22px;font-weight:700;font-size:32px"><i style="width:24px;height:24px;border-radius:50%;background:#e0352b" class="dot"></i>OBS</div><div class="row" style="gap:20px"><div style="flex:1.5;height:${tall ? 330 : 290}px;border-radius:16px;overflow:hidden">${NINA()}</div><div style="flex:1;display:grid;gap:14px">${T.obs.ways.map((x) => `<div class="way" style="border:3px solid #3a4356;border-radius:14px;padding:${tall ? 24 : 20}px 26px;font-weight:700;font-size:34px">${x}</div>`).join('')}</div></div></div><svg width="120" height="90" viewBox="0 0 120 90" fill="none" stroke="#8fd6c4" stroke-width="10" stroke-linecap="round" stroke-linejoin="round"><path class="arrow" d="M60 6v72M30 50l30 30 30-30" pathLength="1" stroke-dasharray="1"/></svg><div class="row" style="gap:20px;width:${W}px">${T.obs.out.map((x, i) => `<div class="out card" style="flex:1;padding:32px 20px;text-align:center;font-weight:800;font-size:32px;line-height:1.15"><div style="height:86px;display:grid;place-items:center;margin-bottom:18px">${i ? `<svg width="86" height="66" viewBox="0 0 86 66"><rect width="86" height="66" rx="12" fill="${i > 1 ? '#0d5c63' : '#e0352b'}"/><path d="M34 18l24 15-24 15z" fill="#fff"/></svg>` : bars(7, 12, 80, '#0d5c63', 7)}</div>${x}</div>`).join('')}</div></div>`, ({ enter, move, tick, $, $$ }) => {
  enter('.win', 0.3); enter('.way', 1.2, { step: 0.3, from: 'translateX(60px)', dur: 0.4 }); move('.arrow', [{ strokeDashoffset: 1 }, { strokeDashoffset: 0 }], 3.6, 0.6); enter('.out', 4, { step: 0.35, from: 'translateY(-50px)' })
  const b = dance($$('.bars span'))
  tick((t) => { b(t); $('.dot').style.opacity = t > 3 && (t * 1.6) % 1 > 0.55 ? 0.3 : 1; $$('.way').forEach((e, i) => { const on = t > 2.4 && Math.floor((t - 2.4) / 1.6) % 3 === i; e.style.background = on ? '#0d5c63' : 'transparent'; e.style.borderColor = on ? '#8fd6c4' : '#3a4356' }) })
  tick(talks($('.person'), 0, () => true))
})

scene('near', 9, `<div class="stage" style="flex-direction:column;gap:50px">${T.near.rows.map(([x, n], i) => `<div class="card nr" style="width:${W}px;padding:42px 48px"><div class="row" style="justify-content:space-between"><b style="font:800 46px/1.1 Anybody;font-stretch:118%">${x}</b><span style="font-size:34px;color:#53686b"><b class="sec" data-n="${n}" style="font:800 92px/1 Anybody;font-stretch:112%;color:${i ? '#0f7a55' : '#c4261d'}"></b> ${T.near.unit}</span></div><div style="position:relative;height:70px;margin-top:30px;border-radius:35px;background:#d5dedb"><i class="go" data-n="${n}" style="position:absolute;left:0;top:0;bottom:0;border-radius:35px;background:${i ? '#0f7a55' : '#e4572e'}"></i></div></div>`).join('')}</div>`, ({ enter, tick, $$ }) => {
  enter('.nr', 0.3, { step: 0.35 })
  tick((t) => { $$('.go').forEach((e) => (e.style.width = `${7 + 93 * clamp((t - 1.4) / 3.2) * 14 / 14 * (Math.min(+e.dataset.n, clamp((t - 1.4) / 3.2) * 14) / Math.max(0.01, clamp((t - 1.4) / 3.2) * 14))}%`)); $$('.sec').forEach((e) => (e.textContent = Math.round(Math.min(+e.dataset.n, clamp((t - 1.4) / 3.2) * 14)))) })
})

scene('moment', 10, `<div class="stage"><div class="card" style="width:${W}px;padding:46px 50px"><div class="row" style="justify-content:space-between"><b class="when" style="font:800 100px/1 Anybody;font-stretch:112%;font-variant-numeric:tabular-nums"></b><b class="tell" style="font-size:36px"></b></div><div style="position:relative;height:16px;border-radius:8px;background:#d5dedb;margin:44px 0 48px"><i class="knob" style="position:absolute;top:-22px;width:60px;height:60px;border-radius:50%;background:#0d5c63;border:8px solid #fff;box-shadow:0 8px 24px #0006"></i></div>${T.moment.rows.map((x, i) => `<div class="pl row" style="gap:28px;padding:20px 0;border-top:2px solid #d5dedb">${cover(['coffee', 'sunday', 'road'][i], 104)}<b style="font-size:42px">${x}</b></div>`).join('')}</div></div>`, ({ enter, tick, $, $$ }) => {
  enter('.stage > .card', 0.3)
  tick((t) => { const back = ease((t - 5) / 1.2), gone = clamp((t - 2.6) / 0.5) * (1 - clamp((t - 6) / 0.6)), at = t < 2.6 ? 42 : 43 - Math.round(back), x = (t < 2.6 ? 0.72 : 0.72 + 0.16 * ease((t - 2.6) / 0.5) - 0.16 * back)
    $('.when').textContent = `9:${at}`; $('.knob').style.left = `calc(${x * 100}% - 30px)`; const row = $$('.pl')[1]; row.style.transform = `translateX(${gone * 120}%)`; row.style.opacity = 1 - gone
    $('.tell').textContent = t < 2.7 ? '' : t < 6 ? T.moment.gone : T.moment.back; $('.tell').style.color = t < 6 ? '#c4261d' : '#0f7a55' })
})

scene('line', 11, `<div class="stage" style="flex-direction:column;gap:38px"><div class="say row" style="width:${W}px;border-radius:26px;padding:38px 44px;gap:28px;font:800 42px/1.2 Anybody;font-stretch:115%">${mic('#fff', 76)}<span class="txt"></span></div>${['phone', 'live'].map((k) => `<div class="card ln" style="width:${W}px;padding:34px 44px"><b style="font-size:38px">${T.line[k]}</b><div class="wv row" style="gap:7px;height:${tall ? 190 : 160}px;margin-top:18px">${range(46, () => '<span style="flex:1;height:100%;border-radius:6px"></span>')}</div></div>`).join('')}</div>`, ({ enter, tick, $, $$ }) => {
  enter('.say', 0.3); enter('.ln', 0.5, { step: 0.25 })
  const w = $$('.wv').map((e) => [...e.children]), a = 3.2, b = 6.2
  tick((t) => { const off = t > a && t < b; $('.say').style.background = off ? '#c98a10' : '#c4261d'; $('.txt').textContent = off ? (t < a + 1.2 ? T.line.drop : T.line.keep) : t > b && t < 9.6 ? T.line.ok : T.onair
    w.forEach((els, j) => els.forEach((e, i) => { const at = t - (45 - i) * 0.12, v = 0.12 + 0.88 * beat(5, at * 1.0) * (0.5 + 0.5 * noise(Math.round(at / 0.12), 3)), hole = !j && at > a && at < b && t < b + 1.4 - (at - a) * 0.4
      e.style.transform = `scaleY(${at < 0 ? 0.04 : hole ? 0.05 : v.toFixed(3)})`; e.style.background = j ? '#0f7a55' : hole ? '#c4261d' : at > a && at < b ? '#c98a10' : '#0d5c63' })) })
})

scene('prompter', 10, `<div class="stage" style="gap:60px"><div class="phone" style="width:${tall ? 860 : 780}px;height:${tall ? 1080 : 850}px;background:#06171a;color:#fff;padding:44px 48px"><div class="row" style="justify-content:space-between;font-size:36px;font-weight:700"><span class="tm mono" style="font-size:44px"></span><span class="late" style="border-radius:99px;padding:14px 28px"></span></div><div style="position:relative;height:${tall ? 740 : 560}px;overflow:hidden;margin:30px 0"><div class="txt" style="font:800 ${tall ? 48 : 43}px/1.36 Archivo;white-space:nowrap">${T.prompter.say.map((x) => `<div class="ph">${x}</div>`).join('')}</div></div><div style="border-top:3px solid #1d5d63;padding-top:26px;font-size:34px;color:#8fd6c4;font-weight:700">${T.prompter.next}</div></div></div>`, ({ enter, tick, $, $$ }) => {
  enter('.phone', 0.3, { from: 'translateY(160px)' })
  const high = (tall ? 48 : 43) * 1.36
  tick((t) => { const k = clamp((t - 1.2) / 7.6) * 5.4; $('.txt').style.transform = `translateY(${(2.6 - k * 1.7) * high}px)`; $$('.ph').forEach((e, i) => { e.style.marginBottom = `${high * 0.7}px`; e.style.opacity = 1 - 0.72 * clamp(Math.abs(i - k) - 0.35) })
    const ok = t > 5.2; $('.late').textContent = T.prompter.state[ok ? 1 : 0]; $('.late').style.background = ok ? '#0f7a55' : '#c4261d'; $('.tm').textContent = `0:${String(Math.floor(12 + t * 1.6)).padStart(2, '0')}` })
})

const HUES = ['#e0352b', '#c98a10', '#0d5c63', '#7a4fa3']
scene('clock', 10, `<div class="stage" style="${tall ? 'flex-direction:column;' : ''}gap:${tall ? 50 : 60}px"><svg class="wheel" width="${tall ? 640 : 560}" height="${tall ? 640 : 560}" viewBox="-110 -110 220 220"><circle r="106" fill="#edf1ef"/>${range(60, (i) => `<path d="M0 -100v${i % 5 ? 4 : 9}" transform="rotate(${i * 6})" stroke="#93a5a3" stroke-width="${i % 5 ? 1 : 2.4}"/>`)}${T.clock.moments.map(([m], i) => { const to = [2, 30, 45, 60][i], p = (x, r) => `${(r * Math.sin(x * Math.PI / 30)).toFixed(2)} ${(-r * Math.cos(x * Math.PI / 30)).toFixed(2)}`; return `<path class="arc" d="M${p(m, 86)}A86 86 0 ${to - m > 30 ? 1 : 0} 1 ${p(to - 0.15, 86)}L${p(to - 0.15, 46)}A46 46 0 ${to - m > 30 ? 1 : 0} 0 ${p(m, 46)}z" fill="${HUES[i]}"/>` }).join('')}<path class="hand" d="M0 14V-96" stroke="#14272a" stroke-width="4" stroke-linecap="round"/><circle r="9" fill="#14272a"/></svg><div style="display:grid;gap:20px;width:${tall ? W : 400}px">${T.clock.moments.map(([m, x], i) => `<div class="mo row" style="gap:22px;background:#0a2328;border-radius:22px;padding:24px 28px"><b class="mono" style="font-size:40px;line-height:1;color:${['#ff8a80', '#ffd166', '#8fd6c4', '#c9b3d9'][i]}">:${String(m).padStart(2, '0')}</b><b style="font-size:36px;white-space:nowrap">${x}</b></div>`).join('')}</div></div>`, ({ enter, move, tick, $, $$ }) => {
  move('.wheel', [{ opacity: 0, transform: 'scale(.7) rotate(-40deg)' }, { opacity: 1, transform: 'none' }], 0.3, 0.8)
  move('.arc', [{ opacity: 0 }, { opacity: 1 }], 1.4, 0.4, 'ease', { step: 0.7 }); enter('.mo', 1.4, { step: 0.7, from: 'translateX(80px)', dur: 0.5 })
  tick((t) => { const m = clamp((t - 4.6) / 4.6) * 59; $('.hand').setAttribute('transform', `rotate(${m * 6})`); const now = m < 2 ? 0 : m < 30 ? 1 : m < 45 ? 2 : 3; $$('.mo').forEach((e, i) => (e.style.background = t > 4.6 && i === now ? '#1d5d63' : '#0a2328')) })
})

const SIGN = { ok: ['#0f7a55', 'M5 13l5 5L20 7'], warn: ['#c98a10', 'M12 6v8M12 18.500v.1'], bad: ['#c4261d', 'M7 7l10 10M17 7L7 17'] }
scene('rehearsal', 10, `<div class="stage"><div class="card" style="width:${W}px;padding:46px 48px"><div style="font:800 52px/1.1 Anybody;font-stretch:118%;margin-bottom:26px">${T.rehearsal.day}</div>${T.rehearsal.rows.map(([at, x, k]) => `<div class="rr row" style="gap:28px;padding:30px 0;border-top:2px solid #d5dedb"><b style="font-size:40px;color:#53686b;font-variant-numeric:tabular-nums">${at}</b><b style="flex:1;font-size:38px;line-height:1.2;color:${k === 'ok' ? '#14272a' : SIGN[k][0]}">${x}</b><span class="sg" style="flex:none;width:76px;height:76px;border-radius:22px;background:${SIGN[k][0]};display:grid;place-items:center"><svg width="48" height="48" viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="4" stroke-linecap="round" stroke-linejoin="round"><path d="${SIGN[k][1]}"/></svg></span></div>`).join('')}</div></div>`, ({ enter, move }) => {
  enter('.stage > .card', 0.3); enter('.rr', 1.1, { step: 0.9, from: 'translateX(120px)' }); move('.sg', [{ transform: 'scale(0)' }, { transform: 'none' }], 1.6, 0.4, 'cubic-bezier(.3,1.6,.5,1)', { step: 0.9 })
})

scene('desk', 11, `<div class="stage" style="flex-direction:column;gap:36px">${screen(`<div class="full" style="position:absolute;inset:0">${NINA()}</div><div class="slide" style="position:absolute;inset:0;background:#10343a;padding:${tall ? 50 : 44}px"><b style="font:800 50px/1.1 Anybody;font-stretch:115%">${T.desk.chart}</b><div class="row" style="gap:38px;margin-top:38px">${cover('harbor', 280)}<div><b style="font-size:48px">${tracks[0].title}</b><div style="font-size:36px;color:#b9d3d3;margin-top:10px">${tracks[0].artist}</div></div></div></div><div class="cam" style="position:absolute;right:30px;bottom:30px;width:290px;height:200px;border-radius:20px;overflow:hidden;box-shadow:0 12px 40px #000a">${NINA()}</div><div class="low" style="position:absolute;left:40px;bottom:40px;background:#e0352b;border-radius:16px;padding:22px 34px"><b style="font:800 46px/1.1 Anybody;font-stretch:112%">${T.desk.name}</b><div style="font-size:30px;margin-top:6px">${T.desk.role}</div></div>`, tall ? 660 : 600)}<div class="row keys" style="gap:22px;width:${W}px">${['M4 7V5h16v2M12 5v14M9 19h6', 'M4 5h16v14H4zM4 16l5-5 4 4 3-3 4 4', 'M3 5h18v11H3zM9 20h6'].map((d) => `<div class="kk" style="flex:1;height:120px;border-radius:24px;background:#0a2328;display:grid;place-items:center"><svg width="66" height="66" viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="${d}"/></svg></div>`).join('')}</div></div>`, ({ enter, move, tick, $$ }) => {
  enter('.sc', 0.3, { from: 'scale(.92)' }); enter('.kk', 0.7, { step: 0.12 })
  move('.low', [{ opacity: 0, transform: 'translateX(-120%)' }, { opacity: 1, transform: 'none', offset: 0.12 }, { opacity: 1, transform: 'none', offset: 0.88 }, { opacity: 0, transform: 'translateX(-120%)' }], 1.8, 3.4, 'ease-out')
  move('.slide', [{ opacity: 0, transform: 'scale(1.06)' }, { opacity: 1, transform: 'none' }], 5.6, 0.5); move('.cam', [{ opacity: 0, transform: 'translate(60px,60px)' }, { opacity: 1, transform: 'none' }], 5.8, 0.5)
  tick((t) => { $$('.kk').forEach((e, i) => (e.style.background = (i === 0 && t > 1.6 && t < 5.2) || (i === 2 && t > 5.4) ? '#e4572e' : '#0a2328')) })
  $$('.person').forEach((e) => tick(talks(e, 0, () => true)))
})

scene('pair', 10, `<div class="stage" style="flex-direction:column;gap:40px"><div class="row" style="gap:36px;width:${W}px">${T.pair.who.map(([n, c], i) => `<div class="pp" style="flex:1;border-radius:30px;overflow:hidden;background:#0a2328;border:8px solid #0a2328"><div style="height:${tall ? 340 : 270}px;overflow:hidden">${[LEO, NINA][i]()}</div><div style="padding:24px 28px;display:flex;justify-content:space-between;align-items:center"><div><b style="font-size:40px">${n}</b><div style="font-size:30px;color:#b9d3d3">${c}</div></div>${bars(6, 10, 60, '#8fd6c4', 6)}</div></div>`).join('')}</div><div class="card dk" style="width:${W}px;padding:34px 44px"><div style="text-align:center;font:800 38px/1 Anybody;font-stretch:118%;margin-bottom:26px">${T.pair.both}</div><div class="row" style="justify-content:space-around;gap:20px">${[['#e4572e', 1], ['#0f6e6e', 4]].map(([c]) => `<svg class="vn" width="190" height="190" viewBox="0 0 200 200"><circle cx="100" cy="100" r="98" fill="#101b1d"/><circle cx="100" cy="100" r="74" fill="none" stroke="#2c3d40" stroke-width="2"/><circle cx="100" cy="100" r="38" fill="${c}"/><path d="M100 68v14" stroke="#fff" stroke-width="7" stroke-linecap="round"/><circle cx="100" cy="100" r="6" fill="#101b1d"/></svg>`).join(`<div style="width:250px">${[0, 1].map(() => '<div style="height:16px;border-radius:8px;background:#d5dedb;margin:34px 0;position:relative"><i class="fd" style="position:absolute;top:-16px;width:48px;height:48px;border-radius:14px;background:#0d5c63"></i></div>').join('')}</div>`)}</div></div></div>`, ({ enter, tick, $$ }) => {
  enter('.pp', 0.3, { step: 0.3 }); enter('.dk', 1)
  const b = $$('.bars').map((e) => [...e.children])
  $$('.person').forEach((e, i) => tick(talks(e, i, (t) => Math.floor(t / 2.2) % 2 === i)))
  tick((t) => { const who = Math.floor(t / 2.2) % 2; b.forEach((e, i) => dance(e, () => (i === who ? 1 : 0.05))(t)); $$('.pp').forEach((e, i) => (e.style.borderColor = i === who ? '#e0352b' : '#0a2328'))
    $$('.vn').forEach((e, i) => (e.style.transform = `rotate(${t * 200 + i * 60}deg)`)); $$('.fd').forEach((e, i) => { const k = ease((t - 2.4 - i * 2.4) / 0.8); e.style.left = `${i ? 10 + 60 * k : 76 - 50 * k}%`; e.style.background = Math.abs(t - 2.8 - i * 2.4) < 0.8 ? '#e0352b' : '#0d5c63' }) })
})

scene('ring', 10, `<div class="stage"><div class="card cl" style="width:${W}px;padding:60px 56px;text-align:center"><div style="position:relative;width:260px;height:260px;margin:0 auto 40px">${[0, 1, 2].map(() => '<i class="rg" style="position:absolute;inset:0;border-radius:50%;border:8px solid #0d5c63"></i>').join('')}<div class="bt" style="position:absolute;inset:30px;border-radius:50%;display:grid;place-items:center"><svg width="110" height="110" viewBox="0 0 24 24" fill="none" stroke="#fff" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M22 16.900v3a2 2 0 0 1-2.200 2A19.800 19.800 0 0 1 2.100 4.200 2 2 0 0 1 4.100 2h3a2 2 0 0 1 2 1.700c.1 1 .4 1.900.7 2.800a2 2 0 0 1-.5 2.100L8.100 9.900a16 16 0 0 0 6 6l1.300-1.300a2 2 0 0 1 2.100-.4c.9.3 1.800.6 2.800.7a2 2 0 0 1 1.700 2z"/></svg></div></div><div style="font:800 66px/1.1 Anybody;font-stretch:115%;white-space:nowrap">${T.ring.number}</div><div class="wh" style="font-size:40px;color:#53686b;margin:18px 0 44px;min-height:54px"></div><div class="press" style="border-radius:24px;color:#fff;font-weight:800;font-size:46px;padding:38px"></div><div style="height:110px;display:flex;justify-content:center;margin-top:40px">${bars(24, 16, 110, '#e0352b', 9)}</div></div></div>`, ({ enter, move, tick, $, $$ }) => {
  enter('.cl', 0.3); move('.press', [{ transform: 'none' }, { transform: 'scale(.94)' }, { transform: 'none' }], 5.4, 0.35)
  const b = dance($$('.bars span'), (t) => clamp((t - 5.8) * 2))
  tick((t) => { const air = t > 5.6; b(t); $$('.rg').forEach((e, i) => { const k = ((t + i * 0.5) % 1.5) / 1.5; e.style.transform = `scale(${0.8 + k * 0.7})`; e.style.opacity = air ? 0 : 1 - k })
    $('.bt').style.background = air ? '#c4261d' : '#0d5c63'; $('.bt').style.transform = t < 3 ? `rotate(${Math.sin(t * 40) * 9 * ((t * 1.1) % 1 < 0.6)}deg)` : 'none'; $('.wh').textContent = air ? T.guests.onair : t < 3 ? T.ring.calling : T.ring.waits; $('.press').textContent = air ? T.guests.off : T.guests.button; $('.press').style.background = air ? '#c4261d' : '#0d5c63' })
})

scene('goal', 11, `<div class="stage" style="flex-direction:column;gap:40px"><div class="card gl" style="width:${W}px;padding:48px 52px"><div class="row" style="gap:30px"><span style="flex:none;width:120px;height:120px;border-radius:34px;background:#e0352b;display:grid;place-items:center">${mic('#fff', 76)}</span><b style="font:800 52px/1.12 Anybody;font-stretch:115%">${T.goal.what}</b></div><div style="position:relative;height:74px;border-radius:37px;background:#d5dedb;margin:44px 0 26px;overflow:hidden"><i class="fl" style="display:block;height:100%;background:#0f7a55;border-radius:37px"></i></div><b class="left" style="font-size:48px;font-variant-numeric:tabular-nums"></b></div><div style="position:relative;width:${W}px;height:200px">${T.goal.thanks.map(([n, a]) => `<div class="th row" style="position:absolute;inset:0;border-radius:30px;background:#e4572e;padding:0 48px;justify-content:space-between"><b style="font:800 54px/1.1 Anybody;font-stretch:115%">${T.goal.hi} ${n}!</b><b style="font-size:56px">${a}</b></div>`).join('')}</div></div>`, ({ enter, move, tick, $, $$ }) => {
  enter('.gl', 0.3)
  $$('.th').forEach((e, i) => move(e, [{ opacity: 0, transform: 'translateY(90px) scale(.9)' }, { opacity: 1, transform: 'none', offset: 0.2 }, { opacity: 1, transform: 'none', offset: i > 1 ? 0.99 : 0.85 }, { opacity: i > 1 ? 1 : 0, transform: i > 1 ? 'none' : 'translateY(-40px)' }], 1.8 + i * 2.6, 2.5, 'ease-out'))
  tick((t) => { const [a, b, c] = T.goal.from, v = a + (b - a) * ease((t - 2.2) / 0.8) + (c - b) * ease((t - 4.8) / 0.8) + (T.goal.of - c) * ease((t - 7.4) / 0.8), n = Math.round(T.goal.of - v), sum = T.goal.sign === '$' ? `$${n}` : `${n} €`
    $('.fl').style.width = `${(v / T.goal.of) * 100}%`; $('.left').textContent = n ? (T.goal.sign === '$' ? `${sum} ${T.goal.go}` : `${T.goal.go} ${sum}`) : T.goal.done; $('.left').style.color = n ? '#14272a' : '#0f7a55' })
})

const TONES = { en: '#2f6fb0', it: '#0f7a55', em: '#e0352b' }
scene('natural', 9.5, `<div class="stage" style="flex-direction:column;gap:44px"><div class="card ut" style="width:${W}px;padding:56px 60px;font-size:${tall ? 60 : 56}px;line-height:1.62;font-weight:600">${T.natural.say.map(([x, k]) => `<span class="wd" data-k="${k}" style="${k ? `border-radius:14px;padding:4px 10px;font-weight:800;-webkit-box-decoration-break:clone` : ''}">${x}</span>`).join('')}</div><div class="row" style="gap:20px;width:${W}px;justify-content:center">${['en', 'em', 'it'].map((k) => `<span class="chip lg" data-k="${k}" style="background:${TONES[k]};font-size:38px;padding:24px 40px">${T.natural[k]}</span>`).join('')}</div><div style="height:150px">${bars(tall ? 34 : 36, 16, 150, '#8fd6c4', 11)}</div></div>`, ({ enter, tick, $$ }) => {
  enter('.ut', 0.3)
  const spans = $$('.wd'), at = T.natural.at.map((x) => x + 0.7), b = dance($$('.bars span'), (t) => clamp((t - at[0]) * 8) * clamp((at.at(-1) - t) * 8) * (T.natural.say[now(t)]?.[1] === 'em' ? 1 : 0.62))
  function now(t) { let i = 0; while (i + 1 < spans.length && at[i + 1] <= t) i++; return i }
  tick((t) => { const i = now(t); b(t); spans.forEach((e, j) => { const k = e.dataset.k, on = t > at[0] && j <= i; if (k) { e.style.background = on ? TONES[k] : '#dfe7e4'; e.style.color = on ? '#fff' : '#14272a' } else e.style.color = on ? '#14272a' : '#93a5a3' })
    $$('.lg').forEach((e) => { const on = t > at[0] && t < at.at(-1) + 0.4 && spans.some((x, j) => j === i && x.dataset.k === e.dataset.k); e.style.opacity = on ? 1 : 0.35; e.style.transform = on ? 'scale(1.06)' : 'none' }) })
})

const big = (x, size = 46) => `<b style="font:800 ${size}px/1.12 Anybody;font-stretch:116%">${x}</b>`
const tag = (x, c) => `<span style="background:${c};color:#fff;border-radius:14px;padding:10px 22px;font-size:32px;font-weight:800;white-space:nowrap">${x}</span>`

scene('switch', 11, `<div class="stage" style="flex-direction:column;gap:44px"><div class="card sv" style="width:${W}px;padding:42px 50px"><div class="row" style="justify-content:space-between">${big('OpenRegia', 54)}<b class="vn" style="font:800 64px/1 Anybody;font-stretch:112%;font-variant-numeric:tabular-nums"></b></div><div style="height:22px;border-radius:11px;background:#d5dedb;overflow:hidden;margin:36px 0 22px"><i class="bar" style="display:block;height:100%;background:#0d5c63;transform-origin:left"></i></div><div class="st" style="font-size:38px;font-weight:700"></div></div><div class="ear row" style="width:${W}px;border-radius:30px;background:#071a1e;border:6px solid #8fd6c4;padding:40px 46px;gap:36px">${cover('harbor', tall ? 190 : 170)}<div style="flex:1;min-width:0"><div style="font-size:34px;color:#8fd6c4;font-weight:700">${T.switch.hear}</div><div style="margin:12px 0 20px">${big(tracks[0].title, 52)}</div>${bars(26, 12, 96, '#ffd166', 9)}</div></div><div class="ppl" style="font-size:44px;font-weight:800">${T.switch.people}</div></div>`, ({ enter, tick, $, $$ }) => {
  enter('.sv', 0.3); enter('.ear', 0.6); enter('.ppl', 1)
  const b = dance($$('.bars span'))
  tick((t) => { b(t); const k = clamp((t - 2.4) / 4.4), off = k > 0 && k < 1; $('.bar').style.transform = `scaleX(${k})`; $('.vn').textContent = k >= 1 ? T.switch.to : T.switch.from; $('.vn').style.color = off ? '#b9c6c4' : k >= 1 ? '#0f7a55' : '#14272a'
    $('.st').textContent = off ? T.switch.off : k >= 1 ? T.switch.done : T.switch.on; $('.st').style.color = off ? '#c4261d' : '#0f7a55'; $('.sv').style.filter = off ? 'brightness(.78)' : 'none' })
})

scene('undo', 10, `<div class="stage"><div style="width:${W}px"><div class="card ls" style="padding:28px 46px">${T.undo.rows.map((x, i) => `<div class="pl row" style="gap:30px;padding:22px 0;${i ? 'border-top:2px solid #d5dedb' : ''}">${cover(['coffee', 'sunday', 'road'][i], 118)}<div>${big(x[0], 46)}<div style="font-size:33px;color:#53686b;margin-top:6px">${x[1]}</div></div></div>`).join('')}</div><div class="toast row" style="margin-top:44px;border-radius:26px;background:#071a1e;padding:30px 40px;justify-content:space-between;font-size:38px;font-weight:700"><span class="tx"></span><span class="bt" style="background:#ffd166;color:#14272a;border-radius:18px;padding:20px 34px;font-weight:800">${T.undo.button}</span></div></div></div>`, ({ enter, move, tick, $, $$ }) => {
  enter('.ls', 0.3); enter('.toast', 2.8); move('.bt', [{ transform: 'none' }, { transform: 'scale(.88)' }, { transform: 'none' }], 5.2, 0.35)
  tick((t) => { const gone = ease((t - 2.2) / 0.5) * (1 - ease((t - 5.6) / 0.7)), row = $$('.pl')[1]; row.style.transform = `translateX(${gone * 112}%)`; row.style.opacity = 1 - gone; $('.ls').style.overflow = 'hidden'
    $('.tx').textContent = t < 5.6 ? T.undo.gone : T.undo.back; $('.bt').style.opacity = t < 5.6 ? 1 : 0; $('.toast').style.background = t < 5.6 ? '#071a1e' : '#0f7a55' })
})

scene('trial', 10, `<div class="stage"><div class="card" style="width:${W}px;padding:46px 52px"><div class="row" style="justify-content:space-between;margin-bottom:22px">${big(T.trial.head, 48)}<svg class="bx" width="130" height="110" viewBox="0 0 130 110"><path d="M15 42h100v60H15z" fill="#e4572e"/><path class="lid" d="M10 24h110v24H10z" fill="#c4471f"/><path d="M52 60h26v14H52z" fill="#fff"/></svg></div>${T.trial.rows.map(([x, n]) => `<div class="ck row" style="gap:28px;padding:24px 0;border-top:2px solid #d5dedb;font-size:42px;font-weight:700"><span style="flex:none;width:62px;height:62px;border-radius:50%;background:#0f7a55;display:grid;place-items:center">${TICK}</span><span style="flex:1">${x}</span><span style="color:#53686b;font-variant-numeric:tabular-nums">${n}</span></div>`).join('')}<div class="ok" style="margin-top:26px;border-radius:22px;background:#0f7a55;color:#fff;padding:30px 36px;font-size:42px;font-weight:800;text-align:center">${T.trial.ok}</div></div></div>`, ({ enter, tick, $ }) => {
  enter('.stage > .card', 0.3); enter('.ck', 1.8, { step: 0.75, from: 'translateX(-30px)', dur: 0.4 }); enter('.ok', 5.4, { from: 'scale(.9)' })
  tick((t) => ($('.lid').style.transform = `translate(0,${-16 * ease((t - 1) / 0.6)}px) rotate(${-9 * ease((t - 1) / 0.6)}deg)`))
})

scene('crowd', 10, `<div class="stage"><div class="card" style="width:${W}px;padding:44px 50px"><div class="row" style="justify-content:space-between;align-items:flex-end"><b class="n" style="font:800 128px/1 Anybody;font-stretch:110%;font-variant-numeric:tabular-nums"></b><span style="font-size:36px;color:#53686b;padding-bottom:14px">${T.crowd.unit}</span></div><svg class="dots" width="100%" height="${post ? 240 : tall ? 330 : 270}" viewBox="0 0 900 ${post ? 240 : tall ? 330 : 270}" style="margin:30px 0 34px">${range(post ? 176 : tall ? 242 : 198, (i) => `<circle cx="${20 + (i % 22) * 41}" cy="${15 + Math.floor(i / 22) * 30}" r="11"/>`)}</svg>${T.crowd.rows.map((x) => `<div class="row" style="gap:26px;margin-top:18px;font-size:34px;font-weight:700"><span style="width:230px">${x}</span><span style="flex:1;height:30px;border-radius:15px;background:#d5dedb;overflow:hidden"><i class="g" style="display:block;height:100%;transform-origin:left"></i></span></div>`).join('')}<div class="say" style="margin-top:38px;border-radius:22px;background:#0d5c63;color:#fff;padding:28px 34px;font-size:40px;font-weight:800">${T.crowd.end}</div></div></div>`, ({ enter, tick, $, $$ }) => {
  enter('.stage > .card', 0.3); enter('.say', 6.6, { from: 'scale(.92)' })
  tick((t) => { const k = clamp((t - 1.2) / 5), n = Math.round(2400 * k * k / 50) * 50, c = $$('.dots circle'); $('.n').textContent = n.toLocaleString(T.crowd.locale)
    c.forEach((e, i) => e.setAttribute('fill', i < c.length * k * k ? ['#e4572e', '#0f6e6e', '#c98a10', '#7a4fa3'][Math.floor(noise(i) * 4)] : '#d5dedb'))
    $$('.g').forEach((e, i) => { const v = [0.34, 0.22, 0.97][i] * k * k; e.style.transform = `scaleX(${v + 0.02})`; e.style.background = v > 0.8 ? '#c4261d' : '#0f7a55' }) })
})

const WAVE = range(54, (i) => `<span style="flex:1;border-radius:6px;background:#0f6e6e;height:${18 + 82 * noise(i, 9)}%"></span>`)
scene('doubles', 10, `<div class="stage"><div style="position:relative;width:${W}px;height:${post ? 720 : tall ? 900 : 780}px">${T.doubles.rows.map(([x, k], i) => `<div class="card db" style="position:absolute;left:0;right:0;top:${i * (post ? 244 : tall ? 300 : 258)}px;padding:30px 40px;border:8px solid transparent"><div class="row" style="justify-content:space-between;gap:20px"><b style="font-size:40px;overflow:hidden;white-space:nowrap;text-overflow:ellipsis">${x}</b><span class="k" style="font-size:31px;color:#53686b;white-space:nowrap;font-weight:700">${k}</span></div><div class="wv row" style="gap:6px;height:${post ? 84 : tall ? 120 : 92}px;margin-top:20px;align-items:center">${WAVE}</div></div>`).join('')}<div class="fin" style="position:absolute;left:0;right:0;top:${tall ? 330 : 300}px;text-align:center">${big(T.doubles.end, 50)}</div></div></div>`, ({ enter, move, tick, $$ }) => {
  enter('.db', 0.3, { step: 0.3 }); enter('.fin', 6.6)
  tick((t) => { const m = ease((t - 4.8) / 0.9), lit = t > 2.6; $$('.db').forEach((e, i) => { const best = i === 1; e.style.zIndex = best ? 3 : 1; e.style.top = `${(i * (post ? 244 : tall ? 300 : 258)) * (1 - m)}px`; e.style.borderColor = lit ? (best ? '#0f7a55' : '#c98a10') : 'transparent'; if (t > 1.5) e.style.opacity = best ? 1 : 1 - m })
    $$('.wv').forEach((w) => [...w.children].forEach((e, i) => (e.style.background = t > 1.8 && i / 54 < (t - 1.8) / 1.2 ? '#e4572e' : '#0f6e6e'))) })
})

scene('clean', 10, `<div class="stage" style="flex-direction:column;gap:44px">${['before', 'after'].map((k) => `<div class="card cn ${k}" style="width:${W}px;padding:38px 46px"><div class="row" style="justify-content:space-between">${big(T.clean[k], 46)}<b class="lab" style="font-size:33px;color:${k === 'before' ? '#c4261d' : '#0f7a55'}">${T.clean[`${k}Say`]}</b></div><div class="wv row" style="gap:7px;height:${post ? 190 : tall ? 250 : 200}px;margin-top:24px;align-items:center">${range(58, () => `<span style="flex:1;border-radius:6px;background:${k === 'before' ? '#9aa9a7' : '#0f7a55'}"></span>`)}</div></div>`).join('')}</div>`, ({ enter, tick, $$ }) => {
  enter('.before', 0.3); enter('.after', 2.6)
  const talk = (i) => (i % 15 < 11 ? 0.35 + 0.65 * noise(i, 3) : 0), who = (i) => (Math.floor(i / 15) % 2 ? 0.3 : 1)
  tick((t) => $$('.cn').forEach((c, j) => [...c.querySelectorAll('.wv span')].forEach((e, i) => { const s = clamp((t - (j ? 3 : 0.8)) * 26 - i * 0.6), v = j ? talk(i) * 0.86 + 0.03 : talk(i) * who(i) + 0.13 + 0.09 * noise(i, Math.floor(t * 12)); e.style.height = `${Math.min(1, v) * 100 * s}%` })))
})

const PIN = (c) => `<svg width="88" height="106" viewBox="0 0 24 29"><path d="M12 0a11 11 0 0 0-11 11c0 8 11 18 11 18s11-10 11-18A11 11 0 0 0 12 0z" fill="${c}"/><circle cx="12" cy="11" r="4.500" fill="#fff"/></svg>`
scene('areas', 10, `<div class="stage" style="flex-direction:column;gap:34px"><div class="card all row" style="width:${W}px;padding:30px 44px;gap:28px;justify-content:center"><span style="display:flex;gap:28px;align-items:center">${mark(84)}${big(T.areas.one, 46)}</span></div>${T.areas.rows.map(([x, y], i) => `<div class="card ar row" style="width:${W}px;padding:34px 44px;gap:36px">${PIN(['#e4572e', '#0f6e6e', '#7a4fa3'][i])}<div style="flex:1"><div style="font-size:36px;color:#53686b;font-weight:700">${x}</div><div class="ad" style="margin-top:8px">${big(y, 48)}</div></div>${bars(6, 12, 84, ['#e4572e', '#0f6e6e', '#7a4fa3'][i], 7)}</div>`).join('')}</div>`, ({ enter, tick, $$ }) => {
  enter('.all', 0.3); enter('.ar', 1, { step: 0.3 }); enter('.ad', 2.6, { step: 0.7, from: 'translateX(40px)' })
  const b = $$('.bars').map((e) => dance([...e.children]))
  tick((t) => b.forEach((f, i) => f(t + i * 3)))
})

scene('codec', 10, `<div class="stage" style="flex-direction:column;gap:40px">${T.codec.rows.map(([x, n], i) => `<div class="cd" style="width:${W}px">${screen(`<div style="position:absolute;inset:0">${NINA().replace('xMidYMax slice', 'xMidYMax meet')}</div><div style="position:absolute;left:28px;top:28px">${tag(x, i ? '#0f7a55' : '#14272a')}</div>`, post ? 270 : tall ? 370 : 290)}<div class="row" style="gap:28px;margin-top:24px"><span style="flex:1;height:44px;border-radius:22px;background:#ffffff22;overflow:hidden"><i class="w" data-n="${n}" style="display:block;height:100%;border-radius:22px;background:${i ? '#8fd6c4' : '#e4572e'}"></i></span><b class="v" data-n="${n}" style="font:800 46px/1 Anybody;width:250px;text-align:right;font-variant-numeric:tabular-nums;white-space:nowrap"></b></div></div>`).join('')}</div>`, ({ enter, tick, $$ }) => {
  enter('.cd', 0.3, { step: 0.4 })
  $$('.person').forEach((e) => tick(talks(e, 0, () => true)))
  tick((t) => { const k = ease((t - 1.6) / 1.8); $$('.w').forEach((e) => (e.style.width = `${k * e.dataset.n}%`)); $$('.v').forEach((e) => (e.textContent = `${Math.round(k * e.dataset.n)}%`)) })
})

scene('month', 11, `<div class="stage"><div class="card pg" style="width:${W}px;padding:46px 52px"><div class="row" style="justify-content:space-between">${big(T.month.head, 56)}${mark(90)}</div><div class="row" style="gap:28px;margin:34px 0">${T.month.facts.map(([n, x]) => `<div class="fc" style="flex:1;background:#e8efed;border-radius:22px;padding:26px 28px"><b class="num" data-n="${n}" style="font:800 64px/1 Anybody;font-stretch:108%;font-variant-numeric:tabular-nums"></b><div style="font-size:31px;color:#53686b;margin-top:8px">${x}</div></div>`).join('')}</div><div class="row" style="height:${tall ? 230 : 180}px;align-items:flex-end;gap:9px">${range(31, (i) => `<span class="d" style="flex:1;border-radius:7px 7px 0 0;background:${[5, 12, 19, 26].includes(i) ? '#e4572e' : '#0f6e6e'};height:${28 + 30 * noise(i, 4) + ([5, 12, 19, 26].includes(i) ? 40 : 0)}%;transform-origin:bottom"></span>`)}</div><div class="try row" style="margin-top:34px;gap:26px;border-radius:22px;background:#fff1d0;padding:26px 32px;font-size:37px;font-weight:700"><svg width="58" height="58" viewBox="0 0 24 24" fill="none" stroke="#c98a10" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="M9 18h6M10 21h4M8 14a6 6 0 1 1 8 0c-.8.800-1 1.600-1 2.500H9c0-.9-.2-1.700-1-2.500z"/></svg>${T.month.tip}</div><div class="row snd" style="margin-top:28px;gap:20px">${T.month.to.map((x, i) => tag(x, ['#0d5c63', '#2f6fb0', '#7a4fa3'][i])).join('')}</div></div></div>`, ({ enter, move, tick, $$ }) => {
  enter('.pg', 0.3); enter('.fc', 0.9, { step: 0.25 }); move('.d', [{ transform: 'scaleY(0)' }, { transform: 'none' }], 1.8, 0.5, SMOOTH, { step: 0.05 }); enter('.try', 4.4); enter('.snd > span', 5.8, { step: 0.35, from: 'scale(.7)' })
  tick((t) => $$('.num').forEach((e, i) => (e.textContent = Math.round(+e.dataset.n * ease((t - 1 - i * 0.25) / 1.6)).toLocaleString(T.month.locale))))
})

const CAST = (c, w) => `<svg width="${w}" height="${w}" viewBox="0 0 24 24" fill="none" stroke="${c}" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M2 8V6a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2h-6M2 12a8 8 0 0 1 8 8M2 16a4 4 0 0 1 4 4M2 20h.01"/></svg>`
scene('cast', 10, `<div class="stage" style="gap:${tall ? 50 : 60}px;${tall ? 'flex-direction:column' : ''}"><div class="phone ph" style="width:${tall ? 520 : 400}px;height:${post ? 430 : tall ? 560 : 760}px;background:#0d5c63;padding:${tall ? 36 : 44}px;color:#fff;text-align:center;display:flex;flex-direction:column;align-items:center;justify-content:center;gap:${post ? 12 : tall ? 20 : 30}px">${cover('sunday', post ? 150 : tall ? 220 : 270)}${big(tracks[4].title, 40)}<span class="ic" style="width:120px;height:120px;border-radius:50%;display:grid;place-items:center">${CAST('#fff', 66)}</span></div><div style="display:flex;flex-direction:${tall ? 'row' : 'column'};gap:44px;align-items:center"><div class="tv" style="width:${tall ? 560 : 540}px;height:${tall ? 330 : 320}px;border-radius:24px;background:#06171a;border:12px solid #14272a;display:grid;place-items:center;box-shadow:0 30px 80px #0007"><div class="in row" style="gap:28px">${cover('sunday', 170)}<div style="width:${tall ? 250 : 240}px"><div style="font-size:30px;color:#8fd6c4;font-weight:700;margin-bottom:8px">${T.cast.tv}</div>${big(tracks[4].title, 36)}</div></div></div><div class="sp" style="width:${tall ? 250 : 540}px;height:${tall ? 330 : 250}px;border-radius:40px;background:#e8efed;color:#14272a;display:grid;place-items:center;align-content:center;gap:16px;box-shadow:0 30px 80px #0005"><svg width="130" height="130" viewBox="0 0 100 100"><circle cx="50" cy="50" r="46" fill="#14272a"/><circle class="cone" cx="50" cy="50" r="30" fill="#2c7a78"/><circle cx="50" cy="50" r="9" fill="#ffd166"/></svg><b style="font-size:34px">${T.cast.speaker}</b></div></div></div>`, ({ enter, move, tick, $ }) => {
  enter('.ph', 0.3); enter('.tv', 0.7); enter('.sp', 1); move('.ic', [{ transform: 'none' }, { transform: 'scale(.85)' }, { transform: 'none' }], 2.6, 0.35)
  tick((t) => { const on = ease((t - 3) / 0.6), s = ease((t - 5) / 0.6); $('.ic').style.background = t > 2.8 ? '#e4572e' : '#ffffff22'; $('.in').style.opacity = on; $('.tv').style.borderColor = on > 0.5 ? '#8fd6c4' : '#14272a'; $('.sp').style.opacity = 0.45 + 0.55 * s; $('.cone').style.transform = `scale(${1 + 0.12 * s * Math.abs(Math.sin(t * 9))})`; $('.cone').style.transformOrigin = '50px 50px' })
})

scene('light', 8, `<div class="stage" style="flex-direction:column;gap:44px">${T.light.facts.map((x) => `<div class="fact card" style="width:${tall ? 900 : 940}px;padding:40px 50px;display:flex;align-items:center;gap:44px"><div class="big" data-n="${x[0]}" data-u="${x[1]}" style="font:800 120px/1 Anybody;font-stretch:115%;color:#0d5c63;width:${tall ? 400 : 420}px;white-space:nowrap"></div><div style="flex:1;font-size:36px;line-height:1.3;font-weight:600">${x[2]}</div></div>`).join('')}</div>`, ({ enter, tick, $$ }) => {
  enter('.fact', 0.5, { step: 0.6 })
  tick((t) => $$('.big').forEach((e, i) => (e.innerHTML = `${Math.round(e.dataset.n * ease((t - 0.7 - i * 0.6) / 1.4))}<span style="font-size:56px"> ${e.dataset.u}</span>`)))
})

const hello = ['English', 'Italiano', 'Español', 'Français', 'Deutsch', 'Português', 'Polski', 'Română', 'Русский', 'Українська', 'Türkçe', 'Nederlands', '中文', '日本語', 'Napulitano', 'Barese', 'Vèneto']
scene('languages', 8, `<div class="stage"><div class="cloud" style="position:relative;width:${tall ? 940 : 1040}px;height:${tall ? 1050 : 780}px;border-radius:30px;overflow:hidden">${['light', 'dark'].map((m) => `<div class="${m}" style="position:absolute;inset:0;padding:50px;display:flex;flex-wrap:wrap;gap:${tall ? 26 : 24}px;align-content:center;justify-content:center;background:${m === 'light' ? 'var(--paper)' : '#0e1b1e'};color:${m === 'light' ? 'var(--ink)' : '#e6efed'}">${hello.map((x, i) => `<span class="hi" style="font:800 ${[42, 50, 38, 46][i % 4] + (tall ? 8 : 0)}px/1 Anybody, 'Noto Sans CJK SC', 'Noto Sans CJK JP';font-stretch:115%;padding:22px 26px;border-radius:20px;background:${m === 'light' ? '#dbe5e1' : '#1b3135'}">${x}</span>`).join('')}</div>`).join('')}</div></div>`, ({ enter, move, el }) => {
  enter('.cloud', 0.3); for (const m of ['.light', '.dark']) enter([...el.querySelectorAll(m + ' .hi')], 0.6, { step: 0.1, from: 'scale(.5)', dur: 0.4 })
  move('.dark', [{ clipPath: 'inset(0 0 0 100%)' }, { clipPath: 'inset(0 0 0 0)' }], 3.8, 1.2, 'ease-in-out')
})

scene('outro', 8, `<div style="display:grid;place-items:center">${mark(260)}<h1 style="margin-top:60px;font-size:${tall ? 92 : 104}px">${T.outro.title}</h1><p style="font-size:${tall ? 42 : 50}px;margin-top:34px;color:var(--soft)">${T.outro.text}</p><div class="lamp" style="margin-top:60px;font-size:${tall ? 36 : 48}px;padding:30px 40px;font-stretch:105%">github.com/BranchScope/openregia</div></div>`, ({ enter, move }) => {
  enter('.mark', 0.2, { from: 'scale(.4)' }); enter('h1', 0.5); enter('p', 0.8); enter('.lamp', 1.2, { from: 'scale(.8)' })
  move('.lamp', [{ boxShadow: '0 0 0 0 #e0352b00' }, { boxShadow: '0 0 90px 10px #e0352b99' }], 1.9, 0.9, 'ease-in-out', { times: 5, back: true })
}, true)

// ------------------------------------------------------------------ the strip at the bottom: the video is a playlist of its own

const SPEED = tall ? 46 : 62, HEAD = tall ? 340 : 600
const strip = h(`<div class="strip"><div class="tape" style="position:absolute;inset:0">${scenes.map((s) => `<b style="left:${s.start * SPEED}px;width:${s.seconds * SPEED - 6}px">${T[s.id].tab}</b>`).join('')}</div><i></i></div>`)
document.body.append(strip)
// The last scene stays on screen until the end.
scenes.at(-1).moves.splice(0, 1).forEach((a) => a.cancel())

window.seek = (t) => {
  for (const s of scenes) {
    const at = t - s.start, on = at >= 0 && at < s.seconds
    s.el.style.display = on ? 'flex' : 'none'
    if (!on) continue
    for (const a of s.moves) a.currentTime = at * 1000
    for (const f of s.ticks) f(at)
  }
  strip.firstChild.style.transform = `translateX(${HEAD - t * SPEED}px)`
}
window.length_ = length
window.starts = Object.fromEntries(scenes.map((s) => [s.id, s.start]))
await document.fonts.ready
seek(Number(q.get('t') ?? 0))
window.ready = true
