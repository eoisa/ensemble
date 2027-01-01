import { test, expect } from '@playwright/test'
import { inspectExport } from './return-download'
import type { Overview } from '../src/api'

test('matrix confirmation binds the source and grades each distinct invitation', async ({
  page,
}) => {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption('3')
  await page.getByRole('button', { name: 'Continue' }).click()
  await page.getByRole('link', { name: 'Workspace', exact: true }).click()
  const before: Overview = await (await page.request.get('/v1/overview')).json()
  const [sample] = await Promise.all([
    page.waitForEvent('download'),
    page.getByRole('link', { name: 'Input matrix' }).click(),
  ])
  expect(sample.suggestedFilename()).toBe('invitation-matrix.ndjson')
  const file = page.getByLabel('Choose corpus')
  await file.setInputFiles(await sample.path())
  const [registered] = await Promise.all([
    page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith('/corpora')),
    page.getByRole('button', { name: 'Register corpus' }).click(),
  ])
  expect(registered.status()).toBe(200)
  const snapshot: Overview = await (await page.request.get('/v1/overview')).json()
  const added = snapshot.sources.filter(
    (s) =>
      !before.sources.some((prior) => prior.id === s.id) &&
      s.name === 'Invitation eligibility' &&
      s.corpus?.matrix,
  )
  expect(added).toHaveLength(1)
  const { id, corpus: manifest } = added[0]
  if (!manifest || !manifest.matrix) throw new Error('Matrix was not registered')
  expect(manifest.cases).toBe(1536)
  expect(manifest.retries).toBe(1)
  await expect(page.locator('.memberLine').filter({ hasText: id })).toBeVisible()
  await page.goto('/#home')
  await page.getByRole('button', { name: 'Practice run', exact: true }).click()
  const source = page.getByLabel('Product source')
  await source.selectOption(id)
  const start = page.getByRole('button', { name: 'Start mission' })
  const check = page.getByRole('checkbox', { name: /Run all 1,536 cases/ })
  const options = page.locator('.corpusChoice')
  const requests: string[] = []
  page.on('request', (req) => {
    if (req.method() === 'POST' && req.url().endsWith('/missions'))
      requests.push(req.postDataJSON().matrixId)
  })
  await expect(start).toBeDisabled()
  await page.getByLabel('Mission goal').press('Enter')
  await expect(page.getByRole('alert')).toContainText('confirm the time limit')
  await expect(options).toContainText('150 worker-seconds')
  await expect(options).toContainText('1 retry')
  await check.check()
  await expect(start).toBeEnabled()
  await source.selectOption({ index: 0 })
  await source.selectOption(id)
  await expect(check).not.toBeChecked()
  await expect(start).toBeDisabled()
  await page.setViewportSize({ width: 375, height: 812 })
  await options.getByText('Review the input matrix').click()
  await expect(options).toContainText(manifest.digest)
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
  await check.check()
  expect(requests).toEqual([])
  await start.click()
  await expect(page.getByText('Evaluation complete', { exact: true })).toBeVisible({
    timeout: 20000,
  })
  expect(requests).toEqual([manifest.digest])
  const data = await (await page.request.get('/v1/missions/' + page.url().split('/').pop())).json()
  expect(data.mission.tally).toEqual({ jobs: 4, passing: 1, cases: 1536, passed: 1506 })
  expect(data.effects).toEqual([])
  expect(JSON.stringify(data)).not.toContain('anyOf')
  await page.locator('.tabs button').filter({ hasText: 'Evidence' }).click()
  const panel = page.getByRole('region', { name: 'Protected evaluation' })
  await expect(panel).toContainText('1,506 of 1,536')
  await expect(panel).toContainText('Retries used 0 of 1')
  await panel.getByText('Registered inputs and checker').click()
  await expect(panel).toContainText(manifest.matrix)
  await expect(panel.locator('.mismatches summary')).toHaveCount(3)
  for (const n of [1, 2, 3]) await expect(panel).toContainText('Job ' + n + ' · 374 of 384 passed')
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
  expect((await page.pageErrors()).map((error) => error.message)).toEqual([])
})

