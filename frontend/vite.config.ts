import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'
import { packed } from './packed.ts'
import { LANGUAGES, texts } from './texts.ts'

const api = process.env.OPENREGIA_API ?? 'http://localhost:8080'

export default defineConfig({
  define: { __LANGUAGES__: JSON.stringify(LANGUAGES) },
  plugins: [
    react(),
    tailwindcss(),
    texts(),
    packed(),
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
  server: { proxy: { '/api': { target: api, ws: true }, '/listen': api, '/hls': api } },
})
