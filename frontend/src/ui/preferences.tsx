import { Languages, Monitor, Moon, Sun } from 'lucide-react'
import { useState } from 'react'
import type { ReactNode } from 'react'
import { LANGUAGES, lang, setLanguage, t } from '@/lib/i18n'
import { applyTheme, readTheme } from '@/lib/theme'
import type { Theme } from '@/lib/theme'
import { keepForAccount } from '@/lib/prefs'
import { EaseButton } from '@/public/easy'
import { cx } from '@/ui'

/** Language and appearance for people who are not signed in: sign-in and public pages. The profile has the full fields. */
export function Preferences({ className }: { className?: string }) {
  return (
    <div className={cx('flex flex-wrap items-center gap-x-5 text-sm font-semibold', className)}>
      <LanguagePicker />
      <ThemePicker />
      <EaseButton />
    </div>
  )
}

const Pick = ({ icon, label, value, onChange, children }: { icon: ReactNode; label: string; value: string; onChange: (v: string) => void; children: ReactNode }) => (
  <label className="inline-flex min-h-10 items-center gap-1.5">
    {icon}
    <span className="sr-only">{label}</span>
    <select className="min-h-10 cursor-pointer rounded-ctl bg-transparent pr-1 underline underline-offset-4 [&>option]:bg-surface [&>option]:text-ink" value={value} onChange={(e) => onChange(e.target.value)}>
      {children}
    </select>
  </label>
)

function LanguagePicker() {
  return (
    <Pick
      icon={<Languages className="size-4 shrink-0" />}
      label={t('language')}
      value={lang}
      onChange={(v) => {
        keepForAccount({ locale: v })
        setLanguage(v)
      }}
    >
      {LANGUAGES.map((l) => (
        <option key={l.code} value={l.code} lang={l.code}>
          {l.name}
        </option>
      ))}
    </Pick>
  )
}

function ThemePicker() {
  const [theme, setTheme] = useState(readTheme)
  const Icon = { system: Monitor, light: Sun, dark: Moon }[theme]
  return (
    <Pick
      icon={<Icon className="size-4 shrink-0" />}
      label={t('theme')}
      value={theme}
      onChange={(v) => {
        setTheme(v as Theme)
        applyTheme(v as Theme)
        keepForAccount({ theme: v })
      }}
    >
      <option value="system">{t('automatic_theme')}</option>
      <option value="light">{t('light_theme')}</option>
      <option value="dark">{t('dark')}</option>
    </Pick>
  )
}
