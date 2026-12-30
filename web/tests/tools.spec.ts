import { test, expect } from '@playwright/test'
import type { Page } from '@playwright/test'

const tools = Array.from('abcde', (k, i) => ({
  key: i === 0 ? 'activation' : 'count_' + k,
  id: k.repeat(64),
  roles: ['lead', 'analyst'],
  source: 'f'.repeat(64),
  sha256: '7'.repeat(64),
  snapshot: 'studio-demo',
  files: ['events.csv'],
  fields: ['direct_missed', 'invitation_missed'],
  purpose: 'Count missed first projects.',
}))
async function login(page: Page) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption('0')
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
}

test('analysis tools require explicit selection bound to the current source and mode', async ({
  page,
}) => {
  const requests: Record<string, unknown>[] = []
  await page.route('**/v1/overview', async (r) => {
    const response = await r.fetch()
    if (!response.ok()) return r.fulfill({ response })
    const data = await response.json()
    await r.fulfill({
      response,
      json: {
        ...data,
        device: true,
        tools,
        sources: [...data.sources, { id: 'different', name: 'Other project', base: 'base' }],
      },
    })
  })
  await page.route('**/v1/workspaces/product/missions', async (r) => {
    requests.push(r.request().postDataJSON())
    await r.fulfill({ status: 403, json: { error: 'No external action in this test' } })
  })
  await page.setViewportSize({ width: 375, height: 720 })
  await login(page)
  await page.getByRole('button', { name: 'Try a Qwen team' }).click()
  await page.getByRole('button', { name: 'On-device model', exact: true }).click()
  const picker = page.getByRole('region', { name: 'Analysis tools' })
  const choices = picker.getByRole('checkbox')
  await expect(choices).toHaveCount(5)
  await expect(choices.first()).not.toBeChecked()
  await picker.getByText('Inputs and permissions').first().click()
  await expect(picker.locator('details[open]')).toContainText('events.csv')
  await expect(picker.locator('details[open]')).toContainText(tools[0].sha256)
  await expect(picker.locator('details[open]')).toContainText('Lead, Analyst')
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
  for (let i = 0; i < 4; i++) await choices.nth(i).check()
  await expect(choices.nth(4)).toBeDisabled()
  const source = page.getByRole('combobox', { name: 'Product source' })
  await source.selectOption('different')
  await expect(picker).toHaveCount(0)
  await source.selectOption('studio-demo')
  await expect(choices.first()).not.toBeChecked()
  await choices.first().check()
  const mode = page.getByRole('combobox', { name: 'Execution' })
  await mode.selectOption('local')
  await expect(picker).toHaveCount(0)
  await mode.selectOption('device')
  await expect(choices.first()).not.toBeChecked()
  await choices.first().check()
  await page.getByRole('button', { name: 'On-device model', exact: true }).click()
  await expect(page.getByRole('region', { name: 'Mission settings' })).toContainText(
    'Tools allowed · activation',
  )
  expect(requests).toHaveLength(0)
  await page.getByRole('button', { name: 'Start mission' }).click()
  await expect(page.getByRole('alert')).toContainText('No external action')
  expect(requests).toHaveLength(1)
  expect(requests[0].tools).toEqual([tools[0].id])
  expect(JSON.stringify(requests[0])).not.toContain('events.csv')
})

test('tool evidence distinguishes permission from execution and exposes counts and provenance', async ({
  page,
}) => {
  await login(page)
  const response = await page.request.post('/v1/workspaces/product/missions', {
    data: { goal: 'Make onboarding better.' },
    headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: 'http://127.0.0.1:7312' },
  })
  expect(response.status()).toBe(200)
  const id = (await response.json()).id
  const url = '/v1/missions/' + id
  await expect
    .poll(async () => (await (await page.request.get(url)).json()).mission.state, {
      timeout: 15000,
    })
    .toBe('delivered')
  await page.route('**' + url, async (r) => {
    const base = await r.fetch()
    const data = await base.json()
    const grant = {
      ...tools[0],
      attempts: 1,
      result: 'artifact_tool',
      revision: 1,
      requesterRole: 'analyst',
    }
    data.mission.tools = [grant, tools[1]]
    data.artifacts.push({
      ...data.artifacts[0],
      id: grant.result,
      title: 'Analysis · activation',
      kind: 'tool',
      hash: grant.id,
      verified: undefined,
      body: 'activation · direct_missed=210, invitation_missed=260',
      tool: {
        ...tools[0],
        values: [210, 260],
        input: '1'.repeat(64),
        requestedBy: 'attempt_caller',
        parent: 'task_owner',
        requesterRole: 'analyst',
        attempt: 1,
      },
    })
    await r.fulfill({ response: base, json: data })
  })
  await page.setViewportSize({ width: 375, height: 780 })
  await page.goto('/#mission/' + id)
  await page.getByRole('button', { name: 'Review evidence' }).click()
  const grants = page.getByRole('region', { name: 'Tool permissions' })
  await expect(grants).toContainText('Counts returned')
  await expect(grants).toContainText('Unused this revision')
  const counts = page.getByRole('region', { name: 'Activation counts' })
  await expect(counts).toContainText('Requested by Analyst')
  await expect(counts).toContainText('260')
  await counts.getByText('Program and input receipt').click()
  await expect(counts).toContainText('attempt_caller')
  await expect(counts).toContainText('1'.repeat(64))
  let revision = 1
  await page.route('**' + url + '/analysis', (r) =>
    r.fulfill({
      json: {
        mission: id,
        revision,
        items: [
          {
            ...tools[0],
            state: 'returned',
            requests: 3,
            counts: { artifact: 'artifact_tool', body: 'direct_missed=210' },
            audience: [
              { provider: 'local/qwen', role: 'lead', requests: 1 },
              { provider: 'local/qwen', role: 'analyst', requests: 2 },
            ],
          },
          { ...tools[1], state: 'unused', requests: 0, audience: [] },
        ],
      },
    }),
  )
  await grants.getByRole('button', { name: 'Inspect model requests' }).click()
  const dialog = page.getByRole('dialog', { name: 'Analysis in model requests' })
  await expect(dialog).toContainText('3 approved requests')
  await expect(dialog.locator('.toolRoute')).toHaveCount(2)
  revision = 2
  await dialog.getByRole('button', { name: 'Refresh' }).click()
  await expect(dialog).toContainText('Review the current revision')
  await expect(dialog.locator('.toolRoute')).toHaveCount(0)
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
})
