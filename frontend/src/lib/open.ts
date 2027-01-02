import { useEffect } from 'react'
import { useSearchParams } from 'react-router'

/** An address with ?open=ID opens that one, in a page where each thing opens in a window. */
export function useOpen<T extends { id: number }>(rows: T[] | undefined, open: (x: T) => void) {
  const [sp, setSp] = useSearchParams()
  const id = Number(sp.get('open'))
  useEffect(() => {
    if (!id || !rows) return
    const x = rows.find((r) => r.id === id)
    if (x) open(x)
    setSp((p) => (p.delete('open'), p), { replace: true }) // going back, it stays closed
  }, [id, !rows]) // eslint-disable-line
}
