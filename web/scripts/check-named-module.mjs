import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

// This test has no API, database or model credentials. Never feed source
// from the delivery to import(). Only evaluate the two fixed fixtures.
const event = process.argv[2] === '--event'
const before = event
  ? `export function canFinish(event) {
  if (!event.verified) return false;
  return event.completed > event.required;
}
`
  : `export function canFinish(verified, completed, required) {
  if (!verified) return false;
  return completed > required;
}
`
const after = before.replace(' > ', ' >= ')
const supplied = JSON.parse(readFileSync(0, 'utf8'))
if (
  !Array.isArray(supplied) ||
  supplied.length !== 2 ||
  supplied[0] !== before ||
  supplied[1] !== after
) {
  throw new Error('Named module differs from the two fixed reference files')
}
let checked = 0
for (const fixture of [before, after]) {
  const { canFinish } = await import('data:text/javascript,' + encodeURIComponent(fixture))
  const evaluate = (verified, completed, required) =>
    event ? canFinish({ verified, completed, required }) : canFinish(verified, completed, required)
  let passed = 0
  for (const verified of [false, true]) {
    for (let completed = 0; completed <= 127; completed++) {
      for (let required = 32; required <= 159; required++) {
        const ready = evaluate(verified, completed, required)
        if (ready === (verified && required <= completed)) passed++
        checked++
      }
    }
  }
  assert.equal(passed, fixture === before ? 32672 : 32768)
  assert.equal(evaluate(true, 2, 2), fixture === after)
}
console.log('Named module reference matched both source files across', checked, 'decisions')
