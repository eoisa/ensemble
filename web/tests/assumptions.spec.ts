import { test, expect, type Page } from '@playwright/test'
import type { Detail } from '../src/api'

async function login(page: Page, identity: number) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption(String(identity))
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
}

test('revisit the actual lead decisions, including original inputs only for reviewers', async ({
  page,
  browser,
}) => {
  await login(page, 0)
  await page.getByRole('button', { name: 'Make onboarding better' }).click()
  await page.getByRole('button', { name: 'Start mission' }).click()
  await expect(page.getByText('Local run complete')).toBeVisible({ timeout: 15000 })
  const id = page.url().split('#mission/')[1]
  const d: Detail = await (await page.request.get('/v1/missions/' + id)).json()
  const previous = d.messages.find((m) => m.assumption && m.id !== d.mission.assumptionId)!
  const current = d.workingAssumption!
  expect(previous.task).toBe(current.task)
  expect(previous.attempt).not.toBe(current.attempt)
  const view = page.getByRole('button', { name: 'Review working assumption' })
  for (const [width, entry] of [
    [375, current],
    [1440, previous],
  ] as const) {
    await page.setViewportSize({ width, height: 820 })
    const latest = entry === current
    const control = latest ? view : page.getByRole('button', { name: 'Review earlier assumption' })
    await control.click()
    const modal = page.getByRole('dialog', {
      name: latest ? 'Working assumption' : 'Earlier assumption',
    })
    for (const field of Object.values(entry.assumption!)) await expect(modal).toContainText(field)
    expect(await modal.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThan(2)
    const target = '/v1/attempts/' + entry.attempt + '/inputs'
    const response = page.waitForResponse((r) => r.url().endsWith(target))
    await modal.getByRole('button', { name: 'Inspect inputs' }).click()
    expect((await (await response).json()).task).toBe(entry.task)
    const inputs = page.getByRole('dialog', { name: 'Attempt inputs' })
    await expect(inputs).toContainText('Input digest')
    await inputs.getByLabel('Close dialog').click()
    await modal.getByLabel('Close dialog').click()
  }
  const q = page.getByLabel('Question for the lead')
  await q.fill('What are you assuming? Which alternatives did you consider?')
  await q.press('Enter')
  await expect(page.locator('.chat')).toContainText(current.assumption!.alternative)
  await expect(page.locator('.chat')).not.toContainText(previous.assumption!.alternative)
  const other = await browser.newPage()
  await login(other, 1)
  await other.goto('/#mission/' + id)
  await other.getByRole('button', { name: 'Review working assumption' }).click()
  const note = other.getByRole('dialog', { name: 'Working assumption' })
  await expect(note).toContainText(current.assumption!.premise)
  await expect(note.getByRole('button', { name: 'Inspect inputs' })).toHaveCount(0)
  expect((await other.request.get('/v1/attempts/' + current.attempt + '/inputs')).status()).toBe(
    403,
  )
  await other.close()
})
