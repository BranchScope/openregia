import { X, Search, Check, ChevronRight, Disc3, Copy, Loader2, Inbox } from 'lucide-react'
import { Children, cloneElement, useCallback, useEffect, useId, useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react'
import type { ButtonHTMLAttributes, ComponentProps, InputHTMLAttributes, ReactElement, ReactNode, SelectHTMLAttributes } from 'react'
import { createPortal } from 'react-dom'
import { Link, NavLink } from 'react-router'
import { locale, t } from '@/lib/i18n'
import { changed, here } from '@/lib/api'
import { putBack } from '@/lib/undo'
import { useScale } from '@/lib/size'

const narrow = matchMedia('(width < 40rem)')
/** True on phones, for what cannot be arranged with styles alone. */
export const useNarrow = () =>
  useSyncExternalStore(
    (f) => {
      narrow.addEventListener('change', f)
      return () => narrow.removeEventListener('change', f)
    },
    () => narrow.matches,
  )

export const cx = (...c: (string | false | null | undefined)[]) => c.filter(Boolean).join(' ')

// ---------------------------------------------------------------- buttons

type Variant = 'primary' | 'soft' | 'plain' | 'danger' | 'lamp'
const variants: Record<Variant, string> = {
  primary: 'bg-brand text-on-brand hover:opacity-90',
  soft: 'border border-line bg-surface text-ink hover:bg-sunken',
  plain: 'text-ink hover:bg-sunken',
  danger: 'text-lamp hover:bg-lamp-soft',
  lamp: 'bg-[#c9281e] text-white hover:opacity-90',
}
export const btn = (v: Variant = 'soft', small = false) =>
  cx(
    'inline-flex shrink-0 items-center justify-center gap-2 rounded-ctl font-semibold whitespace-nowrap transition disabled:opacity-50 aria-disabled:cursor-default aria-disabled:opacity-50',
    small ? 'min-h-8 px-2.5 py-1 text-note' : 'min-h-10 px-4 py-2 text-sm',
    variants[v],
  )

export function Button({
  variant = 'soft',
  small,
  busy,
  icon,
  className,
  children,
  ...p
}: ButtonHTMLAttributes<HTMLButtonElement> & { variant?: Variant; small?: boolean; busy?: boolean; icon?: ReactNode }) {
  return (
    // While it works it only stops answering: a button that is turned off loses the focus, and who uses the keyboard starts again from the top.
    <button type="button" {...p} aria-disabled={busy || p['aria-disabled']} onClick={busy ? (e) => e.preventDefault() : p.onClick} className={cx(btn(variant, small), className)}>
      {busy ? <Loader2 className="size-4 animate-spin" /> : icon}
      {children}
    </button>
  )
}

export function IconButton({ label, className, children, ...p }: ButtonHTMLAttributes<HTMLButtonElement> & { label: string }) {
  return (
    <button type="button" aria-label={label} title={label} {...p} className={cx('inline-grid size-9 shrink-0 place-items-center rounded-ctl text-muted transition hover:bg-sunken hover:text-ink disabled:opacity-40', className)}>
      {children}
    </button>
  )
}

export const LinkButton = ({ to, variant = 'soft', small, children, icon }: { to: string; variant?: Variant; small?: boolean; children: ReactNode; icon?: ReactNode }) => (
  <Link to={to} className={btn(variant, small)}>
    {icon}
    {children}
  </Link>
)

// ---------------------------------------------------------------- fields

/** The fields and the titles say their name on the page too: this is how the search of the settings finds them (lib/reveal.ts). */
const name = (x: ReactNode) => (typeof x === 'string' ? x : undefined)

export function Field({ label, help, error, children, className }: { label: ReactNode; help?: ReactNode; error?: string; children: ReactElement<any>; className?: string }) {
  const id = useId()
  return (
    // Flex, not grid: Safari lays out a grid inside a grid inside a grid many times over, and long forms took half a second.
    <div data-set={name(label)} className={cx('flex flex-col gap-1.5', className)}>
      <label htmlFor={id} className="text-sm font-semibold">
        {label}
      </label>
      {cloneElement(children, { id, 'aria-describedby': help || error ? id + 'h' : undefined, 'aria-invalid': !!error || undefined })}
      {(error || help) && (
        <p id={id + 'h'} className={cx('text-note leading-snug', error ? 'text-lamp' : 'text-muted')}>
          {error || help}
        </p>
      )}
    </div>
  )
}
// data-first: a dialog opens after React has given the focus, and has to give it again.
export const Input = ({ className, ...p }: InputHTMLAttributes<HTMLInputElement>) => <input {...p} data-first={p.autoFocus || undefined} className={cx('ctl', className)} />
export const Textarea = ({ className, ...p }: ComponentProps<'textarea'>) => <textarea rows={3} {...p} data-first={p.autoFocus || undefined} className={cx('ctl', className)} />
export const Select = ({ className, ...p }: SelectHTMLAttributes<HTMLSelectElement>) => <select {...p} data-first={p.autoFocus || undefined} className={cx('ctl', className)} />

/** A list of names: each one is added with Enter, or by leaving the field, so that nothing written is lost. */
export function Names({ value, onChange, add, id, ...p }: { value: string[]; onChange: (v: string[]) => void; add: string; id?: string; 'aria-describedby'?: string }) {
  const [text, setText] = useState('')
  const input = useRef<HTMLInputElement>(null)
  const put = () => {
    const name = text.trim()
    if (name && !value.some((x) => x.toLowerCase() === name.toLowerCase())) onChange([...value, name])
    setText('')
  }
  return (
    <div className="ctl flex h-auto! min-h-10 flex-wrap items-center gap-1.5 py-1.5! focus-within:border-brand" onClick={() => input.current?.focus()}>
      {value.map((x, i) => (
        <span key={x} className="flex min-w-0 items-center gap-0.5 rounded-full bg-brand-soft py-0.5 pr-0.5 pl-2.5 text-sm font-semibold text-brand-ink">
          <span className="truncate">{x}</span>
          <button type="button" className="grid size-6 shrink-0 place-items-center rounded-full hover:bg-brand/15" aria-label={t('remove_name', { name: x })} onClick={() => onChange(value.filter((_, j) => j !== i))}>
            <X className="size-3.5" />
          </button>
        </span>
      ))}
      <input
        {...p}
        ref={input}
        id={id}
        className="min-w-32 flex-1 bg-transparent py-0.5 outline-none"
        placeholder={value.length ? add : undefined}
        value={text}
        onChange={(e) => setText(e.target.value)}
        onBlur={put}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && text.trim()) {
            e.preventDefault()
            put()
          } else if (e.key === 'Backspace' && !text && value.length) onChange(value.slice(0, -1))
        }}
      />
    </div>
  )
}

