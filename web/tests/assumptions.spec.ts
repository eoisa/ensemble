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
  await expect(page.getByText('Practice run complete')).toBeVisible({ timeout: 15000 })
  const id = page.url().split('#mission/')[1]
  const d: Detail = await (await page.request.get('/v1/missions/' + id)).json()
  const previous = d.messages.find((m) => m.assumption && m.id !== d.mission.assumptionId)!
  const current = d.workingAssumption!
  expect(previous.task).toBe(current.task)
  expect(previous.attempt).not.toBe(current.attempt)
  expect(d.planOutcome).toMatchObject({
    mission: id,
    revision: d.mission.revision,
    assumption: current.id,
    patch: d.mission.candidate,
  })
  const view = page.getByRole('button', { name: 'Review assumption and outcome' })
  await expect(view).toContainText('Changed ' + d.planOutcome!.paths.join(', '))
  for (const [width, entry] of [
    [375, current],
    [1440, previous],
  ] as const) {
    await page.setViewportSize({ width, height: 820 })
    const latest = entry === current
    const control = latest ? view : page.getByRole('button', { name: 'Review earlier assumption' })
    await control.click()
    const modal = page.getByRole('dialog', {
      name: latest ? 'Plan and outcome' : 'Earlier assumption',
    })
    await expect(modal.getByText('What the team delivered')).toHaveCount(latest ? 1 : 0)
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
  await expect(page.locator('.chat')).toContainText('Changed ' + d.planOutcome!.paths.join(', '))
  const other = await browser.newPage()
  await login(other, 1)
  await other.goto('/#mission/' + id)
  await other.getByRole('button', { name: 'Review assumption and outcome' }).click()
  const note = other.getByRole('dialog', { name: 'Plan and outcome' })
  await expect(note).toContainText(current.assumption!.premise)
  await expect(note.getByRole('button', { name: 'Inspect inputs' })).toHaveCount(0)
  expect((await other.request.get('/v1/attempts/' + current.attempt + '/inputs')).status()).toBe(
    403,
  )
  await other.close()
})

test('review only matching observations and limit receipt inspection to a reviewer', async ({
  page,
}) => {
  await login(page, 0)
  await page.getByRole('button', { name: 'Make onboarding better' }).click()
  await page.getByRole('button', { name: 'Start mission' }).click()
  await expect(page.getByText('Practice run complete')).toBeVisible({ timeout: 15000 })
  const id = page.url().split('#mission/')[1]
  const url = '/v1/missions/' + id
  const d: Detail = await (await page.request.get(url)).json()
  const current = d.workingAssumption!
  const basis = {
    ...d.artifacts[0],
    id: 'artifact_citation',
    mission: id,
    revision: current.revision,
    kind: 'baseline',
    body: 'Reached the verified workspace on six direct invitations.',
    title: 'Measured baseline · invitation journey',
    baseline: undefined,
  }
  // A stale delivery in a mixed response must not be attributed to this plan.
  d.planOutcome!.patch = 'unselected'
  let mode = 'ok'
  current.evidence = [basis.id]
  current.observationNote = 'The route checks do not measure changes in activation.'
  await page.route('**' + url, async (r) => r.fulfill({ json: d }))
  await page.route('**' + url + '/artifacts/' + basis.id, async (r) => {
    if (mode === 'held') return r.fulfill({ status: 404, json: { error: 'No longer available' } })
    const update =
      mode === 'wrong'
        ? { revision: current.revision + 1 }
        : mode === 'untrusted'
          ? { kind: 'finding' }
          : {}
    return r.fulfill({ json: { ...basis, ...update } })
  })
  const inputs = '/v1/attempts/' + current.attempt + '/inputs'
  await page.route('**' + inputs, async (r) => {
    const v = await (await r.fetch()).json()
    return r.fulfill({
      json: {
        ...v,
        request: {
          bytes: 12000,
          digest: 'a'.repeat(64),
          forum: [],
          observations: [{ artifact: basis.id, digest: 'b'.repeat(64), bytes: 81 }],
        },
      },
    })
  })
  await page.setViewportSize({ width: 375, height: 812 })
  await page.reload()
  await page.getByRole('button', { name: 'Review working assumption' }).click()
  const modal = page.getByRole('dialog', { name: 'Working assumption' })
  await expect(modal.getByText('What the team delivered')).toHaveCount(0)
  await expect(modal).toContainText(current.observationNote)
  const open = modal.getByRole('button', { name: 'Compare 1 observation' })
  await expect(modal).not.toContainText(basis.body)
  await open.click()
  await expect(modal).toContainText(basis.body)
  expect(await modal.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThan(2)
  await modal.getByRole('button', { name: 'Inspect inputs' }).click()
  const audit = page.getByRole('dialog', { name: 'Attempt inputs' })
  await expect(audit).toContainText('Complete local observations')
  await expect(audit).toContainText('81 bytes')
  await audit.getByLabel('Close dialog').click()
  for (mode of ['wrong', 'untrusted', 'held']) {
    await modal.getByRole('button', { name: 'Hide 1 observation' }).click()
    await open.click()
    await expect(modal).toContainText('This observation is unavailable.')
    await expect(modal).not.toContainText(basis.body)
  }
})
