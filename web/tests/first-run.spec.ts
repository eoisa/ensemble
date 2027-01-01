import { test, expect, type Page } from '@playwright/test'
import { readFile } from 'node:fs/promises'
import type { Overview } from '../src/api'

async function open(page: Page) {
  await page.goto('/#alpha')
  await page.getByLabel('Demo identity').selectOption('0')
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByRole('heading', { name: 'Give the team its first goal' })).toBeVisible()
}

for (const width of [320, 1366])
  test('guided practice, verification and evidence at ' + width + 'px', async ({ page }) => {
    await page.setViewportSize({ width, height: 830 })
    const starts: Record<string, unknown>[] = []
    page.on('request', (req) => {
      if (req.method() === 'POST' && req.url().endsWith('/workspaces/product/missions'))
        starts.push(req.postDataJSON())
    })
    await open(page)
    const chart = page.getByRole('region', { name: 'Sample activation rates' })
    const csv = await readFile('../internal/fixture/product/events.csv', 'utf8')
    for (const row of csv.trim().split('\n').slice(1)) {
      const [, size, hits] = row.split(',')
      await expect(chart).toContainText(hits + ' of ' + size)
      await expect(chart).toContainText(String((100 * Number(hits)) / Number(size)) + '%')
    }
    await expect(page.getByText('“Make onboarding better.”')).toBeVisible()
    await expect(page.getByText('Use sample information only.', { exact: false })).toBeVisible()
    await expect(page.getByRole('radio')).toHaveCount(0)
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    )
    expect(starts).toHaveLength(0)
    await page.getByRole('button', { name: 'Start practice run' }).click()
    await expect(page.getByText('Practice run complete')).toBeVisible({ timeout: 15000 })
    await expect(page).toHaveTitle('Mission · Ensemble')
    await expect(page.locator('.teamPanel')).toContainText('Lead · Practice team')
    expect(starts).toHaveLength(1)
    expect(starts[0]).toMatchObject({
      goal: 'Make onboarding better.',
      mode: 'local',
      forum: true,
      teamOnly: true,
      snapshot: 'studio-demo',
      publish: false,
    })
    expect(starts[0]).not.toHaveProperty('localModel')
    const result = page.getByRole('region', { name: 'Invitation check results' })
    await expect(result).toContainText('22/28')
    await expect(result).toContainText('28/28')
    await expect(result).toContainText('8 invalid invitations')
    await expect(result).toContainText('six reached the workspace')
    await expect(result).toContainText('No release yet.')
    await expect(result).toContainText('still need to measure')
    await expect(page.getByRole('figure', { name: 'Verified edit' })).toBeVisible()
    await page.getByRole('button', { name: 'Review evidence' }).click()
    await expect(page.locator('.diff')).toContainText('returnedFromSignIn')
    expect(
      await page
        .locator('.artifact summary')
        .evaluateAll((rows) => rows.every((row) => row.scrollWidth <= row.clientWidth + 1)),
    ).toBe(true)
    await page.reload()
    await page.getByRole('link', { name: 'Try another guided run' }).click()
    await page.getByRole('link', { name: 'Back to missions' }).click()
    await page.getByRole('link', { name: 'New here? Try a guided mission' }).click()
    await expect(page.getByRole('button', { name: 'Start practice run' })).toBeVisible()
    expect(starts).toHaveLength(1)
  })

async function setupDevice(page: Page) {
  await open(page)
  const o: Overview = await (await page.request.get('/v1/overview')).json()
  o.device = true
  await page.route('**/v1/overview', (route) => route.fulfill({ json: o }))
  await page.reload()
  await expect(page.getByRole('radio', { name: /Practice run/ })).toBeChecked()
  return o
}

test('device choice is explicit and retries use the original submission', async ({ page }) => {
  const requests: { id: string; body: string }[] = []
  await page.route('**/v1/workspaces/product/missions', async (route) => {
    const r = route.request()
    if (r.method() !== 'POST') return route.continue()
    requests.push({ id: r.headers()['idempotency-key'], body: r.postData()! })
    await route.fulfill({ status: 503, json: { error: 'No response' } })
  })
  await setupDevice(page)
  await page.getByRole('radio', { name: /On-device team/ }).check()
  await expect(page.getByRole('button', { name: 'Start on-device mission' })).toBeEnabled()
  expect(requests).toHaveLength(0)
  await page.getByRole('button', { name: 'Start on-device mission' }).click()
  await expect(page.getByRole('alert')).toContainText('could not be confirmed')
  await expect(page.getByRole('radio', { name: /Practice run/ })).toBeDisabled()
  await page.getByRole('button', { name: 'Retry submission' }).click()
  await expect.poll(() => requests.length).toBe(2)
  expect(requests[0].id).toBeTruthy()
  expect(requests[1]).toEqual(requests[0])
  expect(JSON.parse(requests[0].body)).toMatchObject({
    mode: 'local',
    localModel: 'ensemble-qwen3-4b',
    snapshot: 'studio-demo',
    deliverable: 'change',
    forum: true,
    teamOnly: true,
    publish: false,
  })
})

test('trial stays inside a live local demo and respects a paused workspace', async ({ page }) => {
  const o = await setupDevice(page)
  o.workspace.frozen = true
  await page.reload()
  await expect(page.getByRole('button', { name: 'Start practice run' })).toBeDisabled()
  await expect(page.getByRole('alert').filter({ hasText: 'workspace is paused' })).toBeVisible()
  o.workspace.frozen = false
  o.demo = false
  await page.reload()
  await expect(page.getByText('Recent missions')).toBeVisible()
  await expect(page.getByRole('link', { name: /guided mission/ })).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Start practice run' })).toHaveCount(0)
})
