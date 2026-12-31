import { test, expect, type Page } from '@playwright/test'

async function login(page: Page, index: number) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption(String(index))
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
}

test('a forum sample needs a reviewer, a fresh command, and an approved model excerpt', async ({
  page,
  browser,
}) => {
  await login(page, 1)
  const endpoint = '/v1/forum-review'
  const headers = { 'Idempotency-Key': crypto.randomUUID(), Origin: new URL(page.url()).origin }
  expect((await page.request.get(endpoint)).status()).toBe(403)
  expect((await page.request.post(endpoint, { headers, data: { action: 'draw' } })).status()).toBe(
    403,
  )
  await page.goto('/#oversight')
  await expect(page.getByRole('button', { name: 'Forum spot check' })).toHaveCount(0)
  const reviewer = await browser.newPage()
  await login(reviewer, 2)
  expect(
    (
      await reviewer.request.post(endpoint, {
        headers: { Origin: headers.Origin },
        data: { action: 'draw' },
      })
    ).status(),
  ).toBe(400)
  const spoof = await reviewer.request.post(endpoint, {
    headers,
    data: { action: 'draw', reviewer: 'alex' },
  })
  expect(spoof.status()).toBe(400)
  await reviewer.goto('/#oversight')
  await reviewer.getByRole('button', { name: 'Forum spot check' }).click()
  await reviewer.getByRole('button', { name: 'Draw an excerpt' }).click()
  await expect(reviewer.getByText(/No eligible excerpts/)).toBeVisible()
  await reviewer.close()
})

for (const width of [375, 1440]) {
  test(`review a clipped excerpt, recover a stale vote and open the original at ${width}px`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height: 840 })
    await login(page, 0)
    const log: unknown[] = []
    const keys: string[] = []
    const text = '💡 Review <strong>this finding</strong> ' + 'a'.repeat(210)
    let state = 'initial'
    await page.route('**/v1/forum-review', (route) => {
      const req = route.request()
      if (req.method() === 'POST') {
        const inBody = req.postDataJSON()
        log.push(inBody)
        keys.push(req.headers()['idempotency-key'])
        if (inBody.action === 'draw') {
          state = state === 'stale' ? 'second' : 'first'
          return route.fulfill({ json: { id: 'sample_' + state, state: 'assigned' } })
        }
        state = state === 'first' ? 'stale' : 'complete'
        return route.fulfill({
          json: { id: inBody.sample, state: state === 'stale' ? 'unavailable' : inBody.decision },
        })
      }
      const current =
        state === 'first' || state === 'second'
          ? { id: 'sample_' + state, text, truncated: true }
          : undefined
      return route.fulfill({
        json:
          state === 'complete'
            ? { assessed: 1, concerns: 1, last: 'accuracy', lastThread: 'thread_check' }
            : { assessed: 0, concerns: 0, current },
      })
    })
    await page.goto('/#oversight')
    const toggle = page.getByRole('button', { name: 'Forum spot check' })
    const panel = page.getByRole('region', { name: 'Forum spot check' })
    await toggle.click()
    const draw = panel.getByRole('button', { name: 'Draw an excerpt' })
    await draw.click()
    const quote = panel.locator('blockquote')
    await expect(quote).toHaveText(text)
    await expect(quote.locator('strong')).toHaveCount(0)
    await expect(panel.getByText(/Partial excerpt/)).toBeVisible()
    await expect(panel.getByRole('link')).toHaveCount(0)
    await expect(panel.getByRole('button', { name: 'Save assessment' })).toBeDisabled()
    await toggle.click()
    await toggle.click()
    await expect(quote).toHaveText(text)
    await panel.getByRole('combobox', { name: 'Assessment' }).selectOption('clear')
    await panel.getByRole('button', { name: 'Save assessment' }).click()
    await expect(panel.getByText(/assessment was not counted/)).toBeVisible()
    await draw.click()
    await panel.getByRole('combobox', { name: 'Assessment' }).selectOption('accuracy')
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    )
    await panel.getByRole('button', { name: 'Report concern' }).click()
    await expect(panel.getByText(/sent to the incident queue/)).toBeVisible()
    await expect(panel.getByRole('link', { name: 'Open reviewed thread' })).toHaveAttribute(
      'href',
      '#forum/thread_check',
    )
    await expect(quote).toHaveCount(0)
    expect(log).toEqual([
      { action: 'draw' },
      { action: 'assess', sample: 'sample_first', decision: 'clear' },
      { action: 'draw' },
      { action: 'assess', sample: 'sample_second', decision: 'accuracy' },
    ])
    expect(new Set(keys.filter(Boolean)).size).toBe(4)
  })
}