/** Optional number: empty means "automatic". */
export function NumberInput({ value, onValue, unit, ...p }: Omit<InputHTMLAttributes<HTMLInputElement>, 'value'> & { value: number | null | undefined; onValue: (v: number | null) => void; unit?: string }) {
  const [text, setText] = useState(value == null ? '' : String(value))
  const last = useRef(value)
  useEffect(() => {
    if (value !== last.current) {
      last.current = value
      setText(value == null ? '' : String(value))
    }
  }, [value])
  return (
    <div className="relative">
      <input
        {...p}
        inputMode="decimal"
        className={cx('ctl num', unit && 'pr-14')}
        value={text}
        onChange={(e) => {
          setText(e.target.value)
          const n = parseFloat(e.target.value.replace(',', '.'))
          const v = e.target.value.trim() === '' || isNaN(n) ? null : n
          last.current = v
          onValue(v)
        }}
      />
      {unit && <span className="pointer-events-none absolute inset-y-0 right-3 grid place-items-center text-note text-muted">{unit}</span>}
    </div>
  )
}

export function Switch({ checked, onChange, label, help, disabled }: { checked: boolean; onChange: (v: boolean) => void; label: ReactNode; help?: ReactNode; disabled?: boolean }) {
  return (
    <label data-set={name(label)} className={cx('relative flex items-start gap-3 py-1', disabled && 'opacity-60')}>
      <input type="checkbox" role="switch" className="peer sr-only" checked={checked} disabled={disabled} onChange={(e) => onChange(e.target.checked)} />
      <span className="mt-0.5 h-5.5 w-10 shrink-0 rounded-full border border-line bg-sunken p-[3px] transition peer-checked:border-brand peer-checked:bg-brand peer-focus-visible:outline-2 peer-focus-visible:outline-offset-2 peer-focus-visible:outline-brand [&>i]:block [&>i]:size-3.5 [&>i]:rounded-full [&>i]:bg-muted [&>i]:transition peer-checked:[&>i]:translate-x-4.5 peer-checked:[&>i]:bg-on-brand">
        <i />
      </span>
      <span className="grid gap-0.5">
        <span className="text-sm font-semibold">{label}</span>
        {help && <span className="text-note leading-snug text-muted">{help}</span>}
      </span>
    </label>
  )
}

export const Checkbox = ({ checked, onChange, label, mixed, disabled }: { checked: boolean; mixed?: boolean; onChange: (v: boolean) => void; label: string | ReactNode; disabled?: boolean }) => {
  const ref = useRef<HTMLInputElement>(null)
  useEffect(() => {
    if (ref.current) ref.current.indeterminate = !!mixed
  }, [mixed])
  return (
    // In a table there is only the box: the room around it answers too, or a finger misses it.
    <label data-set={name(label)} className="flex items-center gap-2.5 text-sm has-[>.sr-only]:-m-2.5 has-[>.sr-only]:w-fit has-[>.sr-only]:gap-0 has-[>.sr-only]:p-2.5">
      <input ref={ref} type="checkbox" className="size-4.25 shrink-0 accent-(--c-brand)" checked={checked} disabled={disabled} onChange={(e) => onChange(e.target.checked)} />
      {typeof label === 'string' ? <span>{label}</span> : label}
    </label>
  )
}

