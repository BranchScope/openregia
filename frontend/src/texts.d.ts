/** Made while building, from the files in locales/: see texts.ts. */
declare module 'virtual:texts' {
  type Part = () => Promise<{ default: Record<string, string | Partial<Record<Intl.LDMLPluralRule, string>>> }>
  const languages: Record<string, { first: Part; rest: Part }>
  export default languages
}
declare const __LANGUAGES__: { code: string; name: string; fallback?: string }[]
