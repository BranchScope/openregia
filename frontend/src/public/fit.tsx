import { useLayoutEffect, useRef, useState } from 'react'
import { cx } from '@/ui'

interface Line {
  text: string
  size: number
  wdth?: number
}
/** Words, or single characters in the languages that write without spaces. */
const pieces = (s: string) =>
  s
    .trim()
    .split(/\s+/)
    .flatMap((w) => (/[\u3040-\u30ff\u3400-\u9fff]/.test(w) ? Array.from(w, (c, i) => ({ s: c, glue: i > 0 })) : [{ s: w, glue: false }]))
/** The height of a line: the characters of many languages fill it all, or have marks above and below. */
const lineOf = (s: string) => (/[^\u0000-\u024f\u0370-\u052f\u2000-\u22ff]/.test(s) ? 1.08 : 0.88)

function fit(el: HTMLElement, text: string, W: number, H: number, stretch?: [number, number]): Line[] {
  const probe = document.createElement('span')
  probe.style.cssText = 'position:absolute;visibility:hidden;white-space:nowrap;font-size:100px'
  el.append(probe)
  const width = (s: string, w?: number) => {
    probe.style.fontVariationSettings = w ? `'wdth' ${w}` : ''
    probe.textContent = s
    return probe.offsetWidth / 100 || 0.01
  }
  const [lo, hi] = stretch ?? [undefined, undefined]
  const line = lineOf(text)
  const words = pieces(text).map((p) => ({ ...p, w: width(p.s, lo) + (p.glue ? 0 : 0.2) }))
  let best: Line[] = []
  let most = -1
  const cost = words.length > 24 ? 9 : 6
  for (let n = 1; n <= Math.min(cost, words.length); n++) {
    // The most even way to split the words on n lines.
    let a = Math.max(...words.map((w) => w.w))
    let b = words.reduce((s, w) => s + w.w, 0)
    const split = (cap: number) => {
      const out: string[] = []
      let at = Infinity
      for (const w of words) {
        if (at + w.w > cap) {
          out.push(w.s)
          at = w.w
        } else {
          out[out.length - 1] += (w.glue ? '' : ' ') + w.s
          at += w.w
        }
      }
      return out
    }
    for (let i = 0; i < 14; i++) {
      const m = (a + b) / 2
      if (split(m).length <= n) b = m
      else a = m
    }
    const lines = split(b + 0.001)
    if (lines.length !== n) continue
    let area = 0
    const out = lines.map((s) => {
      const [min, max] = [width(s, lo), stretch ? width(s, hi) : width(s)]
      const size = Math.min(H / n / line, W / min)
      if (!stretch) return ((area += size * size * min), { text: s, size })
      if (size * max <= W) return ((area += size * size * max), { text: s, size, wdth: hi })
      // Two steps are enough: the width of letters grows almost evenly along the axis.
      let wdth = lo! + ((W / size - min) / (max - min)) * (hi! - lo!)
      const got = width(s, wdth)
      wdth = Math.max(lo!, Math.min(hi!, wdth + ((W / size - got) / (max - min)) * (hi! - lo!)))
      const end = width(s, wdth) * size
      area += size * W
      return { text: s, size: end > W ? (size * W) / end : size, wdth }
    })
    if (area > most * 1.04) [most, best] = [area, out]
  }
  probe.remove()
  return best
}

/** A title as big as its space allows: every line is stretched or narrowed until it fills the width. */
export function Fit({ text, stretch, high, className }: { text: string; stretch?: [number, number]; high: (width: number) => number; className?: string }) {
  const box = useRef<HTMLParagraphElement>(null)
  const [lines, setLines] = useState<Line[]>([])
  useLayoutEffect(() => {
    const el = box.current!
    let last = 0
    const work = (again = false) => {
      const W = el.clientWidth
      if (!W || (W === last && !again)) return
      last = W
      setLines(fit(el, text, W - 2, high(W), stretch))
    }
    work(true)
    const o = new ResizeObserver(() => work())
    o.observe(el)
    const loaded = () => work(true)
    document.fonts.addEventListener('loadingdone', loaded)
    return () => {
      o.disconnect()
      document.fonts.removeEventListener('loadingdone', loaded)
    }
  }, [text, stretch?.[0], stretch?.[1]]) // eslint-disable-line
  return (
    <p ref={box} className={cx('relative', className)}>
      <span className="sr-only">{text}</span>
      {lines.map((l, i) => (
        <span key={i} aria-hidden className="block whitespace-nowrap" style={{ fontSize: l.size, lineHeight: lineOf(text), fontVariationSettings: l.wdth ? `'wdth' ${l.wdth.toFixed(1)}` : undefined }}>
          {l.text}
        </span>
      ))}
    </p>
  )
}
