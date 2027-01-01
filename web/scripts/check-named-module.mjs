import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

// This test has no API, database or model credentials. Never feed source
// from the delivery to import(). Only evaluate the two fixed fixtures.
const before = `export function canFinish(verified, completed, required) {
  if (!verified) return false;
  return completed > required;
}
`
const after = before.replace('completed > required', 'completed >= required')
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
  let passed = 0
  for (const verified of [false, true]) {
    for (let completed = 0; completed <= 127; completed++) {
      for (let required = 32; required <= 159; required++) {
        const ready = canFinish(verified, completed, required)
        if (ready === (verified && required <= completed)) passed++
        checked++
      }
    }
  }
  assert.equal(passed, fixture === before ? 32672 : 32768)
  assert.equal(canFinish(true, 2, 2), fixture === after)
}
console.log('Named module reference matched both source files across', checked, 'decisions')
