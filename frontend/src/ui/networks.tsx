import { useReducer } from 'react'
import { t } from '@/lib/i18n'
import type { Mixer } from '@/lib/mixer'
import { lineHeld } from '@/lib/mixer'

/** The show by two networks at once, and whether there really are two. */
export function TwoNetworks({ mixer, m }: { mixer: () => Mixer; m: Mixer | null }) {
  const [, draw] = useReducer((n: number) => n + 1, 0)
  const live = m?.state === 'live'
  if (!('RTCPeerConnection' in window) || (live ? !m.line : !(m?.held ?? lineHeld()))) return null // without a reserve there is nothing to put together
  const on = m?.roads ?? localStorage.getItem('regia-roads') === '1'
  const n = m?.line?.networks ?? 0
  return (
    <div className="grid max-w-[60ch] gap-1 text-sm">
      <label className="flex w-fit items-center gap-2.5">
        <input
          type="checkbox"
          className="size-4 accent-white"
          checked={on}
          onChange={(e) => {
            mixer().setRoads(e.target.checked)
            draw()
          }}
        />
        {t('two_networks_at_once')}
      </label>
      {on && (
        <p role="status" className="leading-snug">
          {!live ? t('two_networks_need') : n > 1 ? t('two_networks_are_on') : n === 1 && m?.line?.on ? t('only_one_network_works') : t('looking_for_a_second_network')}
        </p>
      )}
    </div>
  )
}
