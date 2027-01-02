import { Link } from 'react-router'
import { date, hour } from '@/lib/format'
import { rich } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import { Notice } from '.'

/** On the pages that a special period changes: what is written there is not what holds now. */
export function SeasonNote({ part }: { part: 'playlists' | 'clocks' | 'djs' | 'theme' }) {
  const s = useStation()
  const tz = s.overview?.station.timezone
  const on = s.overview?.seasons.filter((x) => x.parts.includes(part)) ?? []
  if (!on.length) return null
  return (
    <Notice tone="brand">
      {on.map((x) => (
        <p key={x.id}>
          {rich('name_decides_here_until', {
            name: (
              <Link className="font-semibold underline" to={s.link('schedule/seasons')}>
                {x.name}
              </Link>
            ),
            day: `${date(x.to, { day: 'numeric', month: 'long', timeZone: tz })}, ${hour(x.to, tz)}`,
          })}
        </p>
      ))}
    </Notice>
  )
}
