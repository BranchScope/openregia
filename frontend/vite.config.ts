import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

const api = process.env.OPENREGIA_API ?? 'http://localhost:8080'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: { alias: { '@': new URL('./src', import.meta.url).pathname } },
  build: { chunkSizeWarningLimit: 900 },
  // locales/ lives outside this folder
  server: { fs: { allow: ['..'] }, proxy: { '/api': { target: api, ws: true }, '/listen': api, '/hls': api } },
})