/** Choice among a few options, each one explained. */
export function Choice<T extends string>({ value, onChange, options, columns = 1, name }: { value: T; onChange: (v: T) => void; options: { value: T; label: string; help?: string; disabled?: boolean }[]; columns?: 1 | 2 | 3; name?: string }) {
  const id = useId()
  return (
    <div role="radiogroup" className={cx('grid gap-2', columns === 2 && 'sm:grid-cols-2', columns === 3 && 'sm:grid-cols-3')}>
      {options.map((o) => (
        <label
          key={o.value}
          data-set={o.label}
          className={cx('flex gap-3 rounded-ctl border p-3 transition has-focus-visible:outline-2 has-focus-visible:outline-brand', value === o.value ? 'border-brand bg-brand-soft/50' : 'border-line hover:bg-sunken/60', o.disabled && 'opacity-50')}
        >
          <input type="radio" className="mt-0.5 size-4 shrink-0 accent-(--c-brand)" name={name ?? id} checked={value === o.value} disabled={o.disabled} onChange={() => onChange(o.value)} />
          <span className="grid gap-0.5">
            <span className="text-sm font-semibold">{o.label}</span>
            {o.help && <span className="text-note leading-snug text-muted">{o.help}</span>}
          </span>
        </label>
      ))}
    </div>
  )
}

export function Segmented<T extends string>({ value, onChange, options, label }: { value: T; onChange: (v: T) => void; options: { value: T; label: ReactNode }[]; label: string }) {
  return (
    <div role="group" aria-label={label} data-set={label} className="inline-flex max-w-full flex-wrap rounded-ctl bg-sunken p-1">
      {options.map((o) => (
        <button key={o.value} type="button" aria-pressed={value === o.value} onClick={() => onChange(o.value)} className={cx('min-h-8 rounded-[4px] text-note font-semibold whitespace-nowrap', options.length > 6 ? 'px-2 sm:px-3' : 'px-3', ' transition', value === o.value ? 'bg-surface text-ink shadow-[0_1px_2px_rgb(0_0_0/.14)]' : 'text-muted hover:text-ink')}>
          {o.label}
        </button>
      ))}
    </div>
  )
}

export function SearchInput({ value, onChange, placeholder = t('search'), className, autoFocus }: { value: string; onChange: (v: string) => void; placeholder?: string; className?: string; autoFocus?: boolean }) {
  const [text, setT] = useState(value)
  useEffect(() => setT(value), [value])
  useEffect(() => {
    if (text === value) return
    const h = setTimeout(() => onChange(text), 250)
    return () => clearTimeout(h)
  }, [text]) // eslint-disable-line
  return (
    <div className={cx('relative', className)}>
      <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted" />
      <input type="search" data-first={autoFocus || undefined} aria-label={placeholder} className="ctl pl-9" placeholder={placeholder} value={text} onChange={(e) => setT(e.target.value)} />
    </div>
  )
}

// ---------------------------------------------------------------- dialogs

const touch = matchMedia('(pointer: coarse)')
export function Dialog({ open, onClose, title, children, footer, tools, size = 'md' }: { open: boolean; onClose: () => void; title: ReactNode; children: ReactNode; footer?: ReactNode; tools?: ReactNode; size?: 'sm' | 'md' | 'lg' | 'xl' }) {
  const ref = useRef<HTMLDialogElement>(null)
  const gone = useRef(false)
  const heading = useId()
  useLayoutEffect(() => {
    const d = ref.current
    if (!open || !d) return
    gone.current = false
    d.showModal()
    // Where who uses the keyboard starts: the field to fill in, or the answer that changes nothing if it is a dangerous one.
    // On a phone the keyboard would cover a long form before anybody has read it.
    const at = (q: string) => d.querySelector<HTMLElement>(q)
    const field = size === 'sm' || !touch.matches ? (at('[data-first]') ?? at('form :is(input, select, textarea):not([type=file], :disabled)')) : null
    ;(field ?? at('[data-then]'))?.focus()
    return () => {
      gone.current = true
      d.close() // before it leaves the page: the browser gives the focus back to the button that opened it
    }
  }, [open]) // eslint-disable-line
  if (!open) return null
  const w = { sm: 'max-w-md', md: 'max-w-xl', lg: 'max-w-3xl', xl: 'max-w-5xl' }[size]
  return createPortal(
    <dialog
      ref={ref}
      data-title={name(title)}
      onCancel={(e) => {
        e.preventDefault()
        onClose()
      }}
      onClose={(e) => {
        if (e.target !== e.currentTarget || e.currentTarget.open || gone.current) return
        e.currentTarget.showModal() // browsers close it at the second Esc whatever the page says: it is the page that decides
        onClose()
      }}
      aria-labelledby={heading}
      className={cx('max-h-[92dvh] short:max-h-[97dvh] w-[calc(100%-1.5rem)] flex-col overflow-hidden rounded-panel bg-surface text-ink shadow-2xl open:flex', w)}
    >
      <div className="flex items-center justify-between gap-4 px-6 pt-5 pb-3 short:pt-3 short:pb-2">
        <h2 id={heading} className="wide mr-auto min-w-0 text-lg leading-tight font-bold wrap-anywhere">{title}</h2>
        <IconButton label={t('close')} onClick={onClose} className="order-last -mr-2">
          <X className="size-5" />
        </IconButton>
        {tools}
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-6 pt-1 pb-6 max-sm:px-4 short:pb-4">{children}</div>
      {footer && <div className="flex flex-wrap items-center justify-end gap-2 border-t border-line px-6 py-4">{footer}</div>}
    </dialog>,
    document.body,
  )
}

