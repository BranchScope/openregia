import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { readFileSync, readdirSync } from 'node:fs'
import { defineConfig } from 'vite'

const api = process.env.OPENREGIA_API ?? 'http://localhost:8080'

// The menu of languages, read from the files so that adding one is enough. English first, then by name.
const dir = new URL('../locales/', import.meta.url)
const languages = readdirSync(dir)
  .filter((f) => f.endsWith('.json'))
  .map((f) => ({ f, x: JSON.parse(readFileSync(new URL(f, dir), 'utf8')) }))
  .map(({ f, x }) => ({ code: f.slice(0, -5), name: x._name as string, fallback: x._fallback as string | undefined }))
  .sort((a, b) => Number(b.code === 'en') - Number(a.code === 'en') || a.name.localeCompare(b.name))

export default defineConfig({
  define: { __LANGUAGES__: JSON.stringify(languages) },
  plugins: [
    react(),
    tailwindcss(),
    {
      // main.tsx waits for the language before it starts the application: this way both download together.
      name: 'preload-start',
      transformIndexHtml: {
        order: 'post',
        handler: (_, { bundle }) =>
          Object.values(bundle ?? {})
            .filter((f) => f.type === 'chunk' && f.name === 'start')
            .map((f) => ({ tag: 'link', attrs: { rel: 'modulepreload', crossorigin: true, href: '/' + f.fileName }, injectTo: 'head' as const })),
      },
    },
  ],
  resolve: { alias: { '@': new URL('./src', import.meta.url).pathname } },
  build: { chunkSizeWarningLimit: 900 },
  // locales/ lives outside this folder
  server: { fs: { allow: ['..'] }, proxy: { '/api': { target: api, ws: true }, '/listen': api, '/hls': api } },
})
