// node --test test/
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { bmp, bright, logo, models, onKey, onStrip, read } from '../src/lib/streamdeck.ts'

const [old, classic, mini, xl, plus, pedal] = [0x60, 0x80, 0x63, 0x6c, 0x84, 0x86].map((x) => models[x])
const pressed = (l) => l.flatMap((x, i) => (x ? [i] : []))
const bytes = (n, o) => Object.entries(o).reduce((b, [i, v]) => ((b[i] = v), b), new Uint8Array(n))
const join = (l, from, size) => { const out = []; for (const p of l) out.push(...p.data.subarray(from, from + size(p.data))); return Uint8Array.from(out) }
const picture = (n) => Uint8Array.from({ length: n }, (_, i) => (i * 7) % 251)

test('which keys are down', () => {
  assert.deepEqual(pressed(read(classic, bytes(511, { 1: 15, 3: 1, 17: 1 })).keys), [0, 14])
  assert.deepEqual(pressed(read(xl, bytes(511, { 1: 32, 34: 1 })).keys), [31])
  assert.deepEqual(pressed(read(mini, bytes(64, { 1: 1, 5: 1 })).keys), [1, 5])
  assert.deepEqual(pressed(read(pedal, bytes(511, { 1: 3, 4: 1 })).keys), [1])
  assert.deepEqual(pressed(read(old, bytes(16, { 0: 1, 9: 1 })).keys), [4, 5], 'the first model counts from the right')
  assert.equal(read(classic, bytes(511, {})).keys.length, 15)
})
test('the dials', () => {
  assert.deepEqual(read(plus, bytes(511, { 0: 3, 1: 5, 3: 1, 4: 2, 7: 0xfd })), { turns: [2, 0, 0, -3] })
  assert.deepEqual(read(plus, bytes(511, { 0: 3, 1: 5, 5: 1 })), { dials: [false, true, false, false] })
  assert.deepEqual(read(plus, bytes(511, { 0: 2, 1: 10, 3: 1 })), {}, 'a finger on the screen presses nothing')
  assert.deepEqual(read(classic, bytes(511, { 0: 3, 3: 1, 4: 1 })), {})
})
test('a picture on a key', () => {
  const jpg = picture(2500), l = onKey(classic, 7, jpg)
  assert.equal(l.length, 3)
  for (const [i, p] of l.entries()) {
    assert.equal(p.report, 2)
    assert.equal(p.data.length, 1023)
    assert.deepEqual([...p.data.subarray(0, 7)], [7, 7, i === 2 ? 1 : 0, ...(i === 2 ? [2500 - 2032 - 256, 1] : [0xf8, 3]), i, 0])
  }
  assert.deepEqual(join(l, 7, (d) => d[3] + d[4] * 256), jpg)
  assert.equal(onKey(classic, 0, picture(1016)).length, 1)
  assert.deepEqual(onKey(pedal, 0, jpg), [])
})
test('a picture on a Mini and on the first model', () => {
  const b = picture(54 + 240 * 80), l = onKey(mini, 2, b)
  assert.equal(l.length, Math.ceil(b.length / 1008))
  assert.deepEqual([...l[0].data.subarray(0, 15)], [1, 0, 0, 0, 3, ...Array(10).fill(0)])
  assert.deepEqual([...l.at(-1).data.subarray(0, 5)], [1, l.length - 1, 0, 1, 3])
  assert.deepEqual(join(l, 15, () => 1008).subarray(0, b.length), b)
  const c = picture(54 + 216 * 72), o = onKey(old, 0, c)
  assert.deepEqual(o.map((p) => [...p.data.subarray(0, 5), p.data.length]), [[1, 1, 0, 0, 5, 8190], [1, 2, 0, 1, 5, 8190]])
  assert.deepEqual(join(o, 15, () => c.length / 2), c)
})
test('a picture on the wide screen', () => {
  const l = onStrip(600, 200, picture(1500))
  assert.deepEqual([...l[1].data.subarray(0, 15)], [12, 88, 2, 0, 0, 200, 0, 100, 0, 1, 1, 0, 1500 - 1008 - 256, 1, 0])
  assert.deepEqual(join(l, 15, (d) => d[12] + d[13] * 256), picture(1500))
})
test('light', () => {
  assert.deepEqual([bright(classic, 80).report, ...bright(classic, 80).data.subarray(0, 3)], [3, 8, 80, 0])
  assert.deepEqual([bright(mini, 80).report, ...bright(mini, 80).data.subarray(0, 6)], [5, 0x55, 0xaa, 0xd1, 1, 80, 0])
  assert.deepEqual([logo(classic).report, logo(classic).data[0], logo(old).report, logo(old).data[0]], [3, 2, 11, 0x63])
})
test('a BMP is laid as each model wants it', () => {
  // one red dot in the top left corner, one green in the top right one
  const draw = (m) => { const n = m.size, a = new Uint8Array(n * n * 4); a[0] = 255; a[(n - 1) * 4 + 1] = 255; return bmp(m, a) }
  const dot = (m, b, x, y) => { const at = 54 + y * m.size * 3 + x * 3; return [...b.subarray(at, at + 3)] } // blue, green, red. y: the line in the file
  const a = draw(old), b = draw(mini), v = new DataView(a.buffer)
  assert.deepEqual([String.fromCharCode(a[0], a[1]), v.getUint32(2, true), v.getUint32(18, true), v.getUint16(28, true), a.length], ['BM', 15606, 72, 24, 15606])
  assert.deepEqual([dot(old, a, 71, 0), dot(old, a, 0, 0)], [[0, 0, 255], [0, 255, 0]])
  assert.deepEqual([dot(mini, b, 0, 79), dot(mini, b, 0, 0)], [[0, 0, 255], [0, 255, 0]])
})
