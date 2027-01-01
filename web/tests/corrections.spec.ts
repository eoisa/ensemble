import { test, expect } from '@playwright/test'
import type { Detail, Overview } from '../src/api'

// Use local fixtures only. Hosted sign-in and the broker have separate
// database and transport tests, including delivery after two CI failures.
test('follow-up commits require explicit consent and retain earlier evidence', async ({ page }) => {
  await page.route('**/v1/overview', async (r) => {
    const response = await r.fetch()
    if (!response.ok()) {
      await r.fulfill({ response })
      return
    }
    const o: Overview = await response.json()
    o.routes = { lead: 'openai/test', builder: 'anthropic/test' }
    o.publishing = true
    o.verifiable = [o.sources[0].id]
    o.destination = {
      snapshot: o.sources[0].id,
      repository: 'fiction/product',
      issue: 7,
      base: 'main',
      repairLimit: 2,
    }
    await r.fulfill({ json: o })
  })
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption('3')
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
  await page.getByLabel('Mission goal').fill('Restore the invitation')
  await page.getByRole('button', { name: 'Practice run', exact: true }).click()
  await page.getByRole('combobox', { name: 'Execution' }).selectOption('connected')
  const allow = page.getByLabel('Open a pull request against fiction/product')
  const limit = page.getByLabel('Follow-up commits')
  await expect(limit).toHaveCount(0)
  await allow.check()
  await expect(limit).toHaveValue('0')
  await limit.selectOption('2')
  await allow.uncheck()
  await allow.check()
  await expect(limit).toHaveValue('0')
  await limit.selectOption('1')
  await page.getByLabel('Mission goal').fill('Keep invitation preferences')
  await expect(allow).not.toBeChecked()
  await allow.check()
  await expect(limit).toHaveValue('0')
  await limit.selectOption('2')
  for (const bad of ['0', '0.0000009', '123456789']) {
    await page.getByLabel('Limit in USD').fill(bad)
    await expect(page.getByRole('button', { name: 'Start mission' })).toBeDisabled()
    await expect(page.getByRole('alert')).toContainText('positive limit')
  }
  await page.getByLabel('Limit in USD').fill('4')
  await expect(allow).not.toBeChecked()
  await allow.check()
  await limit.selectOption('2')
  await page.setViewportSize({ width: 375, height: 812 })
  await expect(limit).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
  await page.getByRole('button', { name: 'Connected run' }).click()
  const summary = page.getByRole('region', { name: 'Mission settings' })
  await expect(summary).toContainText('External providers · Limit $4.00')
  await expect(summary).toContainText(
    'Open a pull request in fiction/product against main and update #7',
  )
  await expect(summary).toContainText('CI correction limit 2')
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
  const submitted: object[] = []
  await page.route('**/v1/workspaces/product/missions', async (r) => {
    submitted.push(r.request().postDataJSON())
    await r.fulfill({ status: 403, json: { error: 'No external writes in the demo' } })
  })
  await page.getByRole('button', { name: 'Start mission' }).click()
  await expect(page.getByRole('alert')).toContainText('No external writes')
  expect(submitted).toEqual([
    expect.objectContaining({ publish: true, repairLimit: 2, budget: 4000000, mode: 'connected' }),
  ])
  const created = await page.request.post('/v1/workspaces/product/missions', {
    data: { goal: 'Make onboarding better.' },
    headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: new URL(page.url()).origin },
  })
  expect(created.status()).toBe(200)
  const id = (await created.json()).id
  const url = '/v1/missions/' + id
  const detail = async () => (await (await page.request.get(url)).json()) as Detail
  await expect
    .poll(async () => (await detail()).mission.state, { timeout: 15000 })
    .toBe('delivered')
  const d = await detail()
  const patch = d.artifacts.find((a) => a.id === d.mission.candidate)!
  const verdict = d.artifacts.find((a) => a.verifies === patch.id)!
  const head = '0123456789'.repeat(4)
  const prior = {
    ...patch,
    id: 'artifact_prior',
    title: 'Prior invitation policy',
    hash: 'a'.repeat(64),
  }
  const check = {
    ...verdict,
    id: 'artifact_prior_check',
    title: 'Earlier verification',
    verifies: prior.id,
    hash: prior.hash,
  }
  d.artifacts.unshift(prior, check)
  const link = 'https://github.com/fiction/product/pull/9'
  const earlier = d.effects.map((e) => ({ ...e, artifact: prior.id, verdict: check.id, head }))
  earlier[0].holdout = {
    attempt: 'old',
    checked: 'b'.repeat(64),
    passed: true,
    at: d.mission.created,
  }
  earlier[1].reference = link
  earlier[2] = {
    ...earlier[2],
    state: 'failed',
    reference: link + '/checks',
    failedChecks: [{ name: 'Preserve invitation preferences', app: 53, run: 101 }],
  }
  d.mission = {
    ...d.mission,
    publish: true,
    mode: 'connected',
    repairLimit: 2,
    requireHoldout: true,
    requireEachFile: true,
    repairs: [{ at: d.mission.created, branch: earlier[0], pull: earlier[1], check: earlier[2] }],
  }
  d.effects = d.effects.map((e) => ({ ...e, round: 1, detail: 'Verified', reference: link }))
  d.effects[0].holdout = {
    attempt: 'fresh',
    checked: 'c'.repeat(64),
    passed: true,
    at: d.mission.created,
  }
  await page.route('**' + url, (r) => r.fulfill({ json: d }))
  await page.goto('/#mission/' + id)
  await page.locator('.tabs button').filter({ hasText: 'Evidence' }).click()
  const history = page.getByRole('region', { name: 'CI corrections' })
  const owner = page.getByRole('region', { name: 'Extra owner checks' })
  await expect(owner).toContainText('Passed before publication')
  await expect(owner).toContainText('Each changed file must make a difference')
  await expect(owner).toContainText('cccccccccccc')
  await expect(owner).not.toContainText('bbbbbbbbbbbb')
  await expect(history).toContainText('1 of 2 started')
  await expect(history).toContainText('Preserve invitation preferences failed on 0123456789')
  await expect(history.getByRole('link')).toHaveAttribute('href', link + '/checks')
  await history.getByRole('button', { name: 'Review prior evidence' }).click()
  await expect(history).toContainText('App 53 · Run 101')
  await expect(history).toContainText('Prior invitation policy')
  await expect(history).toContainText('Earlier verification')
  await expect(history).toContainText('Owner checks passed on the earlier patch')
  expect(await history.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThan(2)
  await history.getByRole('button', { name: 'Hide prior evidence' }).click()
  await expect(history).not.toContainText('Prior invitation policy')
  // An owner refusal cannot be retried as a publication. Keep the prior
  // checked version available while hiding the ordinary Resume button.
  d.mission.state = 'partial'
  d.mission.result = 'Owner checks rejected this change before GitHub contact.'
  d.effects = d.effects.map((step, i) => ({
    ...step,
    state: i === 0 ? 'failed' : 'pending',
    detail: '',
    head: undefined,
    reference: undefined,
    holdout:
      i === 0
        ? { attempt: 'refused', checked: 'e'.repeat(64), at: d.mission.created, passed: false }
        : undefined,
  }))
  await page.reload()
  await page.locator('.tabs button').filter({ hasText: 'Evidence' }).click()
  await expect(owner).toContainText('Rejected before GitHub contact')
  await expect(page.getByRole('button', { name: 'Resume', exact: true })).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Stop', exact: true })).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
})
