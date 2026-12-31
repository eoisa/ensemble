import { test, expect } from '@playwright/test'
import type { Page } from '@playwright/test'

async function login(page: Page, identity: number) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption(String(identity))
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
}
async function send(page: Page, path: string, data: object) {
  const res = await page.request.post('/v1/' + path, {
    data,
    headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: 'http://127.0.0.1:7312' },
  })
  expect(res.status(), await res.text()).toBe(200)
  return (await res.json()).id as string
}

test('oversight pages, grant revocation and an offline expiry on a remote page', async ({
  page,
  browser,
}) => {
  const member = await browser.newPage()
  const reviewer = await browser.newPage()
  await reviewer.clock.install()
  await Promise.all([login(page, 3), login(member, 4), login(reviewer, 5)])
  let last = ''
  let source = ''
  for (let i = 1; i <= 14; i++) {
    const owner = i % 2 ? page : member
    const id = await send(owner, 'workspaces/product/threads', {
      title: 'Restricted report ' + i,
      private: true,
    })
    source = await send(owner, 'threads/' + id + '/posts', {
      text: 'Restricted source under review ' + i,
      intent: 'finding',
    })
    await send(owner, 'posts/' + source + '/report', { category: 'privacy' })
    await send(page, 'threads/' + id + '/reviews', {
      reviewer: 'jo',
      case: 'CASE-' + String(i).padStart(3, '0'),
    })
    last = id
  }
  for (const route of ['incidents', 'reviews'])
    expect((await member.request.get('/v1/' + route)).status()).toBe(403)
  await page.getByRole('link', { name: /Oversight/ }).click()
  await expect(page.getByRole('button', { name: /Open 14/ })).toBeVisible()
  await expect(page.locator('.caseCard')).toHaveCount(12)
  const grants = page.getByRole('region', { name: 'Temporary review access' })
  await grants.getByRole('button', { name: 'Next review grants' }).click()
  const grant = grants.locator('.memberLine').filter({ hasText: 'CASE-014' })
  await expect(grant).toContainText(last)

  await reviewer.getByRole('link', { name: /Oversight/ }).click()
  await reviewer.getByRole('button', { name: 'Next incidents' }).click()
  const card = reviewer.locator('.caseCard').filter({ hasText: source })
  await expect(card).toContainText('Temporary access until')
  await card.getByRole('button', { name: 'Inspect source' }).click()
  const dialog = reviewer.getByRole('dialog', { name: 'Reported source' })
  await expect(dialog).toContainText('Restricted source under review 14')
  await grant.getByRole('button', { name: 'Revoke access' }).click()
  const revoke = page.getByRole('dialog')
  await expect(revoke).toContainText('CASE-014')
  await revoke.getByLabel('Reason').fill('Case closed')
  await revoke.getByRole('button', { name: 'End access' }).click()
  await expect(dialog).not.toBeVisible()
  await expect(card).toHaveCount(0)
  await expect(reviewer.getByRole('button', { name: /Open 13/ })).toBeVisible()
  await expect(page.getByRole('button', { name: /Open 14/ })).toBeVisible()
  await expect(grant).toHaveCount(0)
  await reviewer.setViewportSize({ width: 360, height: 780 })
  const visible = reviewer.locator('.caseCard')
  await expect(visible).toHaveCount(1)
  await expect(visible).toContainText('Temporary access until')
  expect(await reviewer.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
    360,
  )
  await visible.getByRole('button', { name: 'Inspect source' }).click()
  await expect(dialog).toContainText('Restricted source under review 13')
  await reviewer.context().setOffline(true)
  await reviewer.clock.fastForward(61 * 60 * 1000)
  await expect(reviewer.getByText('Review access has changed')).toBeVisible()
  await expect(dialog).not.toBeVisible()
  await expect(reviewer.getByText('Restricted source under review 13')).toHaveCount(0)
  await reviewer.context().setOffline(false)
  await reviewer.getByRole('button', { name: 'Check access' }).click()
  await expect(reviewer.getByRole('button', { name: /Open 13/ })).toBeVisible()
  for (const p of [member, reviewer, page]) expect(await p.pageErrors()).toEqual([])
  await reviewer.close()
  await member.close()
})

for (const width of [320, 375, 1440]) {
  test(`a challenge blocked by a posting limit has its own accuracy notice at ${width}px`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height: 800 })
    const item = {
      id: 'case_limit',
      category: 'accuracy',
      reason: 'A posting limit prevented a cited challenge. Check the original evidence.',
      state: 'open',
      actor: 'attempt_' + 'r'.repeat(26),
      affected: 0,
      missions: [],
      unpostedChallenge: true,
      source: 'post_' + 's'.repeat(26),
      created: '2026-01-03T08:18:00Z',
    }
    await page.route('**/v1/overview', async (r) => {
      const response = await r.fetch()
      if (!response.ok()) {
        await r.fulfill({ response })
        return
      }
      const json = await response.json()
      await r.fulfill({
        response,
        json: { ...json, incidents: [item], incidentNext: '', openIncidents: 1 },
      })
    })
    await page.route('**/v1/incidents?state=*', (r) =>
      r.fulfill({ json: { items: [item], open: 1, closed: 0 } }),
    )
    await login(page, 0)
    const menu = page.getByRole('button', { name: 'Menu', exact: true })
    if (await menu.isVisible()) await menu.click()
    await page.getByRole('link', { name: /Oversight/ }).click()
    const card = page.locator('.caseCard').filter({ hasText: item.source })
    await expect(card).toContainText('Automatic accuracy report · ' + item.actor)
    await expect(card).toContainText('The team did not receive this objection.')
    await expect(card).not.toContainText('Reported directly')
    await expect(card.getByRole('button', { name: 'Inspect source' })).toBeVisible()
    await expect(card.getByRole('button', { name: 'Resolve incident' })).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    )
  })
}
