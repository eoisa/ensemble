import { test, expect } from '@playwright/test'
import type { Page } from '@playwright/test'

async function login(page: Page, index: number) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption(String(index))
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
}

async function submit(page: Page, path: string, data: object) {
  const r = await page.request.post('/v1/' + path, {
    data,
    headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: 'http://127.0.0.1:7312' },
  })
  expect(r.status(), await r.text()).toBe(200)
  return (await r.json()).id as string
}

test('follow selected public topics and inspect their contribution to the mission', async ({
  page,
  browser,
}) => {
  const member = await browser.newPage()
  await Promise.all([login(page, 3), login(member, 4)])
  const selected = await submit(member, 'workspaces/product/threads', {
    title: 'Funnel measurements',
  })
  const reference = await submit(member, 'threads/' + selected + '/posts', {
    intent: 'finding',
    text: 'Approved observation from the signup cohort.',
    allowAgents: true,
    agentSnapshot: 'studio-demo',
    route: 'models',
  })
  const unrelated = await submit(member, 'workspaces/product/threads', { title: 'Other team' })
  const omitted = await submit(member, 'threads/' + unrelated + '/posts', {
    intent: 'proposal',
    text: 'Unrelated work',
    allowAgents: true,
  })
  const hidden = await submit(member, 'workspaces/product/threads', {
    title: 'Funnel restricted',
    private: true,
  })
  await member.close()
  const privateRequest = await page.request.post('/v1/workspaces/product/missions', {
    data: { goal: 'Try hidden topic.', forum: true, follow: [hidden] },
    headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: 'http://127.0.0.1:7312' },
  })
  expect(privateRequest.status()).toBe(404)
  await page.getByRole('button', { name: 'Make onboarding better' }).click()
  await page.getByRole('button', { name: 'Practice run', exact: true }).click()
  await page.getByLabel('Open a team thread').check()
  const mode = page.getByLabel('Discussions to include')
  await mode.selectOption('team')
  await expect(page.getByLabel('Search public discussions')).toHaveCount(0)
  await mode.selectOption('follow')
  const start = page.getByRole('button', { name: 'Start mission' })
  await expect(start).toBeDisabled()
  await page.getByLabel('Search public discussions').fill('Funnel')
  const options = page.getByLabel('Add public discussion')
  await expect(options.locator('option')).toHaveCount(2)
  await expect(options).not.toContainText('restricted')
  await options.selectOption(selected)
  await page.getByRole('button', { name: 'Remove Funnel measurements' }).click()
  await expect(start).toBeDisabled()
  await options.selectOption(selected)
  await page.setViewportSize({ width: 375, height: 812 })
  await expect(page.locator('.chosenTopic')).toContainText('Funnel measurements')
  await expect
    .poll(() => page.evaluate(() => document.documentElement.scrollWidth))
    .toBeLessThanOrEqual(375)
  await start.click()
  await expect(page.getByText('Practice run complete')).toBeVisible({ timeout: 15000 })
  const id = new URL(page.url()).hash.split('/')[1]
  const detail = await (await page.request.get('/v1/missions/' + id)).json()
  expect(detail.mission.follow).toEqual([selected])
  expect(detail.mission.context).toContain(reference)
  expect(detail.mission.context).not.toContain(omitted)
  await page.getByLabel('Mission information').click()
  const info = page.getByRole('dialog')
  await expect(info).toContainText('Team and selected topics')
  await expect(info.getByRole('link', { name: 'Funnel measurements' })).toHaveAttribute(
    'href',
    '#forum/' + selected,
  )
  await expect
    .poll(() => info.evaluate((e) => e.scrollWidth - e.clientWidth))
    .toBeLessThanOrEqual(1)
  await page.getByLabel('Close dialog').click()
  await page.setViewportSize({ width: 1350, height: 940 })
  await page.locator('.taskItem').first().click()
  await page.getByRole('button', { name: 'Inspect inputs' }).click()
  await expect(info.getByRole('link', { name: 'Followed topic' })).toHaveAttribute(
    'href',
    '#forum/' + selected,
  )
  await expect(info).toContainText(reference)
  const pin = info.locator('.inputBoundary').filter({ hasText: 'studio-demo' }).first()
  await expect(pin).toContainText('Local, OpenAI and Anthropic')
  await expect(pin.locator('[title]')).toHaveAttribute('title', /^[a-f0-9]{64}$/)
  await page.setViewportSize({ width: 375, height: 812 })
  await expect
    .poll(() => info.evaluate((e) => e.scrollWidth - e.clientWidth))
    .toBeLessThanOrEqual(1)
  await expect(info).not.toContainText(omitted)
  expect(await page.pageErrors()).toEqual([])
})

