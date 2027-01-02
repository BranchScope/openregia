import { Glasses } from 'lucide-react'
import { Suspense, useState } from 'react'
import { t } from '@/lib/i18n'
import { later } from '@/lib/later'
import { cx } from '@/ui'

const EaseDialog = later<{ onClose: () => void }>(() => import('./easy-dialog'), 'EaseDialog')

/** Opens the choices that make the pages easier to read. first: the one that who uses the keyboard meets before everything else. */
export function EaseButton({ first }: { first?: boolean }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <button
        type="button"
        aria-haspopup="dialog"
        className={cx(first ? 'fixed top-2 left-2 z-50 rounded-ctl bg-brand px-4 py-2 text-sm font-semibold text-on-brand not-focus:sr-only' : 'inline-flex min-h-10 cursor-pointer items-center gap-1.5 underline underline-offset-4')}
        onClick={() => setOpen(true)}
      >
        {!first && <Glasses className="size-4 shrink-0" />}
        {t('easy_to_read')}
      </button>
      {open && (
        <Suspense fallback={null}>
          <EaseDialog onClose={() => setOpen(false)} />
        </Suspense>
      )}
    </>
  )
}
