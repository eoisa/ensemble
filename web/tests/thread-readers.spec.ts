import { test, expect } from '@playwright/test'

for (const width of [375, 1440])
  test('distinguish participant and case access at ' + width, async ({ page, browser }) => {
    await page.setViewportSize({ width, height: 820 })
    await page.goto('/')
    await page.getByLabel('Demo identity').selectOption('0')
    await page.getByRole('button', { name: 'Continue' }).click()
    if (width < 700) await page.getByRole('button', { name: 'Menu', exact: true }).click()
    await page.getByRole('link', { name: 'Forum' }).click()
    await page.getByRole('button', { name: 'New thread' }).click()
    await page.getByLabel('Subject').fill('Review scope ' + width)
    await page.getByRole('checkbox', { name: 'Restricted thread', exact: true }).check()
    await page.getByLabel('Jo Chen').check()
    await page.getByRole('button', { name: 'Create thread' }).click()
    const access = page.getByRole('button', { name: 'Access', exact: true })
    const dlg = page.getByRole('dialog', { name: 'Thread access' })
    await access.click()
    await dlg.getByRole('combobox').selectOption('jo')
    await expect(dlg.getByText(/already participates/)).toBeVisible()
    await dlg.getByLabel('Case ID').fill('case-' + width)
    await dlg.getByRole('button', { name: 'Grant access' }).click()
    await expect(dlg).toHaveCount(0)
    await access.click()
    const check = dlg.getByRole('button', { name: 'Check readers', exact: true })
    await check.click()
    const jo = dlg.getByRole('region', { name: 'Access for Jo Chen' })
    await expect(jo).toContainText('case-' + width)
    await expect(jo).toContainText('can read and reply')
    await expect(jo).toContainText('leaves separate read access')
    await expect(dlg.getByRole('region', { name: 'Access for Alex Morgan' })).toContainText(
      'Administrator',
    )
    expect(await dlg.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThan(2)
    await dlg.getByRole('button', { name: 'Remove', exact: true }).click()
    await expect(dlg).toHaveCount(0)
    await access.click()
    const [receipt] = await Promise.all([
      page.waitForRequest((r) => r.url().endsWith('/thread-readers')),
      check.click(),
    ])
    await expect(jo).toContainText('case-' + width)
    await expect(jo).not.toContainText('can read and reply')
    await expect(dlg.getByRole('button', { name: 'Remove', exact: true })).toHaveCount(0)
    await expect(dlg.getByText('2 readers')).toBeVisible()
    // Simulate resuming a tab after sleep while performance.now barely advanced.
    await page.evaluate(() => {
      const wall = Date.now()
      Date.now = () => wall + 61000
      window.dispatchEvent(new Event('pageshow'))
    })
    await expect(dlg.getByText(/This snapshot expired/)).toBeVisible()
    await expect(jo).toHaveCount(0)
    const thread = receipt.postDataJSON().thread
    const reviewer = await browser.newPage()
    await reviewer.goto('/')
    await reviewer.getByLabel('Demo identity').selectOption('2')
    await reviewer.getByRole('button', { name: 'Continue' }).click()
    await expect(reviewer.getByText('Recent missions')).toBeVisible()
    const headers = { Origin: new URL(page.url()).origin }
    const data = { thread, purpose: 'Compare the closed report' }
    const path = '/v1/workspaces/product/'
    expect((await reviewer.request.post(path + 'forum', { headers, data })).status()).toBe(200)
    expect(
      (await reviewer.request.post(path + 'thread-inspections', { headers, data })).status(),
    ).toBe(403)
    await reviewer.close()
    const inspect = dlg.getByRole('button', { name: 'Inspection history', exact: true })
    await inspect.click()
    const history = dlg.getByRole('region', { name: 'Inspection history' })
    const recorded = history.getByRole('article', { name: 'Inspection by jo' }).first()
    await expect(recorded).toContainText('Temporary review · Case case-' + width)
    await expect(recorded).toContainText('Granted by alex')
    await expect(recorded).toContainText('Compare the closed report')
    await expect(history.getByText('Reader list').first()).toBeVisible()
    expect(await dlg.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThan(2)
    for (let i = 0; i < 13; i++) {
      const r = await page.request.post(path + 'thread-readers', { headers, data: { thread } })
      expect(r.status()).toBe(200)
    }
    await dlg.getByRole('button', { name: 'Latest inspections' }).click()
    await expect(history.getByRole('article')).toHaveCount(12)
    await expect(recorded).toHaveCount(0)
    await history.getByRole('button', { name: 'Older inspections' }).click()
    await expect(recorded).toContainText('Compare the closed report')
    await page.evaluate(() => {
      const now = Date.now()
      Date.now = () => now + 61000
      window.dispatchEvent(new Event('pageshow'))
    })
    await expect(history).toHaveCount(0)
    await expect(dlg.getByText(/This snapshot expired/)).toBeVisible()
  })
