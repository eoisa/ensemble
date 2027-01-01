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
  const draft = page.getByRole('checkbox', { name: /Require a repeat request/ })
  const delivery = page.getByRole('combobox', { name: 'Deliverable' })
  await expect(draft).toHaveCount(0)
  await delivery.selectOption('report')
  await draft.check()
  await delivery.selectOption('change')
  await expect(draft).toHaveCount(0)
  await delivery.selectOption('report')
  await expect(draft).not.toBeChecked()
  await draft.check()
  await choices.nth(1).check()
  await expect(draft).toHaveCount(0)
  await choices.nth(1).uncheck()
  await expect(draft).not.toBeChecked()
  await draft.check()
  await page.getByRole('button', { name: 'On-device model', exact: true }).click()
  await expect(page.getByRole('region', { name: 'Mission settings' })).toContainText(
    'Tools allowed · activation',
  )
  expect(requests).toHaveLength(0)
  await page.getByRole('button', { name: 'Start mission' }).click()
  await expect(page.getByRole('alert')).toContainText('No external action')
  expect(requests).toHaveLength(1)
  expect(requests[0].tools).toEqual([tools[0].id])
  expect(requests[0].requireCheck).toBe(true)
  expect(requests[0].teamOnly).toBe(true)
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
  const check = {
    state: 'agreed',
    revision: 1,
    post: 'post_reviewed',
    origin: 'mission_initial',
    thread: 'thread_reviewed',
    tool: tools[0].id,
    key: 'activation',
    original: 'original_result',
    result: 'artifact_tool',
  }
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
    data.mission.crossCheck = check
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
  await expect(grants).toContainText('Counts agree')
  await expect(grants.getByRole('link', { name: /Original mission/ })).toHaveAttribute(
    'href',
    '#mission/mission_initial',
  )
  await grants.getByText('Evidence IDs').click()
  await expect(grants.getByText('original_result', { exact: true })).toBeVisible()
  const counts = page.getByRole('region', { name: 'Activation counts' })
  await expect(counts).toContainText('Requested by Analyst')
  await expect(counts).toContainText('260')
  await counts.getByText('Program and input receipt').click()
  await expect(counts).toContainText('attempt_caller')
  await expect(counts).toContainText('1'.repeat(64))
  let revision = 1,
    origin = false
  await page.route('**' + url + '/analysis', (r) =>
    r.fulfill({
      json: {
        mission: id,
        revision,
        items: [
          {
            ...tools[0],
            state: 'returned',
            crossCheck: origin
              ? {
                  ...check,
                  origin: id,
                  state: 'shared',
                  original: 'artifact_tool',
                  result: undefined,
                }
              : check,
            replies: origin
              ? [{ mission: 'mission_copy', revision: 1, state: 'delivered', outcome: 'agreed' }]
              : undefined,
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
  await expect(dialog).toContainText('Counts agree')
  await expect(dialog.locator('.toolRoute')).toHaveCount(2)
  origin = true
  await dialog.getByRole('button', { name: 'Refresh' }).click()
  await expect(dialog.getByRole('link', { name: /Counts agree/ })).toHaveAttribute(
    'href',
    '#mission/mission_copy',
  )
  expect(await dialog.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(1)
  revision = 2
  await dialog.getByRole('button', { name: 'Refresh' }).click()
  await expect(dialog).toContainText('Review the current revision')
  await expect(dialog.locator('.toolRoute')).toHaveCount(0)
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
})

for (const local of [true, false]) {
  test(
    'repeat a reviewed request only after independent consent on ' +
      (local ? 'device' : 'a connected account'),
    async ({ page }) => {
      const requests: { id?: string; body: unknown }[] = []
      const thread = {
        id: 'thread_reviewed',
        title: 'Repeatability check',
        private: false,
        owner: 'alex',
        members: [],
        revision: 1,
        created: new Date().toISOString(),
      }
      const item = {
        id: 'post_reviewed',
        mission: 'mission_sender',
        thread: thread.id,
        author: 'lead',
        intent: 'proposal',
        text: 'Repeat one calculation.',
        created: thread.created,
        allowAgents: true,
        agentSnapshot: tools[0].snapshot,
        agentVersion: 'c'.repeat(64),
        route: local ? 'local' : 'models',
        checkRequest: {
          key: 'activation',
          tool: tools[0].id,
          revision: 1,
          artifact: 'artifact_original',
        },
      }
      let dispute = false
      await page.route('**/v1/overview', async (r) => {
        const response = await r.fetch()
        if (!response.ok()) return r.fulfill({ response })
        const data = await response.json()
        data.sources.find((s: { id: string }) => s.id === item.agentSnapshot).agentVersion =
          item.agentVersion
        await r.fulfill({
          response,
          json: {
            ...data,
            device: local,
            tools,
            routes: local ? {} : { lead: 'openai/test-model', analyst: 'anthropic/other' },
          },
        })
      })
      await page.route('**/v1/workspaces/product/forum', async (r) => {
        const posted = { ...item, challenges: dispute ? 'open' : undefined }
        await r.fulfill({
          json: { topics: [{ thread, count: 1 }], discussion: { thread, posts: [posted] } },
        })
      })
      await page.route('**/v1/workspaces/product/missions', async (r) => {
        requests.push({
          id: r.request().headers()['idempotency-key'],
          body: r.request().postDataJSON(),
        })
        await r.fulfill({ status: 403, json: { error: 'No external action in this test' } })
      })
      const width = local ? 375 : 1440
      await page.setViewportSize({ width, height: 780 })
      await login(page)
      await page.goto('/#forum/' + thread.id)
      const review = page.getByRole('button', { name: 'Review a repeat' })
      await review.click()
      const modal = page.getByRole('dialog', { name: 'Review a repeat' })
      await expect(modal).toContainText(local ? 'On-device Qwen' : 'openai/test-model')
      await modal.getByText('Review inputs and program').click()
      await expect(modal.getByText(tools[0].id, { exact: true })).toBeVisible()
      const send = modal.getByRole('button', { name: 'Start independent check' })
      const allow = modal.getByRole('checkbox')
      await expect(send).toBeDisabled()
      if (!local) {
        const budget = modal.getByLabel('Spending limit', { exact: false })
        await expect(allow).toBeDisabled()
        for (const amount of ['0', '5e2', '-1', '5000000000', '0.0000006']) {
          await budget.fill(amount)
          await expect(allow).toBeDisabled()
        }
        await budget.fill('0.25')
        await allow.check()
        await budget.fill('0.50')
        await expect(allow).not.toBeChecked()
        await expect(send).toBeDisabled()
      }
      await allow.check()
      expect(requests).toHaveLength(0)
      await send.click()
      await expect(modal.getByRole('alert')).toContainText('No external action')
      expect(requests).toHaveLength(1)
      expect(requests[0].body).toEqual({
        mode: local ? 'local' : 'connected',
        ...(local ? { localModel: 'ensemble-qwen3-4b' } : { budget: 500000 }),
        deliverable: 'report',
        snapshot: item.agentSnapshot,
        forum: true,
        repeatPost: item.id,
        tools: [tools[0].id],
      })
      await send.click()
      await expect.poll(() => requests.length).toBe(2)
      expect(requests[0].id).toBeTruthy()
      expect(requests[0]).toEqual(requests[1])
      expect(await modal.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThanOrEqual(1)
      await modal.getByRole('button', { name: 'Close dialog' }).click()
      await review.click()
      await expect(allow).not.toBeChecked()
      await expect(send).toBeDisabled()
      dispute = true
      await page.reload()
      await expect(page.getByText('Resolve the challenge before starting a repeat.')).toBeVisible()
      await expect(review).toHaveCount(0)
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
        width,
      )
      expect(requests).toHaveLength(2)
    },
  )
}
