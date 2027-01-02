/** Made while building, from the files in locales/: see texts.ts. */
declare module 'virtual:texts' {
  type Part = () => Promise<{ default: Record<string, string | Partial<Record<Intl.LDMLPluralRule, string>>> }>
  const languages: Record<string, { first: Part; rest: Part }>
  export default languages
}
declare const __LANGUAGES__: { code: string; name: string; fallback?: string }[]
/** Every setting of the control panel, made while building from the code of the pages: see settings.ts. */
declare module 'virtual:settings' {
  /** page, name, kind, path in the page, who, explanation, buttons to press, what makes it appear, inside the things of a list, key. Numbers stand for the texts in ids. */
  type Entry = [number, number, number, number[], number?, number[]?, number[][]?, number[]?, number?, (string | 0)?]
  const index: { ids: string[]; needs: string[][][]; pages: [string, number[], number][]; set: Entry[] }
  export default index
}
declare module 'virtual:settings/en' {
  const names: string[]
  export default names
}

/** Made while building, from the guides in docs/: see guide.ts. */
declare module 'virtual:guide' {
  const guides: Record<'en' | 'it', () => Promise<{ default: import('./lib/guide-pages').Book[] }>>
  export default guides
}
