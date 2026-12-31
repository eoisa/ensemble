import { test, expect } from '@playwright/test'
import type { Page } from '@playwright/test'

async function login(page: Page) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption('0')
  await page.getByRole('button', { name: 'Continue' }).click()
  await page.getByText('Recent missions').waitFor()
}

test('scale suggestions start disabled and large requests need their own consent', async ({
  page,
}) => {
  const requests: Record<string, unknown>[] = []
  await page.route('**/v1/workspaces/product/missions', async (r) => {
    requests.push(r.request().postDataJSON())
    await r.fulfill({ status: 403, json: { error: 'Intercepted locally' } })
  })
  await login(page)
  await page.setViewportSize({ width: 375, height: 760 })
  const goal = page.getByLabel('Mission goal')
  const start = page.getByRole('button', { name: 'Start mission' })
  await goal.fill('Inventory the onboarding product')
  await page.getByRole('button', { name: 'Practice run', exact: true }).click()
  const checkbox = page.getByLabel('Suggest larger limits')
  const through = page.getByLabel('Highest limit to suggest')
  const large = page.getByLabel('Allow requests above')
  await expect(checkbox).not.toBeChecked()
  await checkbox.check()
  await expect(through).toHaveValue('100')
  for (const bad of ['16', '35001', '24.5']) {
    await through.fill(bad)
    await expect(start).toBeDisabled()
  }
  await through.fill('25000')
  await expect(large).not.toBeChecked()
  await expect(start).toBeDisabled()
  await large.check()
  await expect(start).toBeEnabled()
  await goal.fill('Check all the supplied files')
  await expect(large).not.toBeChecked()
  await large.check()
  await page.getByRole('button', { name: 'Practice run', exact: true }).click()
  await expect(page.getByRole('region', { name: 'Mission settings' })).toContainText(
    'Suggest up to 25,000 slots',
  )
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
  await start.click()
  await expect(page.getByRole('alert')).toContainText('Intercepted locally')
  expect(requests).toEqual([
    expect.objectContaining({ reviewSlots: 25000, reviewLarge: true, publish: false }),
  ])
  await page.getByRole('button', { name: 'Practice run', exact: true }).click()
  await checkbox.uncheck()
  await start.click()
  await expect.poll(() => requests.length).toBe(2)
  expect(requests[1]).not.toHaveProperty('reviewSlots')
  expect(requests[1]).not.toHaveProperty('reviewLarge')
})

test('the owner can stop suggestions without increasing the live worker limit', async ({
  page,
}) => {
  await login(page)
  await page.getByLabel('Mission goal').fill('Make onboarding better.')
  await page.getByRole('button', { name: 'Practice run', exact: true }).click()
  await page.getByLabel('Suggest larger limits').check()
  await page.getByRole('button', { name: 'Start mission' }).click()
  const end = page.getByRole('button', { name: 'End suggestions' })
  await expect(end).toBeVisible()
  const id = page.url().split('/').at(-1)
  const detail = async () => await (await page.request.get('/v1/missions/' + id)).json()
  const before = await detail()
  expect(before.mission.scaleReview.through).toBe(100)
  expect(before.mission.slots).toBe(16)
  await end.click()
  await expect(end).toHaveCount(0)
  const after = await detail()
  expect(after.mission.scaleReview).toBeUndefined()
  expect(after.mission.slots).toBe(16)
  expect(after.decisions).toEqual([])
  expect(after.events.some((e: { kind: string }) => e.kind === 'scale.review_ended')).toBe(true)
  await expect(page.getByText('Practice run complete')).toBeVisible({ timeout: 15000 })
})
