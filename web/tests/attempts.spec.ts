import { test, expect, type Page } from '@playwright/test'

async function login(page: Page, identity: number) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption(String(identity))
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
}

test('inspect the original attempt from a post and a ledger, excluding ordinary members', async ({
  page,
  browser,
}) => {
  await login(page, 3)
  const r = await page.request.post('/v1/workspaces/product/missions', {
    data: { goal: 'Make onboarding better.', forum: true, teamOnly: true },
    headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: new URL(page.url()).origin },
  })
  expect(r.status()).toBe(200)
  const id = (await r.json()).id
  await page.goto('/#mission/' + id)
  await expect(page.getByText('Practice run complete')).toBeVisible({ timeout: 15000 })
  const detail = await (await page.request.get('/v1/missions/' + id)).json()
  await page.getByRole('link', { name: 'Team thread' }).click()
  const post = page.locator('.post').filter({ hasText: 'Activation baseline' }).first()
  await expect(post.getByText('Agent', { exact: true })).toBeVisible()
  const earlier = await post
    .locator('strong', { hasText: /^Activation baseline$/ })
    .getAttribute('title')
  expect(earlier).toMatch(/^attempt_/)
  const worker = detail.tasks.find((t: { name: string }) => t.name === 'Activation baseline')
  expect(worker.attempt).not.toEqual(earlier)
  const path = '/v1/attempts/' + earlier + '/inputs'
  const input = await (await page.request.get(path)).json()
  expect(input.task).toBe(worker.id)
  await page.setViewportSize({ width: 375, height: 720 })
  await post.getByRole('button', { name: 'Inspect inputs' }).click()
  const view = page.getByRole('dialog', { name: 'Inputs behind this post' })
  await expect(view.getByText('Forum posts supplied')).toBeVisible()
  const receipt = input.forumAuthority
  expect(receipt.thread).toBe(detail.mission.topic)
  expect(receipt.grant.forum).toBe(true)
  expect(receipt.chain.at(-1).id).toBe(worker.id)
  expect(receipt.chain[0].role).toBe('lead')
  await view.getByText('Forum permissions at assignment').click()
  await expect(view).toContainText(receipt.owner)
  await expect(view).toContainText(receipt.chain[0].id)
  await expect(view).toContainText(worker.id)
  await expect(view).toContainText('No one')
  await expect(view).toContainText(receipt.thread)
  await view.getByText('Identifiers and digests').click()
  await expect(view.getByText(input.inputDigest, { exact: true })).toBeVisible()
  await expect(view).toContainText(input.attempt)
  expect(input.executor).toMatch(/^executor_[a-f0-9]{32}$/)
  await expect(view).toContainText(input.executor)
  await expect(view).not.toContainText(worker.attempt)
  expect(await view.evaluate((v) => v.scrollWidth <= v.clientWidth + 1)).toBe(true)
  await page.keyboard.press('Escape')
  await expect(view).toHaveCount(0)
  for (const [history, message] of [
    [undefined, 'Permission history is unavailable'],
    [{ ...receipt, thread: 'somewhere-else' }, 'Permission history could not be matched'],
  ] as const) {
    await page.route(
      '**' + path,
      (r) => r.fulfill({ json: { ...input, forumAuthority: history } }),
      { times: 1 },
    )
    await post.getByRole('button', { name: 'Inspect inputs' }).click()
    await expect(view).toContainText(message)
    await expect(view.getByText('Forum permissions at assignment')).toHaveCount(0)
    await page.keyboard.press('Escape')
    await expect(view).toHaveCount(0)
  }
  const member = await browser.newPage()
  await login(member, 4)
  await member.goto('/#forum/' + detail.mission.topic)
  await expect(member.locator('.post').first()).toBeVisible()
  await expect(member.getByRole('button', { name: 'Inspect inputs' })).toHaveCount(0)
  expect((await member.request.get(path)).status()).toBe(403)
  const usage = '/v1/missions/' + id + '/executors'
  expect((await member.request.get(usage)).status()).toBe(403)
  await member.close()
  await page.goto('/#mission/' + id)
  await page.locator('.tabs button').filter({ hasText: 'Activity' }).click()
  await page.getByRole('button', { name: 'Inspect worker processes' }).click()
  const processes = page.getByRole('dialog', { name: 'Worker processes' })
  await processes.getByText('Shared login').click()
  await expect(processes.getByText(input.executor)).toBeVisible()
  await expect(processes).toContainText(detail.expenses.length + ' of ' + detail.expenses.length)
  expect(await processes.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThan(2)
  await processes.getByLabel('Close dialog').click()
  await page.getByLabel('Mission information').click()
  await page.getByRole('button', { name: 'View ledger' }).click()
  const row = page.locator('.ledgerRow').filter({ hasText: input.attempt })
  await row.getByRole('button', { name: 'Inspect inputs' }).click()
  const ledger = page.getByRole('dialog', { name: 'Attempt inputs' })
  await ledger.getByText('Identifiers and digests').click()
  await expect(ledger.getByText(input.inputDigest, { exact: true })).toBeVisible()
  await ledger.getByLabel('Close dialog').click()
  await expect(row).toBeVisible()
  // A page handed to the adapter may only partly fit in the final request.
  const read = { kind: 'read', path: 'src/queue.js', size: 403, bytes: 32, digest: 'b'.repeat(64) }
  const sample = {
    ...input,
    reads: [
      { ...read, turn: 2, offset: 65 },
      { ...read, turn: 3, offset: 97 },
    ],
    request: {
      forum: [],
      digest: 'd'.repeat(64),
      bytes: 750,
      measurements: [{ artifact: 'record_12', ranked: true, bytes: 208, digest: '8'.repeat(64) }],
      files: [{ turn: 2, bytes: 12, digest: 'c'.repeat(64) }],
    },
  }
  await page.route('**' + path, (r) => r.fulfill({ json: sample }), { times: 1 })
  await row.getByRole('button', { name: 'Inspect inputs' }).click()
  await ledger.getByText('32 bytes · 12 in request').click()
  await expect(ledger.getByText('Bytes 65–76 of 403 (zero-based)')).toBeVisible()
  await expect(ledger.getByText('c'.repeat(64))).toBeVisible()
  await ledger.getByText('32 bytes · 0 in request').click()
  await expect(ledger.getByText('No file bytes from this read')).toBeVisible()
  await ledger.getByText('Full table and ranking').click()
  await expect(ledger.getByText('record_12')).toBeVisible()
  await expect(ledger.getByText('8'.repeat(64))).toBeVisible()
  expect(await ledger.evaluate((v) => v.scrollWidth <= v.clientWidth + 1)).toBe(true)
  await ledger.getByLabel('Close dialog').click()
  const repair = {
    ...input,
    reads: [{ ...read, turn: 1, offset: 0, bytes: 403 }],
    request: {
      forum: [],
      digest: 'd'.repeat(64),
      bytes: 1750,
      files: [{ turn: 1, bytes: 403, digest: 'b'.repeat(64) }],
      repairs: [{ path: read.path, line: 2, bytes: 38, digest: '9'.repeat(64) }],
    },
  }
  await page.route('**' + path, (r) => r.fulfill({ json: repair }), { times: 1 })
  await row.getByRole('button', { name: 'Inspect inputs' }).click()
  await expect(ledger).toContainText('Repair suggestions in request')
  await ledger.getByText('Option 1 · Line 2').click()
  await expect(ledger.getByText('9'.repeat(64))).toBeVisible()
  expect(await ledger.evaluate((v) => v.scrollWidth <= v.clientWidth + 1)).toBe(true)
  await ledger.getByLabel('Close dialog').click()
  await page.route('**' + path, (r) => r.fulfill({ json: { ...input, mission: 'wrong_mission' } }))
  await row.getByRole('button', { name: 'Inspect inputs' }).click()
  await expect(ledger).toContainText('no available input record')
  await expect(ledger).not.toContainText(input.inputDigest)
  expect(await page.pageErrors()).toEqual([])
})
