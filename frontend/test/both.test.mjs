// node --test test/   (node runs TypeScript by itself)
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { merge, same } from '../src/lib/both.ts'

const item = (id, title, o) => ({ id, title, text: '', seconds: 60, ...o })
const ids = (l) => l.map((x) => x.id).join('')
const row = (items, o) => ({ id: 7, name: 'Morning', items, ...o })
const [A, B, C] = [item('a', 'Hello'), item('b', 'News'), item('c', 'Bye')]

test('each one changes something else', () => {
  const r = merge(row([A, B]), row([A, { ...B, text: 'mine' }]), row([{ ...A, seconds: 90 }, B], { name: 'Evening' }))
  assert.deepEqual(r.v, row([{ ...A, seconds: 90 }, { ...B, text: 'mine' }], { name: 'Evening' }))
  assert.equal(r.clashes.length, 0)
})
test('the same item, another field', () => {
  const r = merge(row([A]), row([{ ...A, text: 'x' }]), row([{ ...A, title: 'Hi' }]))
  assert.deepEqual(r.v.items[0], { ...A, text: 'x', title: 'Hi' })
})
test('both add: both stay, each where it was put', () => {
  const r = merge(row([A, B]), row([A, item('m', 'mine'), B]), row([A, B, item('t', 'theirs')]))
  assert.equal(ids(r.v.items), 'ambt')
  assert.equal(ids(merge(row([A]), row([A, item('m')]), row([A, item('t')])).v.items), 'amt')
  assert.equal(ids(merge(row([]), row([item('m')]), row([item('t')])).v.items), 'mt')
})
test('one moves, the other adds or writes', () => {
  assert.equal(ids(merge(row([A, B, C]), row([C, A, B]), row([A, B, C, item('t')])).v.items), 'ctab')
  const r = merge(row([A, B, C]), row([A, { ...B, text: 'x' }, C]), row([C, B, A]))
  assert.equal(ids(r.v.items), 'cba')
  assert.equal(r.v.items[1].text, 'x')
})
test('taken away, unless the other has just changed it', () => {
  assert.equal(ids(merge(row([A, B, C]), row([A, C]), row([A, B, { ...C, text: 'x' }])).v.items), 'ac')
  assert.equal(ids(merge(row([A, B]), row([A]), row([A, { ...B, text: 'x' }])).v.items), 'ab')
  assert.equal(ids(merge(row([A, B]), row([A, { ...B, text: 'x' }]), row([A])).v.items), 'ab')
})
test('the same words: somebody chooses, and until then nobody has', () => {
  const [b, m, t] = [row([A, B]), row([{ ...A, title: 'mine' }, B]), row([{ ...A, title: 'theirs' }, B, C])]
  const r = merge(b, m, t)
  assert.deepEqual(r.clashes.map((c) => [c.path.join('/'), c.mine, c.theirs]), [['items/a/title', 'mine', 'theirs']])
  assert.equal(r.v.items[0].title, 'mine')
  assert.equal(r.base.items[0].title, 'Hello', 'the base stays the old one where they clash')
  assert.equal(ids(r.base.items), 'abc')
  assert.equal(merge(b, m, t, () => 'theirs').v.items[0].title, 'theirs')
  assert.equal(merge(b, m, t, () => 'mine').base.items[0].title, 'theirs')
  // what arrives again in the meantime does not make it forget
  const again = merge(r.base, r.v, row([{ ...A, title: 'theirs' }, B, C], { name: 'Night' }))
  assert.equal(again.clashes.length, 1)
  assert.equal(again.v.name, 'Night')
})
test('a long text, in different lines', () => {
  const r = merge({ t: 'one\ntwo\nthree\nfour' }, { t: 'one\n2\nthree\nfour' }, { t: 'one\ntwo\nthree\nfour\nfive' })
  assert.equal(r.v.t, 'one\n2\nthree\nfour\nfive')
  assert.equal(merge({ t: 'one\ntwo' }, { t: 'one\n2' }, { t: 'one\nII' }).clashes.length, 1)
})
test('lists without names: the slots of a clock, whose numbers mean nothing', () => {
  const s = (at, n) => ({ id: n, at, do: 'playlist' })
  const b = [s(0, 1), s(20, 2), s(40, 3)]
  const r = merge({ l: b }, { l: [s(0, 1), s(25, 2), s(40, 3)] }, { l: [s(0, 11), s(20, 12), s(40, 13), s(50, 14)] })
  assert.deepEqual(r.v.l.map((x) => x.at), [0, 25, 40, 50])
  assert.equal(r.clashes.length, 0)
  const next = merge({ l: b }, { l: [s(5, 1), s(20, 2), s(40, 3)] }, { l: [s(0, 1), s(22, 2), s(40, 3)] })
  assert.deepEqual(next.v.l.map((x) => x.at), [5, 22, 40])
  assert.equal(merge({ l: b }, { l: [s(5, 1), s(20, 2), s(40, 3)] }, { l: [s(7, 1), s(20, 2), s(40, 3)] }).clashes.length, 1)
})
test('sets: hours, hosts', () => {
  assert.deepEqual(merge({ h: [1, 2, 3] }, { h: [1, 2, 3, 4] }, { h: [2, 3] }).v.h, [2, 3, 4])
  assert.deepEqual(merge({ h: null }, { h: ['Anna'] }, { h: ['Bruno'] }).v.h.sort(), ['Anna', 'Bruno'])
})
test('what is the same although it is written in another way', () => {
  assert.ok(same({ a: null, b: '2026-12-30T20:00:00.000Z' }, { a: [], b: '2026-12-30T21:00:00+01:00' }))
  assert.ok(!same({ a: '' }, { a: 'x' }))
  assert.ok(same([{ id: 1, at: 3 }], [{ id: 2, at: 3 }]))
  assert.ok(!same([{ id: 'x', at: 3 }], [{ id: 'y', at: 3 }]))
})
