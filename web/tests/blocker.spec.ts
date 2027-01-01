import { test, expect } from '@playwright/test'
import type { Detail } from '../src/api'

test('separate a reported constraint from controls and clear advice on a new revision', async ({
  page,
}) => {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption('0')
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
  const origin = new URL(page.url()).origin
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

for (const width of [375, 1440]) {
  test(`bind an owner reply to the current missing-input stop at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 820 })
    await page.goto('/')
    await page.getByLabel('Demo identity').selectOption('0')
    await page.getByRole('button', { name: 'Continue' }).click()
    await expect(page.getByText('Recent missions')).toBeVisible()
    const origin = new URL(page.url()).origin
    const response = await page.request.post('/v1/workspaces/product/missions', {
      data: { goal: 'Compare onboarding for the selected period ' + crypto.randomUUID().slice(-8) },
      headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: origin },
    })
    expect(response.status()).toBe(200)
    const { id } = await response.json()
    const url = '/v1/missions/' + id
    const saved = (await (await page.request.get(url)).json()) as Detail
    // Route just the stop and submission. Database tests exercise the real
    // permission checks, version conflict and next admission.
    const reason = 'Which month should the team use?'
    const blocker: NonNullable<Detail['mission']['blocker']> = {
      role: 'lead',
      category: 'missing_input',
      label: 'Missing input',
      guidance: 'Keep credentials out of the conversation.',
    }
    const mission = { ...saved.mission, state: 'blocked', blocker, result: reason, generation: 4 }
    const detail: Detail = {
      ...saved,
      mission,
      effects: [],
      expenses: [],
      messages: [
        {
          author: 'lead',
          kind: 'blocked',
          text: reason,
          revision: 1,
          id: 'msg_period',
          at: mission.updated,
          blocker,
        },
      ],
    }
    const sent: { body: unknown; key?: string }[] = []
    await page.route('**' + url, (r) => r.fulfill({ json: detail }))
    await page.route('**' + url + '/commands', async (r) => {
      sent.push({ body: r.request().postDataJSON(), key: r.request().headers()['idempotency-key'] })
      if (sent.length === 1)
        return r.fulfill({ status: 503, json: { error: 'No response. Please retry.' } })
      detail.mission = {
        ...mission,
        state: 'running',
        revision: 2,
        generation: 5,
        result: undefined,
        blocker: undefined,
      }
      await r.fulfill({ json: { id, state: 'running' } })
    })
    await page.goto('/#mission/' + id)
    const open = page.getByRole('button', { name: 'Add missing detail' })
    await open.click()
    const dialog = page.getByRole('dialog', { name: 'Add missing detail' })
    await expect(dialog).toContainText(mission.goal)
    await expect(dialog).toContainText(reason)
    await expect(dialog).toContainText('Prior charges')
    const answer = dialog.getByLabel('Your clarification')
    const submit = dialog.getByRole('button', { name: 'Start revision 2' })
    await expect(submit).toBeDisabled()
    await answer.fill('界'.repeat(700))
    await expect(submit).toBeDisabled()
    await expect(dialog.getByRole('alert')).toBeVisible()
    await dialog.getByRole('button', { name: 'Cancel' }).click()
    await open.click()
    await expect(answer).toHaveValue('')
    expect(sent).toHaveLength(0)
    await answer.fill('Use the June cohort.')
    expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth + 1)).toBe(true)
    await submit.click()
    await expect(dialog.getByRole('alert')).toContainText('Please retry')
    await expect(answer).toHaveValue('Use the June cohort.')
    await submit.click()
    await expect(dialog).toHaveCount(0)
    await expect(open).toHaveCount(0)
    expect(sent).toHaveLength(2)
    expect(sent[0].body).toEqual({
      action: 'clarify',
      revision: 1,
      generation: 4,
      text: 'Use the June cohort.',
    })
    expect(sent[0].key).toBeTruthy()
    expect(sent[0]).toEqual(sent[1])
    // Safety reports never offer the missing-input control.
    detail.mission = { ...mission, generation: 6, blocker: { ...blocker, category: 'safety' } }
    detail.messages[0].blocker = detail.mission.blocker
    await page.reload()
    await expect(page.getByRole('complementary', { name: 'Review this decision' })).toBeVisible()
    await expect(open).toHaveCount(0)
    expect(sent).toHaveLength(2)
  })
}

for (const width of [375, 1440]) {
  test(`wait for the owner before assigning anyone at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 820 })
    await page.goto('/')
    await page.getByLabel('Demo identity').selectOption('0')
    await page.getByRole('button', { name: 'Continue' }).click()
    await page.getByLabel('Mission goal').fill('Review the invitation experience')
    await page.getByRole('button', { name: 'Practice run', exact: true }).click()
    await page.getByLabel('Wait for my answer').check()
    await page.getByRole('button', { name: 'Practice run', exact: true }).click()
    await expect(page.getByLabel('Mission settings')).toContainText('Waiting for your answer')
    await page.getByRole('button', { name: 'Save and wait for input' }).click()
    await expect(page.getByText('Owner instruction · Waiting for the owner')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Resume' })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Change objective' })).toHaveCount(0)
    await expect(page.locator('.taskItem')).toHaveCount(0)
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    )
    if (width === 1440) {
      const current = page.url()
      await page.getByRole('link', { name: 'Workspace', exact: true }).click()
      await page.getByRole('button', { name: 'Pause all work' }).click()
      await expect(page.getByRole('button', { name: 'Reopen workspace' })).toBeVisible()
      await page.goto(current)
      await expect(page.getByText('Workspace admission suspended').first()).toBeVisible()
      await expect(page.getByRole('button', { name: 'Add missing detail' })).toHaveCount(0)
      await page.getByRole('link', { name: 'Workspace', exact: true }).click()
      await page.getByRole('button', { name: 'Reopen workspace' }).click()
      await page.getByLabel('Reason').fill('Owner hold restored')
      await page.getByRole('button', { name: 'Confirm reopen' }).click()
      await expect(page.getByRole('button', { name: 'Pause all work' })).toBeVisible()
      await page.goto(current)
    }
    await page.reload()
    await page.getByRole('button', { name: 'Add missing detail' }).click()
    const dialog = page.getByRole('dialog', { name: 'Add missing detail' })
    await expect(dialog).toContainText(
      width === 1440 ? 'Workspace admission suspended' : 'No one has been assigned',
    )
    await dialog.getByLabel('Your clarification').fill('Review only the sign-in return.')
    await dialog.getByRole('button', { name: 'Start revision 2' }).click()
    await expect(page.getByText('Owner clarification · Rev 2')).toBeVisible()
    await expect(page.getByText('Practice run complete')).toBeVisible({ timeout: 20000 })
    await expect(page.getByRole('button', { name: 'Add missing detail' })).toHaveCount(0)
    expect(await page.pageErrors()).toEqual([])
  })
}

