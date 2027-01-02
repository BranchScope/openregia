import assert from 'node:assert/strict'
import { test } from 'node:test'
import { spanOf } from '../src/lib/span.ts'

const at = (day, hour = 0, min = 0) => new Date(2027, 0, day, hour, min) // January 3, 2027 is a Sunday
const is = (kind, now, from, until) => assert.deepEqual(spanOf(kind, now), { ...(from ? { from: from.toISOString() } : {}), ...(until ? { until: until.toISOString() } : {}) })

test('this weekend begins on Saturday, or now when it is already here', () => {
  is('weekend', at(6, 15), at(9), at(11)) // Wednesday
  is('weekend', at(9, 15), null, at(11))
  is('weekend', at(10, 23, 59), null, at(11))
  is('weekend', at(11), at(16), at(18)) // Monday: the next one
})
test('until Sunday at 8 PM is always to come', () => {
  is('sunday', at(6, 15), null, at(10, 20))
  is('sunday', at(10, 19, 59), null, at(10, 20))
  is('sunday', at(10, 20), null, at(17, 20))
})
test('today, a week, and always', () => {
  is('today', at(6, 23, 59), null, at(7))
  is('week', at(6, 15, 30), null, at(13, 15, 30))
  is('always', at(6))
})