/** Dialog with a form: Enter saves, errors stay close to the buttons. */
export function FormDialog({ onSubmit, action = t('save'), extra, danger, ...p }: { onSubmit: () => Promise<unknown>; action?: string; extra?: ReactNode; danger?: boolean; open: boolean; onClose: () => void; title: ReactNode; children: ReactNode; size?: 'sm' | 'md' | 'lg' | 'xl' }) {
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const id = useId()
  const written = useRef(false)
  useEffect(() => {
    setErr('')
    written.current = false
  }, [p.open])
  // Esc and the X are easy to press by mistake: what was written in a long form does not go away without a question. "Cancel" says it already.
  const close = async () => {
    if (!written.current || p.size === 'sm' || (await confirm({ title: t('leave_without_saving'), action: t('leave'), danger: true }))) p.onClose()
  }
  return (
    <Dialog
      {...p}
      onClose={() => void close()}
      footer={
        <>
          {err && (
            <p role="alert" className="mr-auto max-w-sm text-sm font-medium text-lamp">
              {err}
            </p>
          )}
          {!err && extra && <div className="mr-auto">{extra}</div>}
          <Button onClick={p.onClose} data-then={danger || undefined}>
            {t('cancel')}
          </Button>
          <Button type="submit" form={id} variant={danger ? 'lamp' : 'primary'} busy={busy} data-then={!danger || undefined}>
            {action}
          </Button>
        </>
      }
    >
      <form
        id={id}
        className="grid gap-5"
        onInput={() => (written.current = true)}
        onSubmit={async (e) => {
          e.preventDefault()
          e.stopPropagation()
          if (busy) return
          setBusy(true)
          setErr('')
          try {
            await onSubmit()
          } catch (x: any) {
            if (x.code === 'two') {
              toast(x.message)
              p.onClose()
            } else setErr(x.message)
          } finally {
            setBusy(false)
          }
        }}
      >
        {p.children}
      </form>
    </Dialog>
  )
}

// ---------------------------------------------------------------- toasts and confirmations

interface Toast {
  id: number
  text: string
  kind: 'ok' | 'error'
  change?: string // it can go back
  of?: string // what was changed
}
let toasts: Toast[] = []
let seq = 0
const subs = new Set<() => void>()
const emit = () => subs.forEach((f) => f())
const sub = (f: () => void) => {
  subs.add(f)
  return () => subs.delete(f)
}
export function toast(text: string, kind: Toast['kind'] = 'ok') {
  const id = ++seq
  const change = kind === 'ok' && Date.now() - changed.at < 2500 ? changed.id : ''
  changed.at = 0
  toasts = [...toasts.slice(-3), { id, text, kind, change, of: changed.of }]
  emit()
  leaves(toasts.at(-1)!)
}
/** What can be undone stays longer. With the mouse or the keyboard on it, a message waits. */
const timers = new Map<number, number>()
const leaves = (x: Toast) => timers.set(x.id, window.setTimeout(() => drop(x.id), x.change ? 12_000 : x.kind === 'error' ? 8000 : 3500))
const stays = (x: Toast) => clearTimeout(timers.get(x.id))
const drop = (id: number) => {
  timers.delete(id)
  if (!toasts.some((x) => x.id === id)) return
  toasts = toasts.filter((x) => x.id !== id)
  emit()
}
interface Ask {
  title: string
  body?: ReactNode
  action: string
  danger?: boolean
  match?: string
  resolve: (v: boolean) => void
}
let ask: Ask | null = null
export const confirm = (o: Omit<Ask, 'resolve'>) =>
  new Promise<boolean>((resolve) => {
    ask = { ...o, resolve }
    emit()
  })

export function Overlays() {
  const list = useSyncExternalStore(sub, () => toasts)
  const q = useSyncExternalStore(sub, () => ask)
  const [typed, setTyped] = useState('')
  const host = useRef<HTMLDivElement>(null)
  useEffect(() => setTyped(''), [q])
  useEffect(() => {
    // The button to undo is far away for who uses the keyboard: the keys everybody knows do the same, as long as the message is there.
    const undo = (e: KeyboardEvent) => {
      const last = toasts.findLast((x) => x.change)
      if (!last || !(e.ctrlKey || e.metaKey) || e.shiftKey || e.altKey || e.key.toLowerCase() !== 'z' || (e.target as HTMLElement).closest?.('input:not([type=checkbox], [type=radio]), textarea, [contenteditable]')) return
      e.preventDefault()
      drop(last.id)
      void putBack(last.change!)
    }
    addEventListener('keydown', undo)
    return () => removeEventListener('keydown', undo)
  }, [])
  useEffect(() => {
    // The popover layer keeps toasts above open dialogs.
    const h = host.current as any
    if (!h?.showPopover) return
    try {
      h.hidePopover()
    } catch {
      /* already closed */
    }
    if (list.length) h.showPopover()
  }, [list])
  const end = (v: boolean) => {
    q?.resolve(v)
    ask = null
    emit()
  }
  return (
    <>
      <div ref={host} popover="manual" role="status" aria-live="polite" className="fixed inset-auto right-4 bottom-4 m-0 w-[min(24rem,calc(100vw-2rem))] gap-2 bg-transparent p-1 open:grid [&:popover-open]:grid">
        {list.map((toast) => (
          <div key={toast.id} onPointerEnter={() => stays(toast)} onPointerLeave={() => leaves(toast)} onFocus={() => stays(toast)} onBlur={() => leaves(toast)} className={cx('flex items-start gap-2 rounded-ctl py-1.5 pr-1.5 pl-4 text-sm font-medium shadow-lg', toast.kind === 'error' ? 'bg-[#a51f16] text-white' : 'bg-rail text-rail-ink')}>
            <span className="min-w-0 flex-1 py-1.5">
              {toast.text}
              {toast.of && !toast.text.includes(toast.of) && toast.change && list.filter((x) => x.change).length > 1 && <span className="block truncate text-note font-normal opacity-80">{toast.of}</span>}
            </span>
            {toast.change && (
              <button
                type="button"
                title="Ctrl+Z"
                className="min-h-8 shrink-0 rounded-ctl px-2.5 font-semibold underline underline-offset-2 hover:bg-white/15"
                onClick={() => {
                  drop(toast.id)
                  void putBack(toast.change!)
                }}
              >
                {t('undo')}
              </button>
            )}
            <button type="button" aria-label={t('close')} title={t('close')} className="grid size-8 shrink-0 place-items-center rounded-ctl hover:bg-white/15" onClick={() => drop(toast.id)}>
              <X className="size-4" />
            </button>
          </div>
        ))}
      </div>
      {q && (
        <FormDialog
          open
          size="sm"
          title={q.title}
          onClose={() => end(false)}
          action={q.action}
          danger={q.danger}
          onSubmit={async () => {
            if (q.match && typed.trim() !== q.match) throw new Error(t('type_match_to_confirm', { match: q.match }))
            end(true)
          }}
        >
          {q.body && <div className="text-sm leading-relaxed text-muted">{q.body}</div>}
          {q.match && (
            <Field label={t('to_confirm_type_match', { match: q.match })}>
              <Input value={typed} onChange={(e) => setTyped(e.target.value)} autoFocus autoComplete="off" />
            </Field>
          )}
        </FormDialog>
      )}
    </>
  )
}

