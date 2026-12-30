import { test, expect, type Page } from '@playwright/test'

async function open(page: Page, user: number) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption(String(user))
  await page.getByRole('button', { name: 'Continue' }).click()
  await page.getByRole('link', { name: 'Workspace', exact: true }).click()
  await expect(page.getByText('Workspace limits')).toBeVisible()
}

test('scheduler samples are scoped to workspace and disappear after a failed refresh', async ({
  page,
  browser,
}) => {
  await open(page, 0)
  const card = page.getByRole('region', { name: 'Worker check-ins' })
  const button = card.getByRole('button', { name: 'Inspect check-ins' })
  await expect(button).toBeVisible()
  const direct = await (await page.request.get('/v1/fleet')).json()
  expect(direct).toMatchObject({
    windowSeconds: 30,
    recent: 1,
    sharedSlots: 8,
    exclusiveSlots: 0,
    items: [{ shared: true, recent: true, poolTag: 'shared' }],
  })
  const own = direct.items[0].executor
  const peer = await browser.newPage()
  await open(peer, 3)
  const other = await (await peer.request.get('/v1/fleet')).json()
  expect(other.items[0].executor).not.toEqual(own)
  expect(JSON.stringify(other)).not.toContain(own)
  const member = await browser.newPage()
  await open(member, 4)
  await expect(member.getByRole('region', { name: 'Worker check-ins' })).toHaveCount(0)
  expect((await member.request.get('/v1/fleet')).status()).toBe(403)
  await member.close()
  await peer.close()
  await page.setViewportSize({ width: 375, height: 720 })
  await button.click()
  const dialog = page.getByRole('dialog', { name: 'Process check-ins' })
  await dialog.locator('summary').first().click()
  await expect(dialog.getByText(own, { exact: true })).toBeVisible()
  expect(await dialog.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThan(2)
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
  await page.route('**/v1/fleet?*', async (r) =>
    r.fulfill({ status: 503, json: { error: 'No check-in data' } }),
  )
  await dialog.getByLabel('Refresh worker check-ins').click()
  await expect(dialog.getByRole('alert')).toHaveText('No check-in data')
  await expect(dialog).not.toContainText(own)
  await page.keyboard.press('Escape')
  await expect(card).not.toContainText(own)
  await expect(button).toHaveCount(0)
  expect(await page.pageErrors()).toEqual([])
})

test('quiet workers and paging never imply an active campaign', async ({ page }) => {
  const next = 'executor_' + 'a'.repeat(32)
  const id2 = 'executor_' + 'b'.repeat(32)
  await page.route('**/v1/fleet?*', async (r) => {
    const first = new URL(r.request().url()).searchParams.get('after') !== next
    await r.fulfill({
      json: {
        at: new Date().toISOString(),
        windowSeconds: 30,
        recent: 0,
        assigned: 0,
        sharedSlots: 0,
        exclusiveSlots: 0,
        quiet: 17,
        next: first ? next : undefined,
        items: [
          {
            executor: first ? next : id2,
            slots: 512,
            assigned: 350,
            shared: false,
            recent: false,
            poolTag: 'pool-demo',
            seen: new Date(Date.now() - 60000).toISOString(),
          },
        ],
      },
    })
  })
  await open(page, 0)
  const card = page.getByRole('region', { name: 'Worker check-ins' })
  await expect(card.getByRole('status')).toContainText('No worker checked in within 30 seconds')
  await expect(card.locator('.checkinMetrics strong')).toHaveText(['0', '0', '0', '0'])
  await card.getByRole('button', { name: 'Inspect check-ins' }).click()
  const dialog = page.getByRole('dialog', { name: 'Process check-ins' })
  await dialog.getByRole('button', { name: 'Next' }).click()
  await expect(dialog).toContainText(id2)
  await expect(dialog).not.toContainText(next)
  await dialog.getByRole('button', { name: 'Previous' }).click()
  await expect(dialog).toContainText(next)
  await expect(dialog).not.toContainText(id2)
})
