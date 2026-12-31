import { useEffect, useState } from 'react'
import { toast } from '@/ui'
import { t } from './i18n'

interface Offer extends Event {
  prompt: () => Promise<unknown>
}
/** Puts this page among the apps of the phone. Nothing where it is one already, or where the browser cannot. */
export function useInstall() {
  const [offer, setOffer] = useState<Offer | null>(null)
  useEffect(() => {
    const come = (e: Event) => (e.preventDefault(), setOffer(e as Offer))
    const gone = () => setOffer(null)
    addEventListener('beforeinstallprompt', come)
    addEventListener('appinstalled', gone)
    return () => {
      removeEventListener('beforeinstallprompt', come)
      removeEventListener('appinstalled', gone)
    }
  }, [])
  if (offer) return () => void offer.prompt().then(() => setOffer(null))
  // iPhones never offer it: whoever has one must be told where it is
  const apple = /iPhone|iPad/.test(navigator.userAgent) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1)
  if (apple && !matchMedia('(display-mode: standalone)').matches) return () => toast(t('share_then_add_to_home_screen'))
}
