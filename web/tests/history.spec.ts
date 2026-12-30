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
      headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: 'http://127.0.0.1:7312' },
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
  const b = await send(page, history, { search: prefix, after: a.next })
  expect(b.items.map((row: { id: string }) => row.id)).toEqual([ids[0]])
  expect(b.items[0].result).toBeUndefined()
  expect((await send(peer, history, { search: prefix })).items).toHaveLength(0)
  const wrong = await peer.request.post('/v1/' + history, {
    data: { after: a.next },
    headers: { Origin: 'http://127.0.0.1:7312' },
  })
  expect(wrong.status()).toBe(404)
  await page.reload()
  await page.getByLabel('Mission goal').fill('Keep this while I check an earlier run')
  await page.getByRole('button', { name: 'Browse mission history' }).click()
  await page.getByLabel('Search missions').fill(prefix)
  const items = page.locator('.missionRow')
  await expect(items).toHaveCount(16)
  await page.getByLabel('Next missions').click()
  await expect(items).toHaveCount(1)
  await expect(items).toHaveAttribute('href', '#mission/' + ids[0])
  await page.setViewportSize({ width: 360, height: 720 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360)
  await page.getByLabel('My missions').check()
  await expect(items).toHaveCount(16)
  await expect(page.getByLabel('Next missions')).toHaveCount(0)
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
