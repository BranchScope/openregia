import { readFileSync, readdirSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { brotliCompressSync, constants, gzipSync } from 'node:zlib'
import type { Plugin } from 'vite'

/**
 * Leaves next to every script and style the same file already compressed, as small as it can be: the server sends that one
 * as it is. See webFile in backend/internal/api/web.go.
 */
export const packed = (): Plugin => {
  let dir = ''
  return {
    name: 'packed',
    apply: 'build',
    configResolved: (c) => void (dir = resolve(c.root, c.build.outDir)),
    closeBundle() {
      for (const f of readdirSync(dir, { recursive: true, encoding: 'utf8' }).filter((x) => /\.(js|css|svg)$/.test(x))) {
        const data = readFileSync(join(dir, f))
        if (data.length < 1024) continue
        writeFileSync(join(dir, f + '.br'), brotliCompressSync(data, { params: { [constants.BROTLI_PARAM_SIZE_HINT]: data.length } }))
        writeFileSync(join(dir, f + '.gz'), gzipSync(data, { level: 9 }))
      }
    },
  }
}
