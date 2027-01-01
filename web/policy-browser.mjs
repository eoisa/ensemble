// Run by scripts/corpus against its own disposable loopback deployment.
import { chromium, expect } from '@playwright/test'
import { readFile } from 'node:fs/promises'
import assert from 'node:assert/strict'

const [port, input, receipt] = process.argv.slice(2)
assert.match(port, /^[1-9][0-9]{3,4}$/)
assert(Number(port) < 65536 && !['7310', '7312'].includes(port))
const browser = await chromium.launch()
try {
  const page = await browser.newPage({ baseURL: 'http://127.0.0.1:' + port })
  page.setDefaultTimeout(15000)
  await page.goto('/')
  const who = page.getByLabel('Demo identity')
  const admin = who.locator('option').filter({ hasText: /^Northstar.*Alex Morgan.*admin$/ })
  await expect(admin).toHaveCount(1)
  await who.selectOption(await admin.getAttribute('value'))
  await page.getByRole('button', { name: 'Continue' }).click()
  await page.getByRole('link', { name: 'Workspace', exact: true }).click()
  const overview = await (await page.request.get('/v1/overview')).json()
  assert.equal(overview.tenant, 'evaluation-northstar')
  assert.equal(overview.actor.id, 'alex')
  assert.equal(overview.evaluationEngine, 'cel-v1')
  await expect(page.getByRole('link', { name: 'Input matrix' })).toHaveCount(0)
  const [sample] = await Promise.all([
    page.waitForEvent('download'),
    page.getByRole('link', { name: 'Private thread example' }).click(),
  ])
  assert.equal(sample.suggestedFilename(), 'private-policy.ndjson')
  assert.equal(
    (await readFile(await sample.path(), 'utf8')).replace('now < grantEnd', 'now <= grantEnd'),
    await readFile(input, 'utf8'),
  )
  await page.getByLabel('Choose corpus').setInputFiles(input)
  const [registered] = await Promise.all([
    page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith('/corpora')),
    page.getByRole('button', { name: 'Register corpus' }).click(),
  ])
  assert.equal(registered.status(), 200)
  const latest = await (await page.request.get('/v1/overview')).json()
  const added = latest.sources.filter(
    (s) => !overview.sources.some((p) => p.id === s.id) && s.corpus,
  )
  assert.equal(added.length, 1)
  const { id, corpus: manifest } = added[0]
  assert.equal(manifest.engine, 'cel-v1')
  assert.equal(manifest.cases, 4096)
  await expect(page.locator('.memberLine').filter({ hasText: id })).toBeVisible()
  await page.goto('/#home')
  await page.getByRole('button', { name: 'Practice run', exact: true }).click()
  await page.getByLabel('Product source').selectOption(id)
  const start = page.getByRole('button', { name: 'Start mission' })
  await expect(start).toBeDisabled()
  await page.setViewportSize({ width: 375, height: 812 })
  await page.getByRole('checkbox', { name: /Run all 4,096 cases/ }).check()
  const [created] = await Promise.all([
    page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith('/missions')),
    start.click(),
  ])
  assert.equal(created.request().postDataJSON().matrixId, manifest.digest)
  await expect(page.getByText('Evaluation complete', { exact: true })).toBeVisible({
    timeout: 30000,
  })
  const mid = page.url().split('/').pop()
  const data = await (await page.request.get('/v1/missions/' + mid)).json()
  assert.deepEqual(data.mission.tally, { jobs: 16, passing: 10, cases: 4096, passed: 4090 })
  assert.deepEqual(data.effects, [])
  assert(!JSON.stringify(data).includes('grantEnd'))
  await page.locator('.tabs button').filter({ hasText: 'Evidence' }).click()
  const panel = page.getByRole('region', { name: 'Protected evaluation' })
  await expect(panel).toContainText('CEL policy')
  await expect(panel.locator('.mismatches summary')).toHaveCount(6)
  const row = panel.locator('.mismatches details').first()
  await row.getByText('Job 2 · 255 of 256 passed').click()
  await expect(row).toContainText(
    'ensemble corpus explain --matrix-id ' +
      manifest.digest +
      ' --job 2 --receipt job-2.json POLICY.ndjson',
  )
  const [download] = await Promise.all([
    page.waitForEvent('download'),
    row.getByRole('button', { name: 'Save grade' }).click(),
  ])
  assert.equal(download.suggestedFilename(), 'job-2.json')
  await download.saveAs(receipt)
  assert((await page.evaluate(() => document.documentElement.scrollWidth)) <= 375)
  assert.deepEqual(
    (await page.pageErrors()).map((e) => e.message),
    [],
  )
  process.stdout.write(JSON.stringify({ id: mid, digest: manifest.digest }))
} finally {
  await browser.close()
}