/** Runs an action showing progress, error and confirmation. */
export function useAction() {
  const [busy, setBusy] = useState<string | null>(null)
  const run = useCallback(async (key: string, fn: () => Promise<unknown>, ok?: string) => {
    setBusy(key)
    try {
      await fn()
      if (ok) toast(ok)
      return true
    } catch (e: any) {
      toast(e.message, e.code === 'two' ? 'ok' : 'error')
      return false
    } finally {
      setBusy(null)
    }
  }, [])
  return { busy, run }
}

export function useForm<T extends object>(initial: T) {
  const [v, setV] = useState(initial)
  const set = useCallback(<K extends keyof T>(k: K, x: T[K]) => setV((o) => ({ ...o, [k]: x })), [])
  const text = (k: keyof T) => ({ value: (v[k] as any) ?? '', onChange: (e: { target: { value: string } }) => set(k, e.target.value as any) })
  const num = (k: keyof T) => ({ value: v[k] as any, onValue: (x: number | null) => set(k, (x ?? 0) as any) })
  const flag = (k: keyof T) => ({ checked: !!v[k], onChange: (x: boolean) => set(k, x as any) })
  return { v, set, setV, text, num, flag }
}

// ---------------------------------------------------------------- pop-up menus

export function Menu({ label, icon, items, button }: { label: string; icon?: ReactNode; button?: ReactNode; items: (false | null | undefined | { label: string; icon?: ReactNode; onClick: () => void; danger?: boolean; disabled?: boolean })[] }) {
  const [open, setOpen] = useState(false)
  const [pos, setPos] = useState({ top: 0, left: 0, up: false })
  const ref = useRef<HTMLButtonElement>(null)
  const pop = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!open) return
    const close = (e: Event) => {
      if (e instanceof KeyboardEvent && e.key !== 'Escape' && e.key !== 'Tab') return
      if (e instanceof MouseEvent && pop.current?.contains(e.target as Node)) return
      if (e instanceof KeyboardEvent) {
        if (e.key === 'Escape') e.preventDefault() // only the menu, not the dialog it is in
        ref.current?.focus()
      }
      setOpen(false)
    }
    const timer = setTimeout(() => {
      addEventListener('click', close)
      addEventListener('keydown', close)
      addEventListener('scroll', close, true)
    })
    pop.current?.querySelector<HTMLElement>('button:not(:disabled)')?.focus({ preventScroll: true })
    return () => {
      clearTimeout(timer)
      removeEventListener('click', close)
      removeEventListener('keydown', close)
      removeEventListener('scroll', close, true)
    }
  }, [open])
  const list = items.filter(Boolean) as { label: string; icon?: ReactNode; onClick: () => void; danger?: boolean; disabled?: boolean }[]
  return (
    <>
      <button
        ref={ref}
        type="button"
        aria-label={button ? undefined : label}
        title={button ? undefined : label}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={(e) => {
          e.stopPropagation()
          const r = ref.current!.getBoundingClientRect()
          const up = r.bottom + list.length * 38 + 20 > innerHeight
          setPos({ top: up ? r.top - 6 : r.bottom + 6, left: Math.max(8, Math.min(r.right - 224, innerWidth - 232)), up })
          setOpen(!open)
        }}
        className={button ? btn('soft') : 'inline-grid size-9 shrink-0 place-items-center rounded-ctl text-muted transition hover:bg-sunken hover:text-ink'}
      >
        {button ?? icon}
      </button>
      {open &&
        createPortal(
          <div
            ref={pop}
            role="menu"
            style={{ top: pos.top, left: pos.left, transform: pos.up ? 'translateY(-100%)' : undefined }}
            className="fixed z-50 w-56 rounded-ctl border border-line bg-surface p-1 shadow-xl"
            onKeyDown={(e) => {
              if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(e.key)) return
              e.preventDefault()
              const bs = [...pop.current!.querySelectorAll<HTMLButtonElement>('button:not(:disabled)')]
              const i = bs.indexOf(document.activeElement as HTMLButtonElement)
              bs.at(e.key === 'Home' ? 0 : e.key === 'End' ? -1 : (i + (e.key === 'ArrowDown' ? 1 : -1)) % bs.length)?.focus()
            }}
          >
            {list.map((i) => (
              <button
                key={i.label}
                type="button"
                role="menuitem"
                disabled={i.disabled}
                onClick={(e) => {
                  e.stopPropagation()
                  setOpen(false)
                  ref.current?.focus({ preventScroll: true }) // the dialog that may open gives the focus back here
                  i.onClick()
                }}
                className={cx('flex w-full items-center gap-2.5 rounded-[4px] px-3 py-2 text-left text-sm font-medium transition outline-none focus-visible:bg-sunken disabled:opacity-40', i.danger ? 'text-lamp hover:bg-lamp-soft' : 'hover:bg-sunken')}
              >
                <span className="grid size-4 place-items-center [&>svg]:size-4">{i.icon}</span>
                {i.label}
              </button>
            ))}
          </div>,
          (ref.current?.closest('dialog, main') as Element) ?? document.body,
        )}
    </>
  )
}

