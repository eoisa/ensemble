import { test, expect, type Page } from '@playwright/test'
import { createHash, randomUUID } from 'node:crypto'

test.afterEach(async ({ page }) => {
  expect((await page.pageErrors()).map((error) => error.message)).toEqual([])
})

async function login(page: Page) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption('0')
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
  await page.getByRole('link', { name: 'Workspace', exact: true }).click()
}

function snapshot(name: string) {
  const body =
    JSON.stringify(
      {
        name,
        brief: 'private-brief',
        base: 'b'.repeat(40),
        files: { 'src/test.js': 'private-file', 'src/summary.txt': 'Δ calculation' },
      },
      null,
      2,
    ) + '\n'
  const buffer = Buffer.from(body)
  return { name: 'snapshot.json', mimeType: 'application/json', buffer }
}

test('preview exact Git source bytes locally and compare before upload', async ({ page }) => {
  await login(page)
  const name = 'Source ' + randomUUID()
  const file = snapshot(name)
  const received: Buffer[] = []
  page.on('request', (request) => {
    if (request.url().endsWith('/snapshots')) received.push(request.postDataBuffer()!)
  })
  const sha = createHash('sha256').update(file.buffer).digest('hex')
  const input = page.getByLabel('Import JSON snapshot')
  const review = page.getByRole('dialog', { name: 'Review product source' })
  await input.setInputFiles({
    ...file,
    buffer: Buffer.from('{"name":"a","files":{"x":"ok"},"Checkſ":{}}'),
  })
  await expect(page.getByRole('alert').filter({ hasText: 'exact field names' })).toBeVisible()
  await expect(review).toHaveCount(0)
  await input.setInputFiles(file)
  await expect(review).toBeVisible()
  await expect(review).toContainText('Northstar Studio')
  await expect(review).toContainText('b'.repeat(40))
  await expect(review).toContainText(sha)
  await expect(review).toContainText('src/summary.txt')
  await expect(review).not.toContainText('private-')
  await review.getByRole('button', { name: 'Cancel' }).click()
  await expect(review).toHaveCount(0)
  await page.setViewportSize({ width: 375, height: 720 })
  await input.setInputFiles(file)
  const expected = review.getByLabel(/Expected SHA-256/)
  await expected.fill('a'.repeat(64))
  const confirm = review.getByRole('button', { name: 'Import to workspace' })
  await expect(confirm).toBeDisabled()
  await expect(review.getByRole('alert')).toContainText('differs')
  await expected.fill(sha.toUpperCase())
  await expect(review.getByRole('status')).toContainText('matches')
  expect(await review.evaluate((d) => d.scrollWidth <= d.clientWidth + 1)).toBe(true)
  expect(received).toHaveLength(0)
  const [response] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/snapshots')),
    confirm.click(),
  ])
  expect(response.status()).toBe(200)
  expect(response.request().headers()['x-isa-view']).toMatch(/northstar\/product\/alex\/admin$/)
  expect(received).toHaveLength(1)
  expect(received[0].equals(file.buffer)).toBe(true)
  await expect(review).toHaveCount(0)
  await expect(page.locator('.memberLine').filter({ hasText: name })).toBeVisible()
})

test('shared cookies cannot redirect an existing source preview to another customer', async ({
  page,
}) => {
  await login(page)
  const other = await page.context().newPage()
  await other.goto('/')
  const accounts = (await (await other.request.get('/auth/options')).json()).accounts
  const name = 'Untouched ' + randomUUID()
  await page.getByLabel('Import JSON snapshot').setInputFiles(snapshot(name))
  await expect(page.getByRole('dialog')).toContainText(accounts[0].workspace)
  async function switchSession(index: number) {
    const { tenant, space, user } = accounts[index]
    const resp = await other.request.post('/auth/login', {
      headers: { Origin: new URL(other.url()).origin, 'Idempotency-Key': randomUUID() },
      data: { tenant, space, user },
    })
    expect(resp.status()).toBe(200)
    const overview = await (await other.request.get('/v1/overview')).json()
    expect(overview.tenant).toBe(tenant)
    expect(JSON.stringify(overview)).not.toContain(name)
  }
  expect(accounts[0].space).toBe(accounts[3].space)
  expect(accounts[0].user).toBe(accounts[3].user)
  expect(accounts[0].tenant).not.toBe(accounts[3].tenant)
  await switchSession(3)
  const [response] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/snapshots')),
    page.getByRole('button', { name: 'Import to workspace' }).click(),
  ])
  expect(response.status()).toBe(409)
  expect((await response.json()).code).toBe('view_changed')
  expect(response.request().headers()['x-isa-view']).toContain(accounts[0].tenant + '/')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(page.getByText('Recent missions')).toBeVisible()
  await expect(page.locator('.top')).toContainText(accounts[3].workspace)
  await switchSession(3)
  await switchSession(0)
  await other.close()
})
