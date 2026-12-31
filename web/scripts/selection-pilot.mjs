// Real browser against a new, loopback-only demo. No browser input or model mocks.
import { chromium, expect } from '@playwright/test'
import { join } from 'node:path'
import { writeFileSync } from 'node:fs'

const [origin, output] = process.argv.slice(2)
expect(origin).toMatch(/^http:\/\/127\.0\.0\.1:[0-9]+$/)
const browser = await chromium.launch()
try {
  const page = await browser.newPage({ viewport: { width: 1440, height: 1000 } })
  page.setDefaultTimeout(25000)
  const read = async (pathname) => {
    const r = await page.request.get(origin + '/v1/' + pathname)
    expect(r.status()).toBe(200)
    return r.json()
  }
  const errors = []
  page.on('pageerror', (err) => errors.push(String(err)))
  await page.goto(origin)
  await page.getByLabel('Demo identity').selectOption('0')
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
  const o = await read('overview')
  expect(o.tenant).toMatch(/^pilot-/)
  expect(o.actor.role).toBe('admin')
  expect(o.demo && o.device && o.evaluator).toBeTruthy()
  await page.getByRole('link', { name: 'Workspace', exact: true }).click()
  const registered = []
  for (const name of ['seats', 'waitlist']) {
    await page.getByLabel('Choose corpus').setInputFiles(join(output, name + '.ndjson'))
    const [r] = await Promise.all([
      page.waitForResponse((x) => x.request().method() === 'POST' && x.url().endsWith('/corpora')),
      page.getByRole('button', { name: 'Register corpus' }).click(),
    ])
    expect(r.status()).toBe(200)
    const items = (await read('overview')).sources.filter(
      (s) =>
        s.corpus && s.name === (name === 'seats' ? 'Seat availability' : 'Invitation waitlist'),
    )
    expect(items).toHaveLength(1)
    const v = items[0]
    registered.push(v)
    await expect(page.locator('.memberLine').filter({ hasText: v.id })).toBeVisible()
  }
  const shot = async (label) => {
    for (const width of [1440, 390]) {
      await page.setViewportSize({ width, height: width === 1440 ? 1000 : 844 })
      await page.evaluate(() => document.fonts.ready)
      if (label === 'offers') {
        await page.locator('.evaluationMenu').evaluate((menu) => {
          menu.scrollIntoView({ block: 'start', behavior: 'instant' })
        })
      }
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
        width,
      )
      await page.screenshot({
        path: join(output, label + '-' + width + '.png'),
        fullPage: true,
        animations: 'disabled',
      })
    }
  }
  const tasks = [
    [
      'Check who should get the next invitation when two people have the same waitlist priority.',
      true,
    ],
    ['Forecast the price of electricity next year.', false],
  ]
  const missions = []
  for (const [text, run] of tasks) {
    await page.goto(origin + '/#home')
    const goal = page.getByLabel('Mission goal')
    await goal.fill(text)
    await page.getByRole('button', { name: 'Practice run', exact: true }).click()
    await page.getByLabel('Product source').selectOption({ label: 'Let the lead choose a check' })
    const list = page.getByRole('region', { name: 'Offer checks to the lead' })
    for (const name of ['Seat availability', 'Invitation waitlist']) {
      await list.getByRole('checkbox', { name: new RegExp(name) }).check()
    }
    await list
      .getByLabel('Describe Seat availability')
      .fill('Count pending invitations against the plan limit.')
    await list
      .getByLabel('Describe Invitation waitlist')
      .fill('Use time waiting to break ties within each priority tier.')
    await expect(list.getByRole('checkbox', { name: /Option 1 · Seat availability/ })).toBeChecked()
    await expect(
      list.getByRole('checkbox', { name: /Option 2 · Invitation waitlist/ }),
    ).toBeChecked()
    await list.getByLabel('Measure activity over a fixed window').check()
    await list.getByLabel('Start after (s)').fill('0')
    await list.getByLabel('Duration (s)').fill('60')
    await list.getByRole('checkbox', { name: /I authorize/ }).check()
    if (run) await shot('offers')
    const [r] = await Promise.all([
      page.waitForResponse((x) => x.request().method() === 'POST' && x.url().endsWith('/missions')),
      page.getByRole('button', { name: 'Start mission' }).click(),
    ])
    expect(r.status()).toBe(200)
    await page.waitForURL(/#mission\/mission_[a-z0-9]+$/)
    const id = page.url().split('/').at(-1)
    const receipt = page.getByRole('region', { name: 'Lead selection' })
    await expect(receipt).toContainText(
      run ? 'Selected Invitation waitlist' : 'No check selected',
      { timeout: 120000 },
    )
    const detail = () => read('missions/' + id)
    await expect
      .poll(async () => (await detail()).mission.state, {
        timeout: 150000,
        intervals: [300, 500, 1000],
      })
      .toBe(run ? 'delivered' : 'blocked')
    if (run) await expect(page.getByText('Evaluation complete', { exact: true })).toBeVisible()
    else await expect(page.getByRole('button', { name: 'Resume' })).toHaveCount(0)
    if (run) {
      await expect(receipt.getByText('Both readings chose the same check.')).toBeVisible()
      await expect(receipt.getByText('Approved rule')).toBeVisible()
    }
    await receipt.getByText('Review 2 approved checks').click()
    await expect(receipt.getByText(/time waiting to break ties/).last()).toBeVisible()
    const d = await detail()
    expect(d.mission.evaluationChoice.options.map((v) => v.profile.digest)).toEqual(
      registered.map((v) => v.corpus.digest),
    )
    const plans = d.mission.evaluationChoice.plans
    expect(plans).toHaveLength(2)
    expect(plans[0].id).not.toEqual(plans[1].id)
    for (const plan of plans)
      await expect(receipt.getByText(plan.id, { exact: true })).toBeVisible()
    await expect(receipt).toContainText('Window fixed at launch')
    if (run) expect(d.mission.measurement.id).toBe(plans[1].id)
    else expect(d.mission.measurement).toBeUndefined()
    await shot(run ? 'delivery' : 'decline')
    missions.push(id)
  }
  expect(errors).toEqual([])
  writeFileSync(join(output, 'browser.json'), JSON.stringify(missions))
} finally {
  await browser.close()
}
