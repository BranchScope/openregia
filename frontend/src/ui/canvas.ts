import { useEffect, useRef } from 'react'

/** A drawing that is done again at every change, sharp on every screen, in the color of the text. */
export function useCanvas(w: number, h: number, draw: (g: CanvasRenderingContext2D) => void) {
  const ref = useRef<HTMLCanvasElement>(null)
  useEffect(() => {
    const c = ref.current
    if (!c || !w) return
    const id = requestAnimationFrame(() => {
      const r = devicePixelRatio || 1
      if (c.width !== Math.round(w * r) || c.height !== Math.round(h * r)) Object.assign(c, { width: Math.round(w * r), height: Math.round(h * r) })
      const g = c.getContext('2d')!
      g.setTransform(r, 0, 0, r, 0, 0)
      g.clearRect(0, 0, w, h)
      g.fillStyle = g.strokeStyle = getComputedStyle(c).color
      draw(g)
    })
    return () => cancelAnimationFrame(id)
  })
  return ref
}

