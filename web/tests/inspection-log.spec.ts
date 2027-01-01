import { test, expect, type Page } from '@playwright/test'

const prefix = '/v1/workspaces/product/'
async function enter(page: Page, width: number, identity = '0') {
  await page.setViewportSize({ width, height: 820 })
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption(identity)
  await page.getByRole('button', { name: 'Continue' }).click()
  if (width < 700) await page.getByRole('button', { name: 'Menu', exact: true }).click()
  await page.getByRole('link', { name: 'Forum' }).click()
  await expect(page.getByRole('heading', { name: 'Forum', exact: true })).toBeVisible()
}

for (const width of [375, 1440])
  test('review privileged reads without opening discussions at ' + width, async ({ page }) => {
    await enter(page, width)
    const title = 'Confidential subject ' + width
    const reason = 'Look up the original support request ' + width
    const headers = { Origin: new URL(page.url()).origin }
    await page.getByRole('button', { name: 'New thread' }).click()
    await page.getByLabel('Subject').fill(title)
    await page.getByRole('checkbox', { name: 'Restricted thread', exact: true }).check()
    const [created] = await Promise.all([
      page.waitForResponse(
        (r) => r.url().endsWith(prefix + 'threads') && r.request().method() === 'POST',
      ),
      page.getByRole('button', { name: 'Create thread' }).click(),
    ])
    const { id: thread } = await created.json()
    expect(thread).toMatch(/^thread_/)
    await expect(page.getByRole('button', { name: 'Access', exact: true })).toBeVisible()
    for (let i = 0; i < 14; i++) {
      const r = await page.request.post(prefix + 'thread-readers', {
        headers,
        data: { thread, purpose: reason },
      })
      expect(r.status()).toBe(200)
    }
    let reads = 0
    page.on('request', (r) => {
      if (r.url().endsWith(prefix + 'inspection-log')) reads++
    })
    const open = page.getByRole('button', { name: 'Access log', exact: true })
    await open.click()
    const dlg = page.getByRole('dialog', { name: 'Restricted access log' })
    const button = (name: string) => dlg.getByRole('button', { name, exact: true })
    const purpose = dlg.getByLabel('Reason for access')
    await expect(button('Thread inspections')).toBeDisabled()
    await purpose.fill('   ')
    await expect(button('Log readers')).toBeDisabled()
    await purpose.fill('é'.repeat(91))
    await expect(button('Thread inspections')).toBeDisabled()
    await expect(dlg.getByRole('alert')).toContainText('180 UTF-8 bytes')
    await purpose.fill('Inspect activity for one workspace')
    expect(reads).toBe(0)
    const log = dlg.getByRole('region', { name: 'Thread inspections' })
    const [response] = await Promise.all([
      page.waitForResponse((r) => r.url().endsWith(prefix + 'inspection-log')),
      button('Thread inspections').click(),
    ])
    expect(response.status()).toBe(200)
    const body = await response.text()
    for (const secret of [
      reason,
      title,
      'Inspect activity for one workspace',
      '"detail"',
      '"grant"',
    ]) {
      expect(body).not.toContain(secret)
    }
    await expect(log.getByRole('article')).toHaveCount(12)
    await expect(log).toContainText('Administrator · participant')
    await expect(log).not.toContainText(reason)
    await expect(log).not.toContainText(title)
    const rows = log.getByRole('article').filter({ hasText: thread })
    await expect(rows.first()).toBeVisible()
    expect(await dlg.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThan(2)
    await button('Older entries').click()
    await expect(log).toContainText('Page 2')
    await button('Newer entries').click()
    await expect(log).toContainText('Page 1')
    const [recordRead] = await Promise.all([
      page.waitForRequest((r) => r.url().endsWith(prefix + 'inspection-record')),
      rows.first().getByRole('button', { name: 'Read record' }).click(),
    ])
    const reviewed = recordRead.postDataJSON().record
    expect(reviewed).toMatch(/^[1-9][0-9]*$/)
    await expect(dlg.getByRole('article', { name: 'Access record' })).toContainText(reason)
    await button('Reload list').click()
    await expect(rows.first()).toContainText('Access record')
    const [req] = await Promise.all([
      page.waitForRequest((r) => r.url().endsWith(prefix + 'thread-inspections')),
      rows.first().getByRole('button', { name: 'Thread history' }).click(),
    ])
    expect(req.postDataJSON()).toEqual({ thread, purpose: 'Inspect activity for one workspace' })
    const details = dlg.getByRole('region', { name: 'Inspection history' })
    await expect(details).toContainText(reason)
    await expect(details).toContainText('Reviewed record ' + reviewed)
    await expect(details).not.toContainText(title)
    expect(await dlg.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThan(2)
    await button('Reload list').click()
    await expect(log).toBeVisible()
    await expect(details).toHaveCount(0)
    await button('Log readers').click()
    const viewers = dlg.getByRole('region', { name: 'Log readers' })
    await expect(viewers).toContainText('Thread inspections')
    await expect(viewers).not.toContainText(thread)
    await expect(viewers.getByRole('button', { name: 'Thread history' })).toHaveCount(0)
    await viewers.getByRole('article').first().getByRole('button', { name: 'Read record' }).click()
    const exact = dlg.getByRole('article', { name: 'Access record' })
    await expect(exact).toContainText('Inspect activity for one workspace')
    await expect(exact).not.toContainText(title)
    await purpose.fill('Review another request')
    await expect(exact).toHaveCount(0)
    await expect(viewers).toHaveCount(0)
    await button('Log readers').click()
    await expect(viewers.getByRole('article').first()).toContainText('Access record')
    await page.evaluate(() => {
      const now = Date.now()
      Date.now = () => now + 61000
      window.dispatchEvent(new Event('pageshow'))
    })
    await expect(dlg.getByText(/This snapshot expired/)).toBeVisible()
    await expect(viewers).toHaveCount(0)
    expect(reads).toBe(7)
    await button('Close dialog').click()
    await open.click()
    await expect(purpose).toHaveValue('')
    await expect(dlg.getByRole('article')).toHaveCount(0)
    expect(reads).toBe(7)
  })

test('security reviewer cannot browse the workspace log', async ({ page }) => {
  await enter(page, 1440, '2')
  await expect(page.getByRole('button', { name: 'Inspect restricted threads' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Access log', exact: true })).toHaveCount(0)
  const headers = { Origin: new URL(page.url()).origin }
  for (const endpoint of ['inspection-log', 'inspection-record']) {
    const data =
      endpoint === 'inspection-log' ? { purpose: 'review' } : { purpose: 'review', record: '1' }
    expect((await page.request.post(prefix + endpoint, { headers, data })).status()).toBe(403)
  }
})

test('in-flight inspection cannot survive a purpose change', async ({ page }) => {
  await enter(page, 1440)
  await page.getByRole('button', { name: 'Access log', exact: true }).click()
  const dlg = page.getByRole('dialog', { name: 'Restricted access log' })
  const purpose = dlg.getByLabel('Reason for access')
  await purpose.fill('Check one case')
  let finish!: () => void
  const pause = new Promise<void>((resolve) => {
    finish = resolve
  })
  await page.route('**/inspection-log', async (route) => {
    await pause
    await route.fulfill({
      json: {
        viewers: false,
        asOf: new Date().toISOString(),
        items: [
          {
            actor: 'late-response',
            access: 'admin',
            record: '1',
            thread: 'thread_1',
            at: new Date().toISOString(),
          },
        ],
      },
    })
  })
  const pending = page.waitForRequest((r) => r.url().endsWith(prefix + 'inspection-log'))
  await dlg.getByRole('button', { name: 'Thread inspections' }).click()
  await pending
  await expect(dlg.getByText('Checking access…')).toBeVisible()
  const aborted = page.waitForEvent('requestfailed', {
    predicate: (r) => r.url().endsWith(prefix + 'inspection-log'),
  })
  await purpose.fill('Check a different case')
  finish()
  await aborted
  await expect(dlg.getByText('Checking access…')).toHaveCount(0)
  await expect(dlg.getByText('late-response')).toHaveCount(0)
})

test('general audit hides purposes until one record is requested', async ({ page }) => {
  await enter(page, 1440)
  const headers = { Origin: new URL(page.url()).origin }
  const reason = 'Check the active customer escalation'
  const response = await page.request.post(prefix + 'inspection-log', {
    headers,
    data: { purpose: reason },
  })
  expect(response.status()).toBe(200)
  let calls = 0
  page.on('request', (r) => {
    if (r.url().endsWith(prefix + 'inspection-record')) calls++
  })
  const [audit] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/v1/audit?latest=true')),
    page.getByRole('link', { name: /Oversight/ }).click(),
  ])
  expect(audit.status()).toBe(200)
  expect(await audit.text()).not.toContain(reason)
  const event = page.locator('.events details').filter({ hasText: 'Private log read' }).first()
  await event.locator('summary').click()
  await expect(event).toContainText('Restricted access record')
  await event.getByRole('button', { name: 'Review record' }).click()
  const dlg = page.getByRole('dialog', { name: 'Review access record' })
  const read = dlg.getByRole('button', { name: 'Read record' })
  await expect(read).toBeDisabled()
  await dlg.getByLabel('Reason for access').fill('Review the last log read')
  expect(calls).toBe(0)
  await read.click()
  await expect(dlg.getByRole('article', { name: 'Access record' })).toContainText(reason)
  await expect(dlg.getByText('Recorded purpose')).toBeVisible()
  expect(calls).toBe(1)
  await dlg.getByRole('button', { name: 'Close dialog' }).click()
  await expect(page.getByText(reason)).toHaveCount(0)
})
