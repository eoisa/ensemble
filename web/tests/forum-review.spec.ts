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
  const denied = await page.request.post(endpoint, {
    headers: { ...headers, 'Idempotency-Key': crypto.randomUUID() },
    data: { action: 'repeated' },
  })
  expect(denied.status()).toBe(403)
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
  await reviewer.getByRole('button', { name: 'Review most reused post' }).click()
  await expect(reviewer.getByText(/No eligible post appeared in two or more/)).toBeVisible()
  await reviewer.getByRole('button', { name: 'Draw from earlier requests' }).click()
  await expect(reviewer.getByText(/reached the end/)).toBeVisible()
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
        if (inBody.action === 'earlier' && state === 'stale') {
          state = 'continue'
          return route.fulfill({ json: { state: 'earlier_more' } })
        }
        if (
          inBody.action === 'draw' ||
          inBody.action === 'repeated' ||
          inBody.action === 'earlier'
        ) {
          state = state === 'continue' ? 'second' : 'first'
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
    const draw = panel.getByRole('button', {
      name: width === 375 ? 'Review most reused post' : 'Draw an excerpt',
    })
    const earlier = panel.getByRole('button', { name: 'Draw from earlier requests' })
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    )
    await draw.click()
    await expect(earlier).toHaveCount(0)
    await expect(panel.getByRole('button', { name: 'Review most reused post' })).toHaveCount(0)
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
    await earlier.click()
    await expect(panel.getByText(/earlier requests to continue/)).toBeVisible()
    await earlier.click()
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
      { action: width === 375 ? 'repeated' : 'draw' },
      { action: 'assess', sample: 'sample_first', decision: 'clear' },
      { action: 'earlier' },
      { action: 'earlier' },
      { action: 'assess', sample: 'sample_second', decision: 'accuracy' },
    ])
    expect(new Set(keys.filter(Boolean)).size).toBe(5)
  })
}

test('forum traffic separates approved requests from delivery and excludes other readers', async ({
  page,
  browser,
}) => {
  await login(page, 0)
  const response = await page.request.post('/v1/workspaces/product/missions', {
    data: { goal: 'Make onboarding better.', forum: true, teamOnly: true },
    headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: new URL(page.url()).origin },
  })
  expect(response.status()).toBe(200)
  const id = (await response.json()).id
  const mission = '/v1/missions/' + id
  const endpoint = mission + '/forum-traffic'
  await expect
    .poll(async () => (await (await page.request.get(mission)).json()).mission.state, {
      timeout: 30000,
    })
    .toBe('delivered')
  const baseline = await page.request.get(endpoint)
  expect(baseline.status()).toBe(200)
  expect(await baseline.json()).toMatchObject({
    mission: id,
    revision: 1,
    total: { requests: 0, selections: 0 },
    routes: [],
  })
  expect((await page.request.get(endpoint + '?revision=2')).status()).toBe(400)
  const member = await browser.newPage()
  await login(member, 1)
  expect((await member.request.get(endpoint)).status()).toBe(403)
  await member.goto('/#mission/' + id)
  await member.getByRole('button', { name: 'Review evidence' }).click()
  await expect(member.getByRole('heading', { name: 'Evidence', exact: true })).toBeVisible()
  await expect(member.getByText('Inspect forum use')).toHaveCount(0)
  await member.close()
  const reviewer = await browser.newPage()
  await login(reviewer, 2)
  expect((await reviewer.request.get(endpoint)).status()).toBe(200)
  await reviewer.close()
  await page.setViewportSize({ width: 375, height: 760 })
  await page.goto('/#mission/' + id)
  await page.getByRole('button', { name: 'Review evidence' }).click()
  await page.getByRole('button', { name: 'Inspect forum use' }).click()
  const dialog = page.getByRole('dialog', { name: 'Forum in model requests' })
  await expect(dialog).toContainText('No model requests were approved')
  const totals = {
    requests: 7,
    withForum: 5,
    posts: 3,
    tasks: 2,
    selections: 8,
    clipped: 3,
    repeated: 4,
    own: 1,
    bytes: 1425,
  }
  let revision = 1
  await page.route('**' + endpoint, (r) =>
    r.fulfill({
      json: {
        mission: id,
        revision,
        total: totals,
        routes: [{ ...totals, provider: 'anthropic', role: 'analyst' }],
      },
    }),
  )
  await dialog.getByRole('button', { name: 'Refresh' }).click()
  await expect(dialog).toContainText('5 of 7 approved model requests')
  await expect(dialog).toContainText('8 appearances · 3 clipped · 4 repeated · 1 own')
  await expect(dialog).toContainText('Anthropic')
  expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth + 1)).toBe(true)
  totals.requests = totals.withForum = totals.selections = totals.posts = totals.tasks = 1
  totals.clipped = totals.repeated = totals.own = 0
  totals.bytes = 102
  await dialog.getByRole('button', { name: 'Refresh' }).click()
  await expect(dialog).toContainText('1 of 1 approved model request included')
  await expect(dialog).toContainText('1 appearance · 0 clipped')
  revision = 2
  await dialog.getByRole('button', { name: 'Refresh' }).click()
  await expect(dialog.getByRole('alert')).toContainText('current mission and revision')
  await expect(dialog.getByText('Anthropic')).toHaveCount(0)
})
