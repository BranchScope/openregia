import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'
import type { Rolldown } from 'vite'
import { guide } from './guide.ts'
import { packed } from './packed.ts'
import { settings } from './settings.ts'
import { LANGUAGES, listening, texts } from './texts.ts'

const api = process.env.OPENREGIA_API ?? 'http://localhost:8080'

/** Where people listen, the page and its language download together with the rest: one after the other, each would add a trip to the server before the first tap. */
function together(chunks: Rolldown.OutputChunk[]) {
  const all = new Map(chunks.map((f) => [f.fileName, f]))
  const seen = new Set<string>()
  const visit = (name: string) => {
    if (seen.has(name) || !all.has(name)) return
    seen.add(name)
    all.get(name)!.imports.forEach(visit)
  }
  chunks.filter((f) => f.isEntry).forEach((f) => visit(f.fileName))
  const before = new Set(seen)
  chunks.filter((f) => f.name === 'start' || f.facadeModuleId?.endsWith('/src/pages/public.tsx')).forEach((f) => visit(f.fileName))
  const page = [...seen].filter((x) => !before.has(x))
  const looks = Object.fromEntries(chunks.flatMap((f) => { const m = /\/public\/looks\/(\w+)\.tsx$/.exec(f.facadeModuleId ?? ''); return m ? [[m[1], f.fileName]] : [] }))
  const speech = Object.fromEntries(chunks.flatMap((f) => { const m = /virtual:texts\/([\w-]+)\.first$/.exec(f.facadeModuleId ?? ''); return m ? [[m[1], f.fileName]] : [] }))
  return `
      // Same rules as inPanel in src/lib/where.ts and wanted in src/lib/i18n.ts. A wrong guess only costs a download.
      if (!/^\\/((station|stations|system|account|login|recover|setup)(\\/|$)|[^/]+\\/(dj|guest|prompter|cues|here|screen)$)/.test(location.pathname)) {
        var files = ${JSON.stringify(page)}, texts = ${JSON.stringify(speech)}, looks = ${JSON.stringify(looks)}, own = '', theme
        try {
          own = localStorage.getItem('openregia-lang')
        } catch (e) {}
        try {
          theme = Object.values(JSON.parse(document.getElementById('openregia-first').textContent)).map(function (x) { return x.theme }).filter(Boolean)[0]
        } catch (e) {}
        if (theme && looks[theme.look || theme]) files.push(looks[theme.look || theme])
        files.unshift([new URLSearchParams(location.search).get('lang'), own].concat(navigator.languages, 'en').map(function (l) { return l && (texts[l] || texts[l.split('-')[0]]) }).filter(Boolean)[0])
        files.forEach(function (f) {
          var l = document.createElement('link')
          l.rel = 'modulepreload'
          l.href = '/' + f
          document.head.appendChild(l)
        })
      }
    `
}

export default defineConfig({
  define: { __LANGUAGES__: JSON.stringify(LANGUAGES) },
  plugins: [
    react(),
    tailwindcss(),
    texts(),
    settings(),
    guide(),
    packed(),
    {
      // main.tsx waits for the language before it starts the application: this way both download together.
      name: 'preload-start',
      transformIndexHtml: {
        order: 'post',
        handler: (_, { bundle }) => {
          const chunks = Object.values(bundle ?? {}).filter((f) => f.type === 'chunk')
          const start = chunks.filter((f) => f.name === 'start')
          const parts = [...new Set(start.flatMap((f) => [f.fileName, ...f.imports]))]
          return [
            ...parts.map((f) => ({ tag: 'link', attrs: { rel: 'modulepreload', crossorigin: true, href: '/' + f }, injectTo: 'head' as const })),
            { tag: 'script', children: together(chunks), injectTo: 'head-prepend' as const }, // before the style, or it would wait for it
          ]
        },
      },
    },
  ],
  resolve: { alias: { '@': new URL('./src', import.meta.url).pathname } },
  build: {
    chunkSizeWarningLimit: 900,
    rolldownOptions: {
      output: {
        strictExecutionOrder: true,
        codeSplitting: {
          groups: [
            { name: 'react', test: /node_modules\/(react|react-dom|scheduler|react-router|@tanstack)\// },
            { name: 'listen', includeDependenciesRecursively: false, test: listening },
          ],
        },
      },
    },
  },
  server: { proxy: { '/api': { target: api, ws: true }, '/listen': api, '/hls': api } },
})
