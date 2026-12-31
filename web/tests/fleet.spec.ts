import { test, expect, type Page } from '@playwright/test'

async function open(page: Page, user: number) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption(String(user))
  await page.getByRole('button', { name: 'Continue' }).click()
  if ((page.viewportSize()?.width ?? 1200) < 700)
    await page.getByRole('button', { name: 'Menu', exact: true }).click()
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
    demand: { cap: 100, taskGap: false, publisherGap: false },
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

for (const processRole of ['tasks', 'publisher']) {
  test('split check-ins distinguish a missing counterpart for ' + processRole, async ({ page }) => {
    const tasks = processRole === 'tasks'
    await page.route('**/v1/fleet?*', async (route) => {
      const now = new Date().toISOString()
      await route.fulfill({
        json: {
          at: now,
          windowSeconds: 30,
          recent: 1,
          quiet: 0,
          assigned: 1,
          sharedSlots: 0,
          separatePublisher: true,
          demand: { cap: 100, running: 100, publishing: 1, taskGap: !tasks, publisherGap: tasks },
          exclusiveSlots: tasks ? 6 : 0,
          publisherSlots: tasks ? 0 : 2,
          items: [
            {
              executor: 'executor_' + 'e'.repeat(32),
              poolTag: 'pool-demo',
              processRole,
              assigned: 1,
              slots: tasks ? 6 : 2,
              shared: false,
              recent: true,
              seen: now,
            },
          ],
        },
      })
    })
    await open(page, 0)
    const card = page.getByRole('region', { name: 'Worker check-ins' })
    await expect(card.getByRole('status')).toContainText(
      tasks ? 'No recent publisher report' : 'No recent task worker report',
    )
    await expect(card.locator('.checkinMetrics strong')).toHaveText(
      tasks ? ['1', '6', '0', '1'] : ['1', '0', '2', '1'],
    )
    await expect(card).toContainText('Publisher slots')
    await expect(card.getByRole('status')).toContainText(
      tasks ? '1 mission needs a publisher.' : 'At least 100 missions need a task worker.',
    )
    await card.getByRole('button', { name: 'Inspect check-ins' }).click()
    await page.getByRole('dialog').locator('summary').click()
    await expect(
      page.getByRole('dialog').getByText(tasks ? 'Task worker' : 'Publisher', { exact: true }),
    ).toBeVisible()
    expect(await page.pageErrors()).toEqual([])
  })
}

test('both stages with no worker reports show one warning on mobile', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 })
  await page.route('**/v1/fleet?*', async (route) =>
    route.fulfill({
      json: {
        at: new Date().toISOString(),
        windowSeconds: 30,
        recent: 0,
        quiet: 2,
        assigned: 0,
        sharedSlots: 0,
        separatePublisher: true,
        exclusiveSlots: 0,
        publisherSlots: 0,
        items: [],
        demand: { cap: 100, running: 1, publishing: 4, taskGap: true, publisherGap: true },
      },
    }),
  )
  await open(page, 0)
  const card = page.getByRole('region', { name: 'Worker check-ins' })
  const alert = card.getByRole('status')
  await expect(alert).toContainText('1 mission needs a task worker.')
  await expect(alert).toContainText('4 missions need a publisher.')
  await expect(alert).toContainText('private test files')
  expect(await alert.evaluate((e) => e.scrollWidth <= e.clientWidth)).toBe(true)
  expect(await page.pageErrors()).toEqual([])
})