// ---------------------------------------------------------------- page structure

/** What the tab of the browser says. */
export const useTitle = (title: string) =>
  useEffect(() => {
    if (title) document.title = `${title} – OpenRegia`
  }, [title])

export function Page({ title, intro, actions, children, wide }: { title: ReactNode; intro?: ReactNode; actions?: ReactNode; children: ReactNode; wide?: boolean }) {
  useTitle(typeof title === 'string' ? title : '')
  return (
    <div className={cx('grid grid-cols-[minmax(0,1fr)] content-start gap-6 px-4 py-6 sm:px-8 sm:py-8', !wide && 'mx-auto w-full max-w-[120rem]')}>
      {/* data-corner: the shell keeps two buttons in the top right corner */}
      <header className="flex flex-wrap items-end justify-between gap-x-6 gap-y-3 lg:in-data-[corner]:pr-24">
        <div className="grid gap-1">
          <h1 className="wide text-[1.625rem] leading-tight font-extrabold wrap-anywhere hyphens-auto">{title}</h1>
          {intro && <p className="max-w-[68ch] text-muted">{intro}</p>}
        </div>
        {actions && <div className="flex flex-wrap gap-2">{actions}</div>}
      </header>
      {children}
    </div>
  )
}

/** Block of settings: explanation on the left, fields on the right. */
export function Section({ title, intro, children }: { title: string; intro?: ReactNode; children: ReactNode }) {
  return (
    <section data-title={title} className="@container border-t border-line pt-6">
      <div className="grid gap-x-10 gap-y-4 @min-[46rem]:grid-cols-[17rem_1fr]">
      <div className="flex flex-col gap-1.5">
        <h2 className="text-base font-bold">{title}</h2>
        {intro && <p className="text-note leading-relaxed text-muted">{intro}</p>}
      </div>
      <div className="flex max-w-3xl min-w-0 flex-col gap-5 [&>.justify-self-start]:self-start">{children}</div>
      </div>
    </section>
  )
}

/** What few people need, one tap away. It starts open when something in it is already in use. */
export function Fold({ title, note, open, children }: { title: ReactNode; note?: ReactNode; open?: boolean; children: ReactNode }) {
  const [first] = useState(!!open)
  return (
    <details open={first} data-title={name(title)} className="group rounded-ctl border border-line">
      <summary className="flex min-h-11 cursor-pointer list-none items-center gap-2 rounded-ctl px-3 py-2 text-sm font-semibold hover:bg-sunken/60 [&::-webkit-details-marker]:hidden">
        <ChevronRight className="size-4 shrink-0 text-muted transition group-open:rotate-90" />
        <span>{title}</span>
        {note && <span className="min-w-0 truncate font-normal text-muted">{note}</span>}
      </summary>
      <div className="grid gap-4 px-4 pt-1 pb-4">{children}</div>
    </details>
  )
}

/** Settings one after the other, or in two columns when there is room for both. */
export function Sections({ children }: { children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null)
  const scale = useScale()
  const [w, setW] = useState(0)
  useLayoutEffect(() => {
    const o = new ResizeObserver(([e]) => setW(e.contentRect.width))
    o.observe(ref.current!)
    return () => o.disconnect()
  }, [])
  const all = Children.toArray(children)
  const two = w / scale >= 76 * 16 && all.length > 1
  return (
    <div ref={ref} className={cx('grid gap-x-14 gap-y-6', two && 'grid-cols-2 items-start')}>
      {!w ? null : two ? [0, 1].map((c) => (
        <div key={c} className="grid gap-6">
          {all.filter((_, i) => i % 2 === c)}
        </div>
      )) : all}
    </div>
  )
}

