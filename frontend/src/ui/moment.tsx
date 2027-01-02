import { useEffect, useState } from 'react'
import { moment, seconds } from '@/lib/reel'
import { Input } from '.'

/** A moment or a length, written as 1:02.5. What makes no sense goes back to what it was. */
export function Moment({ value, onValue, digits = 2, ...p }: { value: number; onValue: (v: number) => void; digits?: number; id?: string; disabled?: boolean; 'aria-describedby'?: string }) {
  const [text, setText] = useState(moment(value, digits))
  useEffect(() => setText(moment(value, digits)), [value, digits])
  const done = () => {
    const v = seconds(text)
    if (v === null) return setText(moment(value, digits))
    if (Math.abs(v - value) > 0.4 * 10 ** -digits) onValue(v)
  }
  return <Input {...p} className="num" value={text} inputMode="decimal" onChange={(e) => setText(e.target.value)} onBlur={done} onKeyDown={(e) => e.key === 'Enter' && (e.preventDefault(), done())} />
}