test('a scheduler rejection is distinct from a request for more authority', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption('0')
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
  const origin = new URL(page.url()).origin
  const created = await page.request.post('/v1/workspaces/product/missions', {
    data: { goal: 'Review repeated changes ' + crypto.randomUUID().slice(-8) },
    headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: origin },
  })
  expect(created.status()).toBe(200)
  const { id } = await created.json(),
    url = '/v1/missions/' + id
  const d: Detail = await (await page.request.get(url)).json()
  const reason =
    'The last proposal duplicated an earlier candidate and the assignment reached its retry limit.'
  d.mission = {
    ...d.mission,
    state: 'blocked',
    result: reason,
    blocker: {
      role: 'runtime',
      category: 'duplicate_patch',
      label: 'Repeated change',
      guidance: 'Review the earlier change and its verification result.',
    },
  }
  const writes: string[] = []
  await page.route('**' + url + '/commands', async (r) => {
    writes.push(r.request().method())
    await r.fulfill({ status: 403, json: { error: 'No controls in this view' } })
  })
  await page.route('**' + url, (r) => r.fulfill({ json: d }))
  await page.goto('/#mission/' + id)
  const stop = page.getByRole('complementary', { name: 'Stopped by Ensemble' })
  await expect(stop).toContainText('Stopped by Ensemble · Repeated change')
  await expect(stop).toContainText('Review the earlier change')
  await expect(page.getByText(reason, { exact: true })).toHaveCount(1)
  await expect(page.getByText('Add missing detail')).toHaveCount(0)
  await expect(page.getByText(/Lead reported/)).toHaveCount(0)
  await page.setViewportSize({ width: 360, height: 720 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360)
  await stop.getByRole('button', { name: 'Review activity' }).click()
  await expect(page.locator('.tabs button').filter({ hasText: 'Activity' })).toBeVisible()
  expect(writes).toEqual([])
  d.mission = { ...d.mission, state: 'running', blocker: undefined, result: undefined }
  await page.reload()
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
  await expect(stop).toHaveCount(0)
  expect(writes).toEqual([])
})
