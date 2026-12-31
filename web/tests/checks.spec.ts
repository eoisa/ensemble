import { test, expect, type Page } from '@playwright/test'
import type { Detail } from '../src/api'

async function run(page: Page) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption('0')
  await page.getByRole('button', { name: 'Continue' }).click()
  await page.getByRole('button', { name: 'Make onboarding better' }).click()
  await page.getByRole('button', { name: 'Start mission' }).click()
  await expect(page.getByText('Practice run complete')).toBeVisible({ timeout: 15000 })
  const id = page.url().split('#mission/')[1]
  const url = '/v1/missions/' + id
  const d: Detail = await (await page.request.get(url)).json()
  expect(d.checkComparison?.baseline).toBe(22)
  expect(d.checkComparison?.total).toBe(28)
  return { d, url }
}

test('show the selected score and independently matched patch on phone and desktop', async ({
  page,
}) => {
  await run(page)
  const stats = page.locator('.stats')
  await expect(stats).toContainText('Tasks completed')
  await expect(stats).not.toContainText('Accepted')
  const launch = page.getByRole('button', { name: 'Review selected patch checks' })
  await expect(launch).toContainText('28 / 28 checks')
  for (const width of [375, 1440]) {
    await page.setViewportSize({ width, height: 820 })
    await launch.click()
    const dialog = page.getByRole('dialog', { name: 'Independent checks' })
    await expect(dialog).toContainText('22 / 28')
    const patch = dialog.getByRole('button', { name: /Patch A/ })
    await expect(patch).toContainText('6 more passed')
    await patch.click()
    const source = dialog.getByRole('region', { name: 'Patch evidence' })
    await expect(source.locator('details.artifact')).toHaveCount(2)
    await expect(source).toContainText('Valid invitations improved')
    expect(await dialog.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThan(2)
    await dialog.getByLabel('Close dialog').click()
  }
  await page.locator('.tabs button').filter({ hasText: 'Evidence' }).click()
  await page.getByRole('button', { name: 'Review checks' }).click()
  await expect(page.getByRole('dialog', { name: 'Independent checks' })).toBeVisible()
})

test('an earlier failed attempt and a withheld or mismatched record', async ({ page }) => {
  const { d, url } = await run(page)
  const c = d.checkComparison!
  const first = c.rows[0]
  const earlier = {
    patch: 'artifact_earlier',
    verdict: 'artifact_check',
    candidate: 21,
    passed: false,
  }
  const original = d.artifacts.find((a) => a.id === first.patch)!
  const result = d.artifacts.find((a) => a.id === first.verdict)!
  const patch = { ...original, id: earlier.patch, hash: 'old', body: 'earlier patch only' }
  const verdict = {
    ...result,
    id: earlier.verdict,
    hash: 'old',
    verifies: earlier.patch,
    body: 'earlier assessment',
    passed: false,
    scores: { baseline: 22, candidate: 21, total: 28 },
  }
  await page.route('**' + url, async (r) =>
    r.fulfill({ json: { ...d, checkComparison: { ...c, rows: [earlier, first] } } }),
  )
  let mode = 'available'
  await page.route('**' + url + '/artifacts/*', async (r) => {
    if (mode === 'denied') return r.fulfill({ status: 403, json: { error: 'No longer available' } })
    if (r.request().url().endsWith(earlier.patch)) return r.fulfill({ json: patch })
    return r.fulfill({ json: mode === 'changed' ? { ...verdict, hash: 'different' } : verdict })
  })
  await page.reload()
  await page.getByRole('button', { name: 'Review selected patch checks' }).click()
  const dialog = page.getByRole('dialog', { name: 'Independent checks' })
  const a = dialog.getByRole('button', { name: /Patch A/ })
  await expect(a).toContainText('Failed')
  await expect(a).toContainText('1 fewer passed')
  await a.click()
  await expect(dialog).toContainText('earlier patch only')
  await dialog.getByRole('button', { name: /Patch B/ }).click()
  await expect(dialog).not.toContainText('earlier patch only')
  await expect(dialog).toContainText('Valid invitations improved')
  for (mode of ['changed', 'denied']) {
    await a.click()
    await expect(dialog).toContainText('could not be matched')
    await expect(dialog).not.toContainText('earlier patch only')
    await expect(dialog).not.toContainText('earlier assessment')
    await a.click()
  }
})
