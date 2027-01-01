// Downloads Javy, only if it is exactly the expected one:  node javy.mjs WHERE
import { createHash } from 'node:crypto'
import { writeFileSync } from 'node:fs'
import { gunzipSync } from 'node:zlib'

const version = 'v9.1.0'
const [name, sum] = { x64: ['x86_64', 'a68b122d48eb3dfc1b801d4e14c39271fde3638243d3272d206e376ac9189e39'], arm64: ['arm', '826962f0e82354cf97d6e928ea36777872bbae76c626e326948e0367c4b55cb5'] }[process.arch]
const r = await fetch(`https://github.com/bytecodealliance/javy/releases/download/${version}/javy-${name}-linux-${version}.gz`)
const b = Buffer.from(await r.arrayBuffer())
if (createHash('sha256').update(b).digest('hex') !== sum) throw new Error(`this is not Javy ${version}`)
writeFileSync(process.argv[2], gunzipSync(b), { mode: 0o755 })
