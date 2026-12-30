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
  await page.getByRole('button', { name: 'Local run', exact: true }).click()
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
  await expect(page.getByText('Local run complete')).toBeVisible({ timeout: 15000 })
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