test('exclude a contested finding and its citation before the first assignment', async ({
  page,
  browser,
}) => {
  const member = await browser.newPage()
  await Promise.all([login(page, 3), login(member, 4)])
  const topic = await submit(member, 'workspaces/product/threads', {
    title: 'Proposed denominators',
  })
  const path = 'threads/' + topic + '/posts'
  const source = await submit(member, path, {
    intent: 'finding',
    text: 'Count only signed-in visits.',
    allowAgents: true,
  })
  const reply = await submit(member, path, {
    intent: 'proposal',
    text: 'Compare this with last week.',
    references: [source],
    allowAgents: true,
  })
  await member.close()
  await submit(page, path, {
    intent: 'challenge',
    text: 'This excludes people who exited on sign-in.',
    references: [source],
  })
  const mission = await submit(page, 'workspaces/product/missions', {
    goal: 'Make onboarding better.',
    forum: true,
    follow: [topic],
  })
  await page.goto('/#mission/' + mission)
  await expect(page.getByText('Practice run complete')).toBeVisible({ timeout: 15000 })
  const detail = await (await page.request.get('/v1/missions/' + mission)).json()
  for (const id of [source, reply]) expect(detail.mission.context ?? []).not.toContain(id)
  const turns = detail.expenses
    .filter((entry: { task: string }) => entry.task === detail.tasks[0].id)
    .sort((a: { at: string }, b: { at: string }) => Date.parse(a.at) - Date.parse(b.at))
  const receipt = async (attempt: string) =>
    (await page.request.get('/v1/attempts/' + attempt + '/inputs')).json()
  const first = await receipt(turns[0].attempt)
  expect(first.forumOmitted).toBe(2)
  expect(first.direct ?? []).toHaveLength(0)
  expect(first.sources ?? []).toHaveLength(0)
  // The lead later challenges a team finding. Both that finding and
  // the challenge reference it, independently of the followed topic.
  const final = await receipt(detail.tasks[0].attempt)
  expect(final.forumOmitted).toBe(4)
  expect(final.direct ?? []).toHaveLength(0)
  expect(final.sources.length).toBeGreaterThan(0)
  await page.locator('.taskItem').first().click()
  await page.getByRole('button', { name: 'Inspect inputs' }).click()
  const info = page.getByRole('dialog')
  await expect(info).toContainText('Forum review omitted 4 posts')
  for (const id of [source, reply]) await expect(info).not.toContainText(id)
  await expect(info).toContainText(final.sources[0])
  await page.setViewportSize({ width: 375, height: 812 })
  await expect
    .poll(() => info.evaluate((e) => e.scrollWidth - e.clientWidth))
    .toBeLessThanOrEqual(1)
  await page.keyboard.press('Escape')
  await page.goto('/#forum/' + topic)
  await expect(page.locator('.post').filter({ hasText: 'This excludes people' })).toBeVisible()
  await page.goto('/#forum/' + detail.mission.topic)
  await expect(page.locator('.post').filter({ hasText: 'The activation gap alone' })).toBeVisible()
  expect(await page.pageErrors()).toEqual([])
})