test('provisional cases are visible before grading and vanish when paused', async ({ page }) => {
  test.setTimeout(50000)
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption('3')
  await page.getByRole('button', { name: 'Continue' }).click()
  await page.getByRole('link', { name: 'Workspace', exact: true }).click()
  const b = await (await page.request.get('/invitation-matrix.ndjson')).json()
  b.name = 'Long invitation check'
  b.matrix.axes[2].range = [0, 63]
  b.matrix.axes[3].range = [1, 64]
  b.jobs = 1
  b.matrix.jobSeconds = 180
  b.cases = 393216
  await page.getByLabel('Choose corpus').setInputFiles({
    name: 'expiry.ndjson',
    mimeType: 'application/x-ndjson',
    buffer: Buffer.from(JSON.stringify(b)),
  })
  const [registered] = await Promise.all([
    page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith('/corpora')),
    page.getByRole('button', { name: 'Register corpus' }).click(),
  ])
  expect(registered.status()).toBe(200)
  const { id } = await registered.json()
  await page.goto('/#home')
  await page.getByRole('button', { name: 'Practice run', exact: true }).click()
  await page.getByLabel('Product source').selectOption(id)
  await page.getByRole('checkbox', { name: /Run all 393,216 cases/ }).check()
  await page.getByRole('button', { name: 'Start mission' }).click()
  const pending = page.getByRole('status', { name: 'Provisional progress' })
  await expect(pending).toBeVisible({ timeout: 26000 })
  const mid = page.url().split('/').pop()
  const before = await (await page.request.get('/v1/missions/' + mid)).json()
  expect(before.mission.partial.cases).toBeGreaterThan(0)
  expect(before.mission.partial.cases).toBeLessThan(393216)
  expect(before.mission.tally).toBeUndefined()
  await expect(pending).toContainText('unfinished job')
  await expect(pending).toContainText('393,216')
  const pace = page.getByRole('region', { name: 'Job pace' })
  await pace.getByRole('button', { name: 'Check job pace' }).click()
  await expect(pace.getByText('Median progress')).toBeVisible()
  await expect(pace).toContainText('180 seconds')
  await expect(pace).toContainText('1 unexpired assignment')
  const sample = await (await page.request.get('/v1/missions/' + mid + '/pace')).json()
  expect(sample).toMatchObject({
    jobs: 1,
    graded: 0,
    unexpired: 1,
    expired: 0,
    noPage: 0,
    jobSeconds: 180,
  })
  expect(sample.reportedCases).toBeGreaterThanOrEqual(before.mission.partial.cases)
  expect(sample.progress.p50).toBeLessThan(10000)
  expect(sample.pools).toBeUndefined()
  await pace.getByRole('button', { name: 'Compare worker pools' }).click()
  const byPool = pace.getByRole('region', { name: 'Pace by pool' })
  await expect(byPool).toContainText('Shared pool')
  await expect(byPool).toContainText('1 unexpired')
  await expect(byPool).toContainText('0 expired')
  await expect(byPool).toContainText('0 without a page')
  await pace.getByRole('button', { name: 'Refresh job pace' }).click()
  await expect(byPool).toContainText('Shared pool')
  expect((await page.request.get('/v1/missions/' + mid + '/pace?pools=1&pools=0')).status()).toBe(
    400,
  )
  const live = await (await page.request.get('/v1/missions/' + mid + '/activity')).json()
  expect(live.summary.peakActive).toBe(0)
  await page.setViewportSize({ width: 375, height: 812 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
  await page.getByRole('button', { name: 'Pause', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Resume' })).toBeVisible()
  await expect(pending).toHaveCount(0)
  const after = await (await page.request.get('/v1/missions/' + mid)).json()
  expect(after.mission.partial).toBeUndefined()
  expect(after.mission.tally).toBeUndefined()
  const strip = page.getByLabel('Last admission closure')
  await expect(strip).toContainText('1 of 1 worker returns confirmed', { timeout: 10000 })
  const stopReceipt = page.getByRole('button', { name: 'Stop receipt' })
  await stopReceipt.click()
  await expect(pace).toHaveCount(0)
  const receipt = page.getByRole('dialog', { name: 'Stop receipt' })
  await expect(receipt).toContainText('No unresolved charges')
  await inspectExport(page, receipt, before.mission.id)
  await receipt.getByText('Individual returns').click()
  await receipt.locator('.recallAttempts details summary').click()
  await expect(receipt).toContainText('Charge · Settled')
  await expect(receipt).toContainText('Return at')
  expect(await receipt.evaluate((e) => e.scrollWidth <= e.clientWidth)).toBe(true)
  await receipt.getByRole('button', { name: 'Close dialog' }).click()
  await page.getByRole('button', { name: 'Stop', exact: true }).click()
  await page.getByRole('button', { name: 'Stop mission' }).click()
  await expect(strip).toContainText('No workers assigned at this stop')
  await stopReceipt.click()
  await receipt.getByRole('button', { name: 'Earlier stop' }).click()
  await expect(receipt).toContainText('Paused · Rev 1')
  await receipt.getByRole('button', { name: 'Latest stop' }).click()
  await expect(receipt).toContainText('Cancelled · Rev 1')
  await page.route('**/recall?generation=*', (route) => route.fulfill({ status: 503, body: '{}' }))
  await receipt.getByRole('button', { name: 'Refresh receipt' }).click()
  await expect(receipt).toContainText('Stop receipt unavailable')
  await expect(receipt).not.toContainText('No unresolved charges')
  await page.unroute('**/recall?generation=*')
  await receipt.getByRole('button', { name: 'Retry' }).click()
  await expect(receipt).toContainText('Cancelled · Rev 1')
  expect((await page.pageErrors()).map((error) => error.message)).toEqual([])
})