export const Panel = ({ title, actions, children, className, flush }: { title?: ReactNode; actions?: ReactNode; children: ReactNode; className?: string; flush?: boolean }) => (
  <section data-title={name(title)} className={cx('min-w-0 rounded-panel bg-surface', className)}>
    {(title || actions) && (
      <header className="flex min-h-14 flex-wrap items-center justify-between gap-2 px-5 pt-3 pb-1">
        <h2 className="text-base font-bold">{title}</h2>
        {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
      </header>
    )}
    <div className={flush ? 'pb-2' : cx('px-5 pb-5', !title && 'pt-5')}>{children}</div>
  </section>
)

export function Tabs({ items }: { items: { to: string; label: ReactNode; end?: boolean }[] }) {
  return (
    <nav className="-mb-px flex flex-wrap gap-x-1 border-b border-line">
      {items.map((i) => (
        <NavLink key={i.to} to={i.to} end={i.end} className={({ isActive }) => cx('border-b-[3px] px-3 py-2.5 text-sm font-semibold whitespace-nowrap transition', isActive ? 'border-brand text-ink' : 'border-transparent text-muted hover:text-ink')}>
          {i.label}
        </NavLink>
      ))}
    </nav>
  )
}

export const Empty = ({ title, children, action, icon, as: Title = 'p' }: { title: string; children?: ReactNode; action?: ReactNode; icon?: ReactNode; as?: 'p' | 'h1' }) => (
  <div className="grid justify-items-center gap-2 px-6 py-12 text-center">
    <span className="mb-1 text-muted [&>svg]:size-8 [&>svg]:stroke-[1.5]">{icon ?? <Inbox />}</span>
    <Title className="text-base font-bold">{title}</Title>
    {children && <div className="max-w-md text-sm leading-relaxed text-muted">{children}</div>}
    {action && <div className="mt-3 flex flex-wrap justify-center gap-2">{action}</div>}
  </div>
)

export const Loading = ({ rows = 4 }: { rows?: number }) => (
  <div role="status" aria-busy="true" aria-label={t('loading')} className="grid gap-3 p-5">
    {Array.from({ length: rows }, (_, i) => (
      <div key={i} className="h-5 animate-pulse rounded-[4px] bg-sunken" style={{ width: `${92 - ((i * 23) % 45)}%` }} />
    ))}
  </div>
)

export const ErrorBox = ({ error, retry }: { error: unknown; retry?: () => void }) => (
  <div role="alert" className="flex flex-wrap items-center justify-between gap-3 rounded-ctl bg-lamp-soft px-4 py-3 text-sm font-medium">
    <span>{(error as Error)?.message || t('something_went_wrong')}</span>
    {retry && (
      <Button small onClick={retry}>
        {t('try_again')}
      </Button>
    )}
  </div>
)

type Tone = 'neutral' | 'brand' | 'ok' | 'amber' | 'lamp'
const tones: Record<Tone, string> = { neutral: 'bg-sunken text-ink', brand: 'bg-brand-soft text-ink', ok: 'bg-ok-soft text-ok', amber: 'bg-amber-soft text-amber', lamp: 'bg-lamp-soft text-lamp' }
export const Tag = ({ tone = 'neutral', children, title }: { tone?: Tone; children: ReactNode; title?: string }) => (
  <span title={title} className={cx('inline-flex max-w-full items-center gap-1 overflow-hidden rounded-[4px] px-1.5 py-0.5 text-xs leading-tight font-semibold whitespace-nowrap', tones[tone])}>
    {children}
  </span>
)

export const Notice = ({ tone = 'brand', children, action }: { tone?: Tone; children: ReactNode; action?: ReactNode }) => (
  <div className={cx('flex flex-wrap items-center justify-between gap-3 rounded-ctl px-4 py-3 text-sm leading-relaxed', tone === 'neutral' ? 'bg-sunken' : tone === 'brand' ? 'bg-brand-soft' : tone === 'amber' ? 'bg-amber-soft' : tone === 'ok' ? 'bg-ok-soft' : 'bg-lamp-soft')}>
    <div className="max-w-[80ch] in-data-dense:max-w-none">{children}</div>
    {action}
  </div>
)

export async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
  } catch {
    // Without HTTPS the clipboard is not available: fall back to the classic method.
    const area = document.createElement('textarea')
    area.value = text
    ;(document.querySelector('dialog[open]') ?? document.body).append(area)
    area.select()
    document.execCommand('copy')
    area.remove()
  }
}
export function CopyText({ text, label }: { text: string; label?: string }) {
  const [done, setDone] = useState(false)
  return (
    <span className="flex max-w-full min-w-0 items-center gap-1">
      <code className="min-w-0 truncate rounded-[4px] bg-sunken px-2 py-1 font-sans text-note font-medium" title={text}>
        {text}
      </code>
      <IconButton
        label={label ?? t('copy')}
        className="size-8"
        onClick={async () => {
          await copy(text)
          setDone(true)
          setTimeout(() => setDone(false), 1500)
        }}
      >
        {done ? <Check className="size-4 text-ok" /> : <Copy className="size-4" />}
      </IconButton>
    </span>
  )
}

