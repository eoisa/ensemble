import { test, expect, type Page } from '@playwright/test'

async function open(page: Page, id = 0) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption(String(id))
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
}

test('only the owner can follow a paused request from personal outcomes on mobile', async ({
  page,
  browser,
}) => {
  const member = await browser.newPage()
  await Promise.all([open(member, 1), open(page)])
  const post = async (path: string, data: object) => {
    const res = await member.request.post('/v1/' + path, {
      data,
      headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: 'http://127.0.0.1:7312' },
    })
    expect(res.status(), await res.text()).toBe(200)
    return await res.json()
  }
  const goal = 'Improve return from signup ' + crypto.randomUUID().slice(-9)
  const { id } = await post('workspaces/product/missions', { goal })
  await post('missions/' + id + '/commands', { action: 'pause' })
  for (const p of [member, page]) {
    await p.getByRole('link', { name: 'Change outcomes' }).click()
    await expect(p.getByRole('button', { name: 'Refresh outcomes' })).toBeVisible()
  }
  await expect(page.getByRole('main')).not.toContainText(goal)
  const route = member.getByRole('button', { name: /Practice/ })
  await route.click()
  await expect(member.getByRole('region', { name: 'Delivery summary' })).toContainText('simulated')
  await member.getByRole('button', { name: /Waiting/ }).click()
  const row = member.getByRole('main').getByRole('link', { name: goal })
  await expect(row).toContainText('Paused')
  await member.setViewportSize({ width: 375, height: 812 })
  await member.getByText('How to read these numbers').click()
  await expect(member.getByText(/Initial run means/)).toBeVisible()
  expect(await member.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
  await row.click()
  await expect(member).toHaveURL(new RegExp('#mission/' + id + '$'))
  await expect(member.getByRole('button', { name: 'Resume', exact: true })).toBeVisible()
  await post('missions/' + id + '/commands', { action: 'stop' })
  await member.close()
})

test('outcomes separate delivery routes and clear stale titles after a failed refresh', async ({
  page,
}) => {
  await open(page)
  const now = new Date().toISOString()
  const activity = {
    approved: 1,
    rejected: 0,
    steered: 2,
    answered: 0,
    resumed: 0,
    blocked: 0,
    limited: false,
  }
  const item = {
    activity,
    goal: 'Test the return path',
    mission: 'mission_fake',
    revision: 1,
    generation: 1,
    state: 'delivered',
    opened: now,
    forum: true,
    held: 0,
    spent: 3,
    result: 'initial',
  }
  const group = {
    activity,
    initial: 1,
    reentered: 0,
    active: 0,
    waiting: 0,
    closed: 0,
    withheld: 0,
    spent: 3,
    held: 0,
    perDelivery: 3,
    items: [item],
  }
  const summary = {
    scanned: 100,
    more: true,
    excluded: 97,
    now,
    groups: [
      { ...group, route: 'device' },
      {
        ...group,
        route: 'publish',
        held: 10,
        spent: 1300000,
        perDelivery: undefined,
        initial: 0,
        reentered: 1,
        withheld: 1,
        items: [
          { ...item, goal: 'Q'.repeat(240), result: 'reentered', spent: 1200000, generation: 3 },
          {
            ...item,
            mission: 'mission_hidden',
            goal: '',
            held: 10,
            spent: 100000,
            result: 'withheld',
          },
        ],
      },
    ],
  }
  let down = false
  await page.route('**/v1/outcomes', (r) =>
    down
      ? r.fulfill({ status: 503, json: { error: 'Unavailable' } })
      : r.fulfill({ json: summary }),
  )
  await page.getByRole('link', { name: 'Change outcomes' }).click()
  const main = page.getByRole('main')
  await expect(main).toContainText('Latest 100 missions reviewed')
  await expect(main).toContainText('Test the return path')
  await main.getByRole('button', { name: /GitHub/ }).click()
  await expect(main).not.toContainText('Test the return path')
  await expect(main).toContainText('1 of 2 delivered')
  await expect(main).toContainText('1 limit approval · 2 goal edits')
  await expect(main).toContainText('$1.30')
  await expect(main.getByText('Pending')).toBeVisible()
  await expect(main.getByText('Withheld mission')).toBeVisible()
  await main.getByRole('button', { name: /After restart/ }).click()
  await expect(main).not.toContainText('Withheld mission')
  await page.setViewportSize({ width: 320, height: 740 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(320)
  down = true
  await main.getByRole('button', { name: 'Refresh outcomes' }).click()
  await expect(main.getByRole('alert')).toContainText('Unavailable')
  await expect(main).not.toContainText('QQQQ')
  down = false
  await main.getByRole('button', { name: 'Retry' }).click()
  await expect(main).toContainText('QQQQ')
})

test('filter delivery without recorded follow-up and keep the full cost denominator', async ({
  page,
}) => {
  await open(page)
  const now = new Date().toISOString()
  const activity = {
    approved: 0,
    rejected: 0,
    steered: 0,
    answered: 0,
    resumed: 0,
    blocked: 0,
    limited: false,
  }
  const a = {
    activity,
    goal: 'Fix the signup path',
    mission: 'mission_straight',
    revision: 1,
    generation: 1,
    state: 'delivered',
    opened: now,
    delivered: now,
    forum: true,
    held: 0,
    spent: 3_000_000,
    result: 'initial',
    withoutFollowUp: true,
  }
  const b = {
    ...a,
    goal: 'Change the greeting',
    mission: 'mission_approval',
    activity: { ...activity, approved: 1 },
    withoutFollowUp: false,
    spent: 1_000_000,
  }
  const c = {
    ...a,
    goal: 'Retry an invitation',
    mission: 'mission_closed',
    delivered: undefined,
    result: 'closed',
    state: 'failed',
    withoutFollowUp: false,
    spent: 2_000_000,
  }
  const group = {
    route: 'connected',
    activity: b.activity,
    initial: 2,
    reentered: 0,
    withoutFollowUp: 1,
    active: 0,
    waiting: 0,
    closed: 1,
    withheld: 0,
    spent: 6_000_000,
    held: 0,
    perDelivery: 3_000_000,
    perDeliveryWithoutFollowUp: 6_000_000,
    items: [a, b, c],
  }
  await page.route('**/v1/outcomes', (r) =>
    r.fulfill({ json: { scanned: 3, more: false, excluded: 0, now, groups: [group] } }),
  )
  await page.getByRole('link', { name: 'Change outcomes' }).click()
  const summary = page.getByRole('region', { name: 'Delivery summary' })
  await expect(summary).toContainText('2 of 3 delivered')
  await expect(summary).toContainText('1 of 3 delivered without recorded follow-up')
  await expect(summary).toContainText('$6.00 per such delivery')
  for (const width of [1440, 320]) {
    await page.setViewportSize({ width, height: 800 })
    await summary.getByRole('button', { name: 'Show these deliveries' }).click()
    const rows = page.getByRole('region', { name: 'Change requests' })
    await expect(rows.getByRole('link')).toHaveCount(1)
    await expect(rows).toContainText(a.goal)
    await expect(rows).not.toContainText(b.goal)
    await expect(summary).toContainText('$6.00 per such delivery')
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    )
    await summary.getByRole('button', { name: 'Show all requests' }).click()
    await expect(rows.getByRole('link')).toHaveCount(3)
  }
})
