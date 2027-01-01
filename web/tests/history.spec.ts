import { test, expect, type Page } from '@playwright/test'

async function login(page: Page, identity: number) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption(String(identity))
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
}

test('search the workspace beyond the recent list and keep the new goal draft', async ({
  page,
  browser,
}) => {
  const member = await browser.newPage()
  const peer = await browser.newPage()
  await Promise.all([login(page, 0), login(member, 1), login(peer, 3)])
  const send = async (as: Page, path: string, data: object) => {
    const response = await as.request.post('/v1/' + path, {
      data,
      headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: new URL(as.url()).origin },
    })
    expect(response.status(), await response.text()).toBe(200)
    return await response.json()
  }
  const prefix = 'Équipe 20% ' + crypto.randomUUID().slice(-8)
  const ids: string[] = []
  for (let i = 0; i < 17; i++) {
    const author = i === 0 ? member : page
    const { id } = await send(author, 'workspaces/product/missions', {
      goal: prefix + ' · journey ' + i,
    })
    await send(author, 'missions/' + id + '/commands', { action: 'pause' })
    ids.push(id)
  }
  const history = 'workspaces/product/history'
  const a = await send(page, history, { search: prefix.toUpperCase() })
  expect(a.items).toHaveLength(16)
  expect(a.next).toBe(ids[1])
  const source = a.items[0].snapshot
  expect(source).toBeTruthy()
  expect((await send(page, history, { source, search: prefix, after: a.next })).items).toHaveLength(
    1,
  )
  expect((await send(page, history, { source: 'src_missing', search: prefix })).items).toHaveLength(
    0,
  )
  const b = await send(page, history, { search: prefix, after: a.next })
  expect(b.items.map((row: { id: string }) => row.id)).toEqual([ids[0]])
  expect(b.items[0].result).toBeUndefined()
  expect((await send(peer, history, { search: prefix })).items).toHaveLength(0)
  const wrong = await peer.request.post('/v1/' + history, {
    data: { after: a.next },
    headers: { Origin: new URL(peer.url()).origin },
  })
  expect(wrong.status()).toBe(404)
  await page.reload()
  await page.getByLabel('Mission goal').fill('Keep this while I check an earlier run')
  await page.getByRole('button', { name: 'Browse mission history' }).click()
  await page.getByLabel('Search missions').fill(prefix)
  const items = page.locator('.missionRow')
  await expect(items).toHaveCount(16)
  const sourceField = page.getByLabel('Filter by product source')
  await sourceField.selectOption(source)
  await expect(items.first().locator('.missionSource')).toHaveText('Orbit · Onboarding')
  await page.getByLabel('Next missions').click()
  await expect(items).toHaveCount(1)
  await expect(items).toHaveAttribute('href', '#mission/' + ids[0])
  await page.setViewportSize({ width: 360, height: 720 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360)
  await page.getByLabel('My missions').check()
  await expect(items).toHaveCount(16)
  await expect(page.getByLabel('Next missions')).toHaveCount(0)
  const filters = page.getByRole('group', { name: 'Mission status' })
  await filters.getByRole('button', { name: 'Delivered' }).click()
  await expect(page.getByText('No matching missions.')).toBeVisible()
  await filters.getByRole('button', { name: 'Paused' }).click()
  await expect(items).toHaveCount(16)
  await expect(items.first()).toContainText('Paused')
  await page.getByLabel('Only running missions').click()
  await expect(page.getByText('No matching missions.')).toBeVisible()
  await page.getByRole('button', { name: 'Back to recent' }).click()
  await expect(page.getByLabel('Mission goal')).toHaveValue(
    'Keep this while I check an earlier run',
  )
  await expect(page.locator('.missionRow[href="#mission/' + ids[0] + '"]')).toHaveCount(0)
  await page.getByLabel('Search missions').fill(ids[0])
  await expect(items).toHaveCount(1)
  await items.click()
  await expect(page).toHaveURL(new RegExp(ids[0] + '$'))
  await expect(
    page.getByRole('heading', { level: 1, name: prefix + ' · journey 0', exact: true }),
  ).toBeVisible()
  expect(await page.pageErrors()).toEqual([])
  await peer.close()
  await member.close()
})

test('distinguish repeat goals without disclosing held or delivery sources', async ({ page }) => {
  const goal = 'Make onboarding better.'
  const a = { id: 'src_near', name: 'Invitations', base: 'demo' }
  const b = { id: 'src_other', name: 'Returns' + 'X'.repeat(165), base: 'demo' }
  const row = {
    goal,
    mode: 'local',
    revision: 1,
    owner: 'alex',
    created: '2026-03-20T01:02:21Z',
    updated: '2026-03-20T01:02:21Z',
    spent: 0,
    state: 'delivered',
    snapshot: a.id,
  }
  const missions = [
    { ...row, id: 'first_mission' },
    { ...row, id: 'second_mission', snapshot: b.id },
    { ...row, id: 'held_mission', withheldThrough: 1 },
    { ...row, id: 'review_mission', verifies: { mission: 'first_mission' } },
  ]
  await page.route('**/v1/overview', async (route) => {
    const response = await route.fetch()
    if (!response.ok()) return route.fulfill({ response })
    const data = await response.json()
    return route.fulfill({
      response,
      json: { ...data, missions, sources: [...data.sources, a, b] },
    })
  })
  await page.route('**/v1/workspaces/product/history', async (route) => {
    const { source } = route.request().postDataJSON()
    return route.fulfill({ json: { items: source === b.id ? [missions[1]] : missions } })
  })
  await login(page, 0)
  const side = page.locator('.recentLinks a'),
    rows = page.locator('.missionRow')
  await expect(side.nth(0).locator('time')).toHaveAttribute('datetime', row.updated)
  await expect(side.nth(1)).toHaveAccessibleName(/ReturnsX/)
  await expect(rows.nth(0).locator('.missionSource')).toHaveText(a.name)
  await expect(rows.nth(1).locator('.missionSource')).toHaveText(b.name)
  for (const container of [side, rows]) {
    await expect(container.nth(2)).toContainText('Withheld mission')
    await expect(container.nth(2)).not.toContainText(goal)
    for (const i of [2, 3]) {
      await expect(container.nth(i)).not.toContainText(a.name)
      await expect(container.nth(i)).not.toHaveAttribute('title', /Invitations/)
    }
  }
  await page.setViewportSize({ width: 360, height: 720 })
  await page.getByRole('button', { name: 'Browse mission history' }).click()
  const search = page.getByLabel('Search missions')
  await search.fill(goal)
  for (const width of [360, 580, 600, 1280]) {
    await page.setViewportSize({ width, height: 720 })
    await expect(search).toHaveValue(goal)
    await expect.poll(() => search.evaluate((e) => e.clientWidth)).toBeGreaterThan(198)
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    )
  }
  await page.setViewportSize({ width: 360, height: 720 })
  await page.getByLabel('Filter by product source').selectOption(b.id)
  await expect(rows).toHaveCount(1)
  await expect(rows.first()).toHaveAttribute('href', '#mission/second_mission')
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360)
  expect(await page.pageErrors()).toEqual([])
})
