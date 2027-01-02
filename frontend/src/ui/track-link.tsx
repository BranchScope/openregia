import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { t } from '@/lib/i18n'
import { useStation } from '@/lib/station'

/** The name of a track, that leads to everything about it: by its number in the library or, for what the history remembers, by its song. */
export function TrackLink({ of, children, className = '' }: { of: number | string | null | undefined; children: ReactNode; className?: string }) {
  const s = useStation()
  if (!of) return <>{children}</>
  return (
    <Link to={s.link(`music/track/${of}`)} title={t('everything_about_this_track')} className={`hover:underline ${className}`}>
      {children}
    </Link>
  )
}
