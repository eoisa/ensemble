import { test, expect, type Page } from '@playwright/test'

async function login(page: Page, identity: number) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption(String(identity))
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
}

test('follow a publication back to its exact authors and protect the record', async ({
  page,
  browser,
}) => {
  test.setTimeout(60_000)
  const member = await browser.newPage()
  const peer = await browser.newPage()
  await Promise.all([login(page, 0), login(member, 1), login(peer, 3)])
  const origin = new URL(page.url()).origin
  const headers = { 'Idempotency-Key': crypto.randomUUID(), Origin: origin }
  const create = await page.request.post('/v1/workspaces/product/missions', {
    data: { goal: 'Make onboarding better.', forum: true, teamOnly: true },
    headers,
  })
  expect(create.status()).toBe(200)
  const { id } = await create.json()
  await page.goto('/#mission/' + id)
  await expect(page.getByText('Practice run complete')).toBeVisible({ timeout: 30000 })
  const ref = 'local://' + id + '/2-pull-request'
  const path = '/v1/workspaces/product/delivery'
  const lookup = (p: Page, reference: string) =>
    p.request.post(path, {
      data: { reference },
      headers: { Origin: origin },
    })
  const ok = await lookup(page, ref)
  expect(ok.status(), await ok.text()).toBe(200)
  const record = await ok.json()
  expect(record.mission).toBe(id)
  expect(record.rounds[0].matched).toBe('2-pull-request')
  const change = record.rounds[0].change
  expect(change.verification.attempt).not.toBe(change.patch.attempt)
  expect((await lookup(peer, ref)).status()).toBe(404)
  expect((await lookup(member, ref)).status()).toBe(403)
  expect((await lookup(page, 'https://other.invalid/example')).status()).toBe(400)
  await expect(member.getByText('Trace a publication link')).toHaveCount(0)

  await page.locator('.tabs button').filter({ hasText: 'Evidence' }).click()
  await page.getByRole('button', { name: 'Inspect publication record' }).click()
  const panel = page.getByRole('region', { name: 'Publication record' })
  await expect(panel).toContainText('Independent check passed')
  await panel.getByText('Assignment and receipts').first().click()
  await expect(panel.getByText(change.patch.attempt, { exact: true })).toBeVisible()
  await panel.getByText('Inspect inputs').first().click()
  await expect(page.getByRole('dialog')).toBeVisible()
  await page.keyboard.press('Escape')

  await page.goto('/')
  await page.getByLabel('Mission goal').fill('Keep this draft')
  await page.getByRole('button', { name: 'Trace a publication link' }).click()
  const sent: string[] = []
  page.on('request', (req) => {
    if (req.url().endsWith(path)) sent.push(req.postDataJSON().reference)
    expect(req.url()).not.toContain('local://')
  })
  await page.getByLabel('Publication link', { exact: true }).fill(ref)
  await expect(panel).toHaveCount(0)
  expect(sent).toHaveLength(0)
  await page.getByRole('button', { name: 'Trace link', exact: true }).click()
  await expect(panel).toContainText('Independent check passed')
  expect(sent).toEqual([ref])
  await expect(page.getByLabel('Mission goal')).toHaveValue('Keep this draft')
  await page.setViewportSize({ width: 360, height: 780 })
  await panel.getByText('Assignment and receipts').last().click()
  await expect(panel.getByText(change.verification.attempt, { exact: true })).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360)
  await panel.getByRole('link', { name: 'Open mission' }).click()
  await expect(page).toHaveURL(new RegExp('#mission/' + id + '$'))
  await member.close()
  await peer.close()
})
