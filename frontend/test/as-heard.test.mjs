// What is lost on each way of listening, from sounds that are known.
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { BANDS, WAYS, bends, lost, makeup, through } from '../src/lib/as-heard.ts'

const near = (a, b, by = 0.3) => assert.ok(Math.abs(a - b) <= by, `${a} is not ${b}`)
const p = (db) => 10 ** (db / 10)
/** A sound: its power in some bands, and how much of it is the same on the two sides. */
const sound = (at, same = () => 1, loud = () => -15) => { const all = BANDS.map((f) => p(at(f))); return { seconds: 20, all, mono: all.map((x, i) => x * same(BANDS[i])), loud: Array.from({ length: 200 }, (_, i) => loud(i)) } }
const pop = (f) => -3 * Math.log2(Math.max(f, 80) / 80) - (f < 50 ? 12 : 0)
const said = (m) => Object.fromEntries(lost(m).map((x) => [x.id, x.n]))

test('a curve does what it says', () => {
  near(bends(['highpass', 400, -3.01], 400), -3.01); near(bends(['highpass', 400, -3.01], 100), -24, 0.5); near(bends(['peaking', 1000, 1, 6], 1000), 6, 0.01); near(bends(['lowshelf', 100, 0, 5], 20), 5, 0.1); near(bends(['highshelf', 5000, 0, -4], 18000), -4, 0.3)
})
test('each way takes away what it does not have', () => {
  const low = BANDS.map((f) => (f < 130 ? 1 : 0)), high = BANDS.map((f) => (f > 900 && f < 1100 ? 1 : 0))
  assert.ok(through('phone', low, low, false) < through('as_is', low, low, false) - 30); near(through('phone', high, high, false), through('as_is', high, high, false), 5); assert.ok(through('car', low, low, false) > through('as_is', low, low, false))
  for (const id of Object.keys(WAYS)) assert.ok(makeup(id) > -6 && makeup(id) <= 18, id + ' ' + makeup(id))
})
test('mono: the voice that was only on the two sides goes away', () => {
  const r = said(sound(pop, (f) => (f > 280 && f < 3600 ? p(-9) : 1))); assert.equal(r.mono_voice, 9); assert.equal(r.mono_bass, undefined)
  assert.equal(said(sound(pop, () => 0.5)).mono_fine, 0) // as wide as it can be, and nothing cancels out
  assert.ok(said(sound(pop, () => 0)).mono_gone > 40)
  assert.equal(said(sound(pop, (f) => (f < 180 ? p(-7) : 1))).mono_bass, 7)
})
test('a phone: what is only bass does not exist', () => {
  assert.ok(said(sound((f) => (f < 130 && f > 40 ? 0 : -60))).phone_gone >= 99); assert.ok(said(sound(pop)).phone_bass < 45); assert.ok('phone_fine' in said(sound((f) => (f > 300 && f < 4000 ? 0 : -40))))
})
test('a car: what is far quieter than the rest', () => {
  assert.equal(said(sound(pop, undefined, (i) => (i < 60 ? -40 : -15))).car_lost, 30); assert.equal(said(sound(pop)).car_fine, 0)
  assert.equal(said(sound(pop, undefined, (i) => (i % 5 ? -15 : -45))).car_fine, 0) // the pauses between two words
})
test('earbuds: what is sharp already', () => {
  assert.ok(said(sound((f) => pop(f) + (f > 2200 && f < 5700 ? 12 : 0))).buds_harsh >= 8); assert.ok('buds_fine' in said(sound(pop)))
})
test('silence says nothing', () => assert.deepEqual(lost({ seconds: 9, all: BANDS.map(() => 0), mono: BANDS.map(() => 0), loud: [] }), []))
