import { test, expect } from '@playwright/test'
import type { Overview } from '../src/api'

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

for (const width of [375, 1440]) {
  test(`review optional local check selection and exact offers at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 840 })
    await page.goto('/')
    await page.getByLabel('Demo identity').selectOption('0')
    await page.getByRole('button', { name: 'Continue' }).click()
    await expect(page.getByText('Recent missions')).toBeVisible()
    const o: Overview = await (await page.request.get('/v1/overview')).json()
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
    await page.getByRole('button', { name: 'Practice run' }).click()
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

for (const width of [390, 1440]) {
  test(`review the two billed readings before starting at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 890 })
    await page.goto('/')
    await page.getByLabel('Demo identity').selectOption('0')
    await page.getByRole('button', { name: 'Continue' }).click()
    await expect(page.getByText('Recent missions')).toBeVisible()
    const o: Overview = await (await page.request.get('/v1/overview')).json()
    const roles = { lead: 'openai/brief', reviewer: 'anthropic/review' }
    await page.route('**/v1/overview', (r) =>
      r.fulfill({
        json: {
          ...o,
          demo: false,
          routes: roles,
          device: false,
          accountReadings: true,
          evaluator: true,
          sources: [o.sources[0], ...sources],
        },
      }),
    )
    const submits: { body: string; key: string }[] = []
    await page.route('**/v1/workspaces/product/missions', (r) => {
      submits.push({ body: r.request().postData()!, key: r.request().headers()['idempotency-key'] })
      return r.abort('failed')
    })
    let view = 'changed'
    const marker = '4'.repeat(64)
    const description = 'Include pending invitations in the seat count.'
    const goal = 'Do available seats include pending invitations?'
    let checks = 0
    await page.route('**/v1/workspaces/product/mission-preview', (r) => {
      const draft = r.request().postDataJSON()
      expect(draft).toMatchObject({
        goal,
        mode: 'evaluation',
        accountReadings: true,
        budget: 250000,
        snapshot: '',
        publish: false,
        forum: false,
        deliverable: '',
      })
      expect(draft.previewId).toBeUndefined()
      expect(draft.evaluationOffers).toEqual(
        sources.map((source, i) => ({
          source: source.id,
          digest: source.corpus.digest,
          ...(i === 0 ? { description } : {}),
        })),
      )
      const shared = { requestsLeft: 42, tokensLeft: 50000, concurrentLeft: 3, tokens: 12000 }
      checks++
      return r.fulfill({
        json: {
          id: marker,
          at: '2026-12-31T11:00:00Z',
          mode: 'evaluation',
          snapshot: '',
          base: '',
          files: 0,
          deliverable: '',
          source: 'Approved evaluation options',
          slots: 4,
          availableSlots: 3,
          recentProcesses: 2,
          checkinSeconds: 30,
          leadStatus: 'fits',
          leadReserve: 10000,
          readingReserve: 40000,
          budget: draft.budget,
          workspaceRemaining: view === 'low' ? 30000 : 500000,
          publish: false,
          forum: false,
          waitForOwner: false,
          routes: [
            { ...shared, role: 'lead', provider: roles.lead, pool: 1, price: 10000 },
            {
              ...shared,
              role: 'reviewer',
              provider: roles.reviewer,
              pool: 2,
              price: view === 'changed' ? 70000 : 30000,
            },
          ],
          readings: sources.map(({ name, corpus }, i) => ({
            name,
            function: corpus.function,
            jobs: corpus.jobs,
            examples: corpus.cases,
            ...(i === 0
              ? { description: view === 'text' ? 'Unapproved replacement' : description }
              : {}),
          })),
        },
      })
    })
    await page.reload()
    const field = page.getByLabel('Mission goal')
    await field.fill(goal)
    await page.getByRole('button', { name: 'Practice run' }).click()
    await page.getByLabel('Product source').selectOption({ label: 'Let the lead choose a check' })
    const menu = page.getByRole('region', { name: 'Offer checks to the lead' })
    await expect(menu).toContainText('workspace’s model accounts')
    await expect(menu).not.toContainText('Qwen')
    await menu.getByRole('checkbox', { name: /Seat availability/ }).check()
    await menu.getByRole('checkbox', { name: /Invitation eligibility/ }).check()
    await menu.getByLabel('Describe Seat availability').fill(description)
    const consent = menu.getByRole('checkbox', { name: /I authorize/ })
    await consent.check()
    await page.getByLabel('Limit in USD').fill('0.25')
    await expect(consent).not.toBeChecked()
    await consent.check()
    await field.press('Enter')
    await expect(page.getByRole('alert')).toContainText('reader routes, prices or checks changed')
    expect(submits).toHaveLength(0)
    const check = page.getByRole('button', { name: 'Review both calls' })
    view = 'text'
    await check.click()
    await expect.poll(() => checks).toBe(2)
    await expect(page.getByRole('alert')).toContainText('reader routes, prices or checks changed')
    expect(submits).toHaveLength(0)
    const dialog = page.getByRole('dialog', { name: 'Mission check' })
    const submit = dialog.getByRole('button', { name: 'Approve calls and start' })
    view = 'low'
    await check.click()
    await expect(dialog.getByRole('alert')).toContainText('remaining workspace budget')
    await expect(submit).toBeDisabled()
    await dialog.getByRole('button', { name: 'Back to draft' }).click()
    view = 'valid'
    await page.getByRole('button', { name: 'Review model charges' }).click()
    await expect(submit).toBeEnabled()
    await expect(dialog).toContainText('$0.04')
    await expect(dialog).toContainText('openai/brief · Up to $0.01')
    await expect(dialog).toContainText('anthropic/review · Up to $0.03')
    await expect(dialog).toContainText(description)
    await expect(dialog).toContainText(goal)
    await expect(dialog).not.toContainText('src/entry.js')
    await expect(dialog).not.toContainText('Qwen')
    expect(await dialog.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1)
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    )
    expect(submits).toHaveLength(0)
    await submit.click()
    await expect(dialog.getByRole('alert')).toContainText('Retry this draft')
    await dialog.getByRole('button', { name: 'Retry submission' }).click()
    await expect.poll(() => submits.length).toBe(2)
    expect(submits[0].key).toBeTruthy()
    expect(submits[0]).toEqual(submits[1])
    expect(JSON.parse(submits[0].body)).toMatchObject({
      accountReadings: true,
      previewId: marker,
      budget: 250000,
      goal,
    })
    expect(checks).toBe(4)
  })
}
