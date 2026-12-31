import { useEffect } from 'react'
import { useNavigate } from 'react-router'
import { confirm } from '@/ui'
import { useStay } from './awake'
import { back } from './back'
import { t } from './i18n'

const step = () => (history.state as { idx?: number } | null)?.idx ?? 0

/** Asks before going to another page with something not saved yet: from a link, with the back button, or closing the window. */
export function useLeave(dirty: boolean) {
  const navigate = useNavigate()
  useStay(dirty)
  useEffect(() => {
    if (!dirty) return
    const here = location.pathname
    const from = step()
    let quiet = 0 // moves of ours, that nobody has to hear about
    let asking = false
    const ask = (go: () => void) => {
      if (asking) return
      asking = true
      void confirm({ title: t('leave_without_saving'), action: t('leave'), danger: true }).then((ok) => {
        asking = false
        if (ok) go()
      })
    }
    const click = (e: MouseEvent) => {
      const a = (e.target as Element).closest?.<HTMLAnchorElement>('a[href]')
      if (!a || e.button || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || (a.target && a.target !== '_self') || a.origin !== location.origin || a.pathname === here || a.hasAttribute('download')) return
      e.preventDefault()
      e.stopPropagation()
      ask(() => void navigate(a.pathname + a.search + a.hash))
    }
    back.ask = (e) => {
      if (quiet) {
        quiet--
        return e.stopImmediatePropagation()
      }
      if (location.pathname === here) return
      e.stopImmediatePropagation() // the router has not seen it: first back to this page, then the question
      const by = step() - from
      quiet++
      history.go(-by)
      ask(() => {
        back.ask = undefined
        history.go(by)
      })
    }
    document.addEventListener('click', click, true)
    return () => {
      document.removeEventListener('click', click, true)
      back.ask = undefined
    }
  }, [dirty, navigate])
}
