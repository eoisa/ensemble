import { test, expect } from '@playwright/test'
import type { Detail } from '../src/api'

test('separate a reported constraint from controls and clear advice on a new revision', async ({
  page,
}) => {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption('0')
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
  const origin = 'http://127.0.0.1:7312'
  const created = await page.request.post('/v1/workspaces/product/missions', {
    data: { goal: 'Review onboarding inputs ' + crypto.randomUUID().slice(-8) },
    headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: origin },
  })
  expect(created.status()).toBe(200)
  const { id } = await created.json()
  const url = '/v1/missions/' + id
  // The model-free demo does not request decisions of its own. Use a
  // captured detail shape here. Real block/resume runs in the database tests.
  const baseline = (await (await page.request.get(url)).json()) as Detail
  const reason = 'I need the date range for the original comparison.'
  const blocker: NonNullable<Detail['mission']['blocker']> = {
    role: 'lead',
    category: 'missing_input',
    label: 'Missing input',
    guidance:
      'Check which input is absent. A revised objective can supply non-sensitive context. Keep credentials out of the conversation.',
  }
  const d: Detail = {
    ...baseline,
    mission: { ...baseline.mission, state: 'blocked', blocker, result: reason },
    messages: [
      {
        author: 'lead',
        kind: 'blocked',
        text: reason,
        revision: baseline.mission.revision,
        id: 'msg_reason',
        at: baseline.mission.updated,
        blocker,
      },
    ],
  }
  const writes: string[] = []
  await page.route('**' + url + '/commands', async (r) => {
    writes.push(r.request().method())
    await r.fulfill({ status: 403, json: { error: 'No controls in this view' } })
  })
  await page.route('**' + url, (r) => r.fulfill({ json: d }))
  await page.goto('/#mission/' + id)
  const guide = page.getByRole('complementary', { name: 'Review this decision' })
  await expect(guide).toContainText('Keep credentials out')
  await expect(page.getByText('Lead reported · Missing input')).toBeVisible()
  await expect(page.getByText(reason, { exact: true })).toHaveCount(1)
  await guide.getByRole('button', { name: 'Review evidence' }).click()
  await expect(page.locator('.tabs button').filter({ hasText: 'Evidence' })).toBeVisible()
  expect(writes).toEqual([])
  d.mission = {
    ...d.mission,
    revision: d.mission.revision + 1,
    state: 'running',
    blocker: undefined,
    result: undefined,
  }
  await page.reload()
  await expect(page.getByText('Lead reported · Missing input')).toBeVisible()
  await expect(guide).toHaveCount(0)
  expect(writes).toEqual([])
})
