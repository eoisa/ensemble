// Both records come from the same real local repair and checker service.
import { chromium, expect } from '@playwright/test'
import { join } from 'node:path'
import { readFileSync } from 'node:fs'

const [origin, output] = process.argv.slice(2)
expect(origin).toMatch(/^http:\/\/127\.0\.0\.1:[0-9]+$/)
const receipt = (x) => JSON.parse(readFileSync(join(output, x + '.json'), 'utf8'))
const { mission, fleet, patchSHA256 } = receipt('accepted')
const previous = receipt('rejected').fleet
const joint = fleet.profile.helperCount === 1
const paths = joint
  ? ['examples/intake/destination.js', 'examples/intake/invitation.js']
  : ['examples/intake/setup.js']
const testedFunction = joint ? 'destination' : 'setupStatus'
const [baseline, total] = joint ? [23, 48] : [46, 54]
const browser = await chromium.launch()
try {
  const page = await browser.newPage({ viewport: { width: 1440, height: 1000 } })
  const errors = []
  page.setDefaultTimeout(15000)
  page.on('pageerror', (err) => errors.push(String(err)))
  await page.goto(origin)
  await page.getByLabel('Demo identity').selectOption('0')
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
  const state = await (await page.request.get(origin + '/v1/overview')).json()
  expect(state.tenant).toMatch(/^pilot-/)
  expect(state.actor.role).toBe('admin')
  expect(state.deliveryChecks).toBeTruthy()
  const children = state.missions.filter((m) => m.verifies?.mission === mission)
  expect(children).toHaveLength(2)
  expect(state.sources.some((s) => children.some((m) => m.snapshot === s.id))).toBeFalsy()
  const detail = await (await page.request.get(origin + '/v1/missions/' + mission)).json()
  const plan = detail.workingAssumption
  expect(plan?.assumption?.premise).toBeTruthy()
  expect(detail.planOutcome).toEqual({
    testedFunction,
    mission,
    revision: fleet.delivery.revision,
    assumption: plan.id,
    patch: fleet.delivery.candidate,
    verdict: fleet.delivery.verdict,
    paths,
    scores: { baseline, candidate: total, total },
  })
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: width === 1440 ? 1000 : 844 })
    await page.goto(origin + '/#mission/' + mission)
    const evidence = async (label) => {
      await page.locator('.tabs button').filter({ hasText: 'Evidence' }).click()
      const panel = page.getByRole('region', { name: label })
      await expect(panel).toBeVisible()
      return panel
    }
    const linkName = (run) => 'Open evaluation ' + run.profile.digest.slice(0, 10)
    const review = page.getByRole('button', { name: 'Review assumption and outcome' })
    await expect(review).toContainText(baseline + ' → ' + total + ' of ' + total + ' checks')
    await review.click()
    const comparison = page.getByRole('dialog', { name: 'Plan and outcome' })
    await expect(comparison).toContainText(plan.assumption.premise)
    await expect(comparison).toContainText('Changed ' + paths.join(', '))
    await expect(comparison).toContainText('Tested ' + testedFunction)
    await expect(comparison).toContainText(
      'Passing checks went from ' + baseline + ' to ' + total + ' out of ' + total + '.',
    )
    expect(await comparison.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThan(2)
    await page.evaluate(() => document.fonts.ready)
    await page.screenshot({ path: join(output, 'plan-' + width + '.png'), animations: 'disabled' })
    await comparison.getByRole('button', { name: 'Review evidence' }).click()
    await expect(comparison).toHaveCount(0)
    const panel = page.getByRole('region', { name: 'Additional evaluations' })
    await expect(panel).toBeVisible()
    const rows = panel.locator('.childCheck')
    await expect(rows).toHaveCount(2)
    await expect(panel).toContainText('same patch with different test packages')
    await expect(rows.first()).toContainText('288 of 288 passed')
    await expect(rows.last()).toContainText('1 mismatch')
    await expect(rows.last()).toContainText('287 of 288 passed')
    await page.evaluate(() => document.fonts.ready)
    await panel.evaluate((el) => el.scrollIntoView({ block: 'center', behavior: 'instant' }))
    await page.screenshot({ path: join(output, 'both-' + width + '.png'), animations: 'disabled' })
    for (const [index, run] of [fleet, previous].entries()) {
      const row = rows.nth(index)
      await row.getByText('Compare inputs').click()
      await expect(row).toContainText(run.profile.program)
      await expect(row).toContainText(run.delivery.template)
      await expect(row).toContainText(run.profile.digest)
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
        width,
      )
      await row.getByText('Compare inputs').click()
    }
    await panel.getByRole('link', { name: linkName(previous) }).click()
    await expect(page).toHaveURL(origin + '/#mission/' + previous.mission)
    const rejected = await evidence('Protected evaluation')
    await expect(rejected).toContainText('287 of 288')
    if (joint) await expect(rejected).toContainText('1 helper file')
    await rejected.getByText('Registered inputs and checker').click()
    await expect(rejected).toContainText(patchSHA256)
    await expect(rejected).toContainText(fleet.delivery.pin)
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    )
    await rejected.getByRole('link', { name: /Original change/ }).click()
    await expect(page).toHaveURL(origin + '/#mission/' + mission)
    const again = await evidence('Additional evaluations')
    await again.getByRole('link', { name: linkName(fleet) }).click()
    await expect(page).toHaveURL(origin + '/#mission/' + fleet.mission)
    const ok = await evidence('Protected evaluation')
    await expect(ok).toContainText('288 of 288')
    await expect(ok.getByText('Jobs with mismatches')).toHaveCount(0)
  }
  expect(errors).toEqual([])
  console.log(
    'Both evaluations linked from the original mission, selected files and verdict verified at two widths.',
  )
} finally {
  await browser.close()
}
