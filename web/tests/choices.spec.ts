import { test, expect } from '@playwright/test'
import type { Overview } from '../src/api'

for (const width of [375, 1440]) {
  test(`review optional local check selection and exact offers at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 840 })
    await page.goto('/')
    await page.getByLabel('Demo identity').selectOption('0')
    await page.getByRole('button', { name: 'Continue' }).click()
    await expect(page.getByText('Recent missions')).toBeVisible()
    const o: Overview = await (await page.request.get('/v1/overview')).json()
    const sources = [
      {
        id: 'src_seats',
        base: 'sample',
        name: 'Seat availability',
        corpus: {
          jobs: 40,
          cases: 320,
          digest: 'a'.repeat(64),
          function: 'seats',
          program: 'b'.repeat(64),
          path: 'src/seats.js',
          provenance: 'Multi-job fixture',
        },
      },
      {
        id: 'src_eligibility',
        base: 'sample',
        name: 'Invitation eligibility',
        corpus: {
          jobs: 4,
          cases: 1536,
          digest: 'c'.repeat(64),
          function: 'mayJoin',
          program: 'd'.repeat(64),
          path: 'src/entry.js',
          provenance: 'Synthetic status grid',
          matrix: 'e'.repeat(64),
          jobSeconds: 30,
          retries: 1,
        },
      },
    ]
    await page.route('**/v1/overview', (r) =>
      r.fulfill({
        json: {
          ...o,
          device: true,
          deviceBinding: 'f'.repeat(64),
          demo: true,
          evaluator: true,
          sources: [o.sources[0], ...sources],
        },
      }),
    )
    const requests: { body: string; key: string }[] = []
    await page.route('**/v1/workspaces/product/missions', (r) => {
      requests.push({
        body: r.request().postData()!,
        key: r.request().headers()['idempotency-key'],
      })
      return r.abort('failed')
    })
    await page.reload()
    const goal = page.getByLabel('Mission goal')
    const start = page.getByRole('button', { name: 'Start mission' })
    await goal.fill('Check the seat limit')
    await page.getByRole('button', { name: 'Local run' }).click()
    const source = page.getByLabel('Product source')
    await source.selectOption({ label: 'Let the lead choose a check' })
    const menu = page.getByRole('region', { name: 'Offer checks to the lead' })
    await expect(menu).toBeVisible()
    await expect(menu.getByLabel('Measure activity over a fixed window')).toBeVisible()
    await menu.getByRole('checkbox', { name: /Seat availability/ }).check()
    await expect(start).toBeDisabled()
    await goal.press('Enter')
    await expect(page.getByRole('alert')).toContainText('at least two checks')
    await menu.getByRole('checkbox', { name: /Invitation eligibility/ }).check()
    await expect(menu.getByRole('checkbox', { name: /Option 1 · Seat availability/ })).toBeChecked()
    await expect(
      menu.getByRole('checkbox', { name: /Option 2 · Invitation eligibility/ }),
    ).toBeChecked()
    await expect(menu).toContainText('150 worker seconds')
    await menu.getByText('Check identity').last().click()
    await expect(menu.getByText('c'.repeat(64))).toBeVisible()
    const consent = menu.getByRole('checkbox', { name: /I authorize/ })
    await consent.check()
    await expect(start).toBeEnabled()
    await menu
      .getByLabel('Describe Seat availability')
      .fill('Pending invites count against the limit.')
    await expect(consent).not.toBeChecked()
    await consent.check()
    await menu.getByLabel('Measure activity over a fixed window').check()
    await expect(consent).not.toBeChecked()
    await expect(menu).toContainText('Time spent deciding')
    await consent.check()
    await menu.getByLabel('Duration (s)').fill('60')
    await expect(consent).not.toBeChecked()
    await consent.check()
    await goal.fill('Check whether invitations consume seats')
    await expect(start).toBeDisabled()
    await consent.check()
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    )
    await start.click()
    await expect(page.getByRole('alert')).toContainText('Retry this draft')
    await start.click()
    await expect.poll(() => requests.length).toBe(2)
    expect(requests[0].key).toBeTruthy()
    expect(requests[0]).toEqual(requests[1])
    const payload = JSON.parse(requests[0].body)
    expect(payload).toEqual({
      mode: 'evaluation',
      goal: 'Check whether invitations consume seats',
      snapshot: '',
      forum: false,
      publish: false,
      deliverable: '',
      measurement: { target: 1, afterSeconds: 2, durationSeconds: 60 },
      evaluationOffers: [
        {
          source: 'src_seats',
          digest: 'a'.repeat(64),
          description: 'Pending invites count against the limit.',
        },
        { source: 'src_eligibility', digest: 'c'.repeat(64) },
      ],
    })
    await source.selectOption('src_eligibility')
    await expect(menu).toHaveCount(0)
    await expect(start).toBeDisabled()
    await expect(page.getByLabel(/Run all 1,536 cases/)).not.toBeChecked()
    await source.selectOption({ label: 'Let the lead choose a check' })
    await expect(menu).toContainText('0 of 6')
    await expect(start).toBeDisabled()
  })
}