/** What is wider than the screen moves sideways: with the keyboard too. */
export function Sideways({ children }: { children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const e = ref.current!
    const o = new ResizeObserver(() => (e.scrollWidth > e.clientWidth ? e.setAttribute('tabindex', '0') : e.removeAttribute('tabindex')))
    o.observe(e)
    o.observe(e.firstElementChild!)
    return () => o.disconnect()
  }, [])
  return (
    <div ref={ref} className="relative overflow-x-auto">
      {children}
    </div>
  )
}

export const Table = ({ head, children, className }: { head: (ReactNode | { label: ReactNode; className: string })[]; children: ReactNode; className?: string }) => (
  <Sideways>
    <table className={cx('w-full border-collapse text-left text-sm', className)}>
      <thead>
        <tr className="border-b border-line text-note text-muted">
          {head.map((h, i) => {
            const o = h && typeof h === 'object' && 'label' in (h as any) ? (h as { label: ReactNode; className: string }) : { label: h as ReactNode, className: '' }
            return (
              <th key={i} className={cx('px-2 py-2.5 font-semibold whitespace-nowrap first:pl-4 last:pr-3 sm:px-3 sm:first:pl-5 sm:last:pr-5', o.className)}>
                {o.label || <span className="sr-only">{t('actions')}</span>}
              </th>
            )
          })}
        </tr>
      </thead>
      <tbody className="[&>tr]:border-b [&>tr]:border-line/60 [&>tr:last-child]:border-0 [&_td]:px-2 [&_td]:py-2.5 sm:[&_td]:px-3 [&_td:first-child]:pl-4 sm:[&_td:first-child]:pl-5 [&_td:last-child]:pr-3 sm:[&_td:last-child]:pr-5">{children}</tbody>
    </table>
  </Sideways>
)

/** With more, there are others after the total: nobody knows yet how many. */
export function Pager({ total, limit, offset, more, busy, onChange }: { total: number; limit: number; offset: number; more?: boolean; busy?: boolean; onChange: (o: number) => void }) {
  const ref = useRef<HTMLDivElement>(null)
  if (total <= limit && !more) return null
  const to = Math.min(offset + limit, total)
  const go = (o: number) => {
    onChange(o)
    const list = ref.current?.parentElement // a new page is read from its first line
    if (list && list.getBoundingClientRect().top < 0) scrollTo(0, scrollY + list.getBoundingClientRect().top - 80)
  }
  return (
    <div ref={ref} className="flex items-center justify-between gap-3 px-5 py-3 text-sm text-muted">
      <span className="num">
        {more ? t('songs_from_to', { from: offset + 1, to }) : t('from_to_to_of_total', { from: offset + 1, to, total: total.toLocaleString(locale) })}
      </span>
      <div className="flex gap-2">
        <Button small disabled={offset === 0 || busy} onClick={() => go(Math.max(0, offset - limit))}>
          {t('previous')}
        </Button>
        <Button small busy={busy} disabled={offset + limit >= total && !more} onClick={() => go(offset + limit)}>
          {t('next_page')}
        </Button>
      </div>
    </div>
  )
}

/** How full something is. With progress it never turns to a warning color. */
export function Meter({ value, max, label, progress }: { value: number; max: number; label: string; progress?: boolean }) {
  const p = max > 0 ? Math.min(1, value / max) : 0
  return (
    <div className="h-2 overflow-hidden rounded-full bg-brand-soft" role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(p * 100)}>
      <div className={cx('h-full rounded-full', !progress && p > 0.95 ? 'bg-lamp' : !progress && p > 0.85 ? 'bg-amber' : 'bg-brand')} style={{ width: `${p * 100}%` }} />
    </div>
  )
}

/** Receives files dropped or chosen from the computer. */
export function FilePick({ accept, multiple, onFiles, children, className }: { accept?: string; multiple?: boolean; onFiles: (f: File[]) => void; children: ReactNode; className?: string }) {
  const ref = useRef<HTMLInputElement>(null)
  return (
    <>
      <button type="button" className={className ?? btn('soft')} onClick={() => ref.current?.click()}>
        {children}
      </button>
      <input
        ref={ref}
        type="file"
        hidden
        accept={accept}
        multiple={multiple}
        onChange={(e) => {
          const f = [...(e.target.files ?? [])]
          e.target.value = ''
          if (f.length) onFiles(f)
        }}
      />
    </>
  )
}

const initials = (s: string) => s.split(/[\s._-]+/).filter((w) => /^[\p{L}\p{N}]/u.test(w)).slice(0, 2).map((w) => [...w][0].toUpperCase()).join('')

export function Art({ src, className, name }: { src?: string; className?: string; name?: string }) {
  const [bad, setBad] = useState(false)
  useEffect(() => setBad(false), [src])
  return src && !bad ? <img src={here(src)} alt="" loading="lazy" onError={() => setBad(true)} className={cx('shrink-0 bg-sunken object-cover', className)} /> : <div className={cx('grid shrink-0 place-items-center bg-sunken text-note font-bold text-muted', className)}>{name && initials(name)}</div>
}

/** The album of a track, with its icon and a place of its own: next to the artists it would look like one of them. */
export const Album = ({ name, className }: { name?: string; className?: string }) =>
  name ? (
    <span className={cx('flex min-w-0 items-center gap-1.5 text-note text-muted', className)} title={t('album') + ': ' + name}>
      <Disc3 className="size-3.5 shrink-0" aria-label={t('album')} />
      <span className="truncate">{name}</span>
    </span>
  ) : null
