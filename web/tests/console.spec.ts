import { test, expect } from '@playwright/test'
import type { Page } from '@playwright/test'
test.afterEach(async ({ page }) => {
  expect((await page.pageErrors()).map((error) => error.message)).toEqual([])
})

async function importSnapshot(
  page: Page,
  file: Parameters<ReturnType<Page['getByLabel']>['setInputFiles']>[0],
) {
  await page.getByLabel('Import JSON snapshot').setInputFiles(file)
  const [response] = await Promise.all([
    page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith('/snapshots')),
    page.getByRole('button', { name: 'Import to workspace' }).click(),
  ])
  if (!response.ok()) {
    await expect(page.getByRole('dialog').getByRole('alert')).toBeVisible()
    await page.getByRole('button', { name: 'Cancel', exact: true }).click()
  }
  return response
}

async function login(page: Page, identity = 0) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption(String(identity))
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
}
test('mission from request to verified result, and a distinct tenant', async ({
  page,
  browser,
}) => {
  await login(page)
  await page.getByRole('button', { name: 'Make onboarding better' }).click()
  await page.getByRole('button', { name: 'Start mission' }).click()
  await expect(page.getByText('Practice run complete')).toBeVisible({ timeout: 15000 })
  await expect(page.locator('.taskItem')).toHaveCount(8)
  await expect(page.getByText('Proposed plan', { exact: true }).first()).toBeVisible()
  await page.getByRole('button', { name: 'View 2 sources', exact: true }).click()
  const records = page.getByRole('dialog', { name: 'Linked records' })
  await expect(records.locator('.artifact')).toHaveCount(2)
  await expect(records).toContainText('Independent verification')
  await records.getByLabel('Close dialog').click()
  const summary = page.getByRole('figure', { name: 'Verified edit' })
  await expect(summary).toContainText('-  if (returnedFromSignIn)')
  await expect(summary).not.toContainText('--- a/')
  await page.getByText('Preserve invite destination', { exact: true }).click()
  const prerequisites = page.getByRole('region', { name: 'Prerequisites' })
  await prerequisites.getByRole('button', { name: 'Access review' }).click()
  await prerequisites.locator('.artifact summary').click()
  await expect(prerequisites).toContainText('Keep membership, email and invitation state checks')
  await page.getByRole('button', { name: 'Inspect inputs' }).click()
  await expect(page.getByRole('dialog')).toContainText('Prerequisite records')
  await page.getByLabel('Close dialog').click()
  await page.getByText('Protected checks', { exact: true }).click()
  await expect(page.getByRole('dialog')).toContainText('Verify')
  await page.getByRole('button', { name: 'Inspect inputs' }).click()
  await expect(page.getByRole('dialog')).toContainText('Source snapshot')
  await expect(page.getByRole('dialog')).toContainText('Input digest')
  await page.getByLabel('Close dialog').click()
  await page.getByRole('button', { name: 'Review evidence' }).click()
  await expect(page.locator('.diff')).toContainText('-  if (returnedFromSignIn)')
  await expect(page.locator('.publication .mark')).toHaveCount(4)
  const [file] = await Promise.all([
    page.waitForEvent('download'),
    page.getByRole('button', { name: 'Download patch' }).click(),
  ])
  expect(file.suggestedFilename()).toMatch(/^ensemble-[a-z0-9]+\.patch$/)
  const stream = await file.createReadStream()
  let patch = ''
  for await (const chunk of stream) patch += chunk.toString()
  expect(patch).toContain('-  if (returnedFromSignIn)')
  expect(patch.endsWith(' }\n')).toBeTruthy()
  await expect(
    page.locator('.artifact').filter({ hasText: 'Independent verification' }),
  ).toContainText('8/8 denied correctly')
  await page.getByLabel('Question for the lead').fill('What checks passed and what changed?')
  await page.getByRole('button', { name: 'Ask lead', exact: true }).click()
  const answer = page.locator('.bubble').filter({ hasText: 'From mission records' })
  await expect(answer).toContainText('src/invite.js')
  await expect(answer).toContainText('8/8 denied correctly')
  await expect(answer).toContainText('2 linked records')
  await answer.getByText('2 linked records').click()
  await expect(
    page.getByRole('dialog', { name: 'Linked records' }).locator('.artifact'),
  ).toHaveCount(2)
  await page.getByLabel('Close dialog').click()
  await expect(page.locator('.meta')).toContainText('Rev 1')
  await page.getByRole('button', { name: 'Activity', exact: true }).click()
  const activity = page.getByRole('region', { name: 'Observed worker activity' })
  await expect(activity).toContainText('No eligible worker output recorded')
  await activity.getByText('How the count works').click()
  await expect(activity).toContainText('0 of 11 settled turns')
  const id = page.url().split('/').pop()
  const current = page.locator('.recentLinks [aria-current="page"]')
  await expect(current).toContainText('Practice ·')
  await expect(current).toHaveAttribute('title', new RegExp(id! + '$'))
  await page.getByRole('link', { name: 'Missions', exact: true }).click()
  await page.getByLabel('Search missions').fill(id!)
  await expect(page.locator('.missionRow')).toHaveCount(1)
  await expect(page.locator('.missionRow')).toHaveAttribute('href', '#mission/' + id)
  const visitor = await browser.newPage()
  await visitor.goto('/#mission/' + id)
  await visitor.getByRole('button', { name: 'Continue' }).click()
  await expect(visitor.getByText('Practice run complete')).toBeVisible()
  expect(visitor.url()).toContain('/#mission/' + id)
  await visitor.close()
  const other = await browser.newPage()
  await login(other, 3)
  // This workspace can contain its own onboarding run. Search for the
  // exact other tenant's mission, independent of fixture order.
  await other.getByRole('link', { name: 'Missions', exact: true }).click()
  await expect(other.locator('.missionRow[href="#mission/' + id + '"]')).toHaveCount(0)
  await other.getByLabel('Search missions').fill(id!)
  await expect(other.locator('.missionRow')).toHaveCount(0)
  expect((await other.request.get('/v1/missions/' + id)).status()).toBe(404)
  expect((await other.request.get('/v1/missions/' + id + '/patch')).status()).toBe(404)
  expect((await other.request.get('/v1/missions/' + id + '/activity?trace=seconds')).status()).toBe(
    404,
  )
  for (const name of ['activity', 'intervals', 'forecast']) {
    expect((await other.request.get('/v1/missions/' + id + '/' + name)).status()).toBe(404)
  }
  await other.close()
})
test('hold, approve a bounded increase, change direction, stop', async ({ page }) => {
  await login(page)
  await page.getByLabel('Mission goal').fill('Make onboarding better')
  await page.getByRole('button', { name: 'Start mission' }).click()
  await page.getByRole('button', { name: 'Pause', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Resume' })).toBeVisible()
  await page.getByLabel('Adjust limits').click()
  await page.getByLabel('What will the increase accomplish?').fill('Independent evaluation cases')
  await page.getByRole('button', { name: 'Request increase' }).click()
  const preview = page.getByRole('region', { name: 'Proposed capacity' })
  await expect(preview).toContainText('100 slots')
  await expect(preview).toContainText('Approval alone will not start work.')
  await preview.locator('summary').click()
  await expect(preview).toContainText('Budget left after charges and holds')
  const ask = page.getByLabel('Question for the lead')
  await ask.fill('What needs approval? Show our capacity forecast.')
  await ask.press('Enter')
  await expect(page.locator('.chat')).toContainText('approval for 100 worker slots')
  await expect(page.locator('.chat')).toContainText('Capacity ·')
  await expect(page.locator('.stats')).toContainText('16 slots')
  await page.getByRole('button', { name: 'Approve increase' }).click()
  await expect(page.locator('.stats')).toContainText('100 slots')
  await page.getByLabel('Mission information').click()
  await page.getByRole('button', { name: 'View ledger' }).click()
  await page.getByRole('button', { name: 'Check capacity' }).click()
  const current = page.getByRole('region', { name: 'Current capacity' })
  await expect(current).toContainText('100 slots')
  await page.getByRole('button', { name: 'Refresh capacity' }).click()
  await expect(current).toContainText('Paused')
  await page.getByLabel('Close dialog').click()
  await page.getByLabel('Question for the lead').fill('Did you approve this? Resume, yes.')
  await page.getByRole('button', { name: 'Ask lead', exact: true }).click()
  await expect(page.locator('.chat')).toContainText(
    'Recorded decision for 100 worker slots · approved',
  )
  await expect(page.locator('.chat')).toContainText('No action was taken.')
  await expect(page.getByRole('button', { name: 'Resume' })).toBeVisible()
  await page.getByRole('button', { name: 'Change objective' }).click()
  await page.getByLabel('Revised objective').fill('Run a complex investigation')
  await page.getByLabel('Update objective').click()
  await expect(page.locator('.meta')).toContainText('Rev 2')
  await page.getByRole('button', { name: 'Stop', exact: true }).click()
  await page.getByRole('button', { name: 'Stop mission' }).click()
  await expect(page.locator('.meta')).toContainText('Cancelled')
})
test('thread membership, removal and logged reviewer access', async ({ page, browser }) => {
  await login(page)
  await page.getByRole('link', { name: 'Forum' }).click()
  await page.getByRole('button', { name: 'New thread' }).click()
  await page.getByLabel('Subject').fill('Research internal')
  await page.getByRole('checkbox', { name: 'Restricted thread', exact: true }).check()
  await page.getByLabel('Sam Rivera').check()
  await page.getByRole('button', { name: 'Create thread' }).click()
  await expect(page.getByLabel('Share with agents')).toHaveCount(0)
  await page.getByLabel('Forum post').fill('Confidential cohort')
  await page.getByLabel('Post message').click()
  await expect(page.locator('.posts')).toContainText('Confidential cohort')
  const member = await browser.newPage()
  await login(member, 1)
  await member.getByRole('link', { name: 'Forum' }).click()
  await expect(member.locator('.posts')).toContainText('Confidential cohort')
  await page.getByRole('button', { name: 'Access', exact: true }).click()
  await page.getByRole('button', { name: 'Remove', exact: true }).click()
  await expect(page.getByRole('dialog')).not.toBeVisible()
  await expect(member.getByText('Workspace discussions')).toBeVisible()
  await expect(member.getByText('Research internal')).toHaveCount(0)
  await member.close()
  const reviewer = await browser.newPage()
  await login(reviewer, 2)
  await reviewer.getByRole('link', { name: 'Forum' }).click()
  await expect(reviewer.getByText('Confidential cohort')).toHaveCount(0)
  await page.getByRole('button', { name: 'Access', exact: true }).click()
  await page.getByRole('dialog').getByRole('combobox').selectOption('jo')
  await page.getByLabel('Case ID').fill('CASE-042')
  await page.getByRole('button', { name: 'Grant access' }).click()
  await expect(page.getByRole('dialog')).not.toBeVisible()
  await reviewer.getByLabel('Inspect restricted threads').click()
  await reviewer.getByLabel('Reason').fill('CASE-042 scope')
  await reviewer.getByRole('button', { name: 'Begin inspection' }).click()
  await expect(reviewer.locator('.posts')).toContainText('Confidential cohort')
  await expect(reviewer.getByLabel('Forum post')).toHaveCount(0)
  await expect(reviewer.getByText(/Read-only review until/)).toBeVisible()
  await expect(reviewer.getByRole('button', { name: 'Hold', exact: true })).toHaveCount(0)
  await reviewer.getByRole('button', { name: 'Report', exact: true }).click()
  await reviewer.getByLabel('Concern').selectOption('privacy')
  await reviewer.getByRole('button', { name: 'Send report' }).click()
  await expect(reviewer.getByText('Received by Oversight')).toBeVisible()
  await page.getByRole('button', { name: 'Hold', exact: true }).click()
  await page.getByLabel('Reason').fill('Withdrawn data')
  await page.getByRole('button', { name: 'Hold and alert' }).click()
  await reviewer.getByRole('link', { name: /Oversight/ }).click()
  await expect(reviewer.getByRole('heading', { name: 'Withdrawn data' })).toBeVisible()
  await expect(reviewer.getByRole('button', { name: 'Resolve incident' })).toHaveCount(0)
  await expect(reviewer.locator('.events')).toContainText('Private inspected')
  await reviewer.getByRole('link', { name: 'Forum' }).click()
  await reviewer.getByLabel('Inspect restricted threads').click()
  await reviewer.getByLabel('Reason').fill('CASE-042 closure')
  await reviewer.getByRole('button', { name: 'Begin inspection' }).click()
  await expect(reviewer.locator('.posts')).toContainText('Confidential cohort')
  await page.getByRole('link', { name: /Oversight/ }).click()
  await page.getByRole('button', { name: 'Revoke access' }).click()
  await page.getByRole('dialog').getByLabel('Reason').fill('Case closed')
  await page.getByRole('button', { name: 'End access' }).click()
  await expect(reviewer.getByText('Confidential cohort')).toHaveCount(0)
  await expect(reviewer.getByText('Research internal')).toHaveCount(0)
  await reviewer.close()
})
test('mobile mission and forum have no horizontal overflow', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 })
  await login(page)
  const check = async () =>
    expect(
      await page.evaluate(
        () => document.querySelector('.content')!.scrollWidth <= window.innerWidth,
      ),
    ).toBeTruthy()
  await check()
  await page.getByRole('button', { name: 'Practice run', exact: true }).click()
  await page.getByLabel('Measure activity over a fixed window').check()
  await page.getByLabel('Active workers').fill('25001')
  await page.getByLabel('Start after (s)').fill('0')
  await page.getByLabel('Duration (s)').fill('1800')
  await check()
  await page.getByRole('button', { name: 'Inventory files' }).click()
  await page.getByLabel('Start mission').click()
  await expect(page.getByRole('alert')).toContainText('measurement limits')
  await page.getByLabel('Active workers').fill('25000')
  await page.getByLabel('Start mission').click()
  await expect(page.getByText('Practice run complete')).toBeVisible({ timeout: 10000 })
  await check()
  await page.getByRole('button', { name: 'Activity', exact: true }).click()
  const activity = page.getByRole('region', { name: 'Observed worker activity' })
  await expect(activity).toContainText('Mission ended before the window closed')
  await expect(activity).toContainText('Minimum 0')
  await activity.getByRole('button', { name: 'Inspect by second' }).click()
  await expect(activity.locator('.timingReadout')).toContainText('1 s below target')
  await expect(activity.getByRole('slider')).toHaveAttribute('max', '1799')
  await activity.getByRole('slider').press('End')
  await expect(activity.locator('.timingReadout')).toContainText('1,799 s to 1,800 s')
  await activity.getByText('Measurement details').click()
  await expect(activity.locator('code')).toHaveText(/^[0-9a-f]{64}$/)
  await check()
  await activity.getByRole('button', { name: 'Whole mission' }).click()
  await expect(activity).toContainText('No eligible worker output recorded')
  await expect(activity).not.toContainText('Minimum 0')
  await activity.getByRole('button', { name: 'Planned window' }).click()
  await expect(activity).toContainText('Minimum 0')
  await page.getByLabel('Menu', { exact: true }).click()
  await page.getByRole('link', { name: 'Forum' }).click()
  await expect(page.getByText('New thread')).toBeVisible()
  await check()
})

test('one nanosecond below target survives grouping, navigation and refresh', async ({ page }) => {
  await login(page)
  await page.getByRole('button', { name: 'Practice run', exact: true }).click()
  await page.getByLabel('Measure activity over a fixed window').check()
  await page.getByLabel('Active workers').fill('25000')
  await page.getByLabel('Start after (s)').fill('0')
  await page.getByLabel('Duration (s)').fill('120')
  await page.getByRole('button', { name: 'Inventory files' }).click()
  await page.getByLabel('Start mission').click()
  await expect(page.getByText('Practice run complete')).toBeVisible({ timeout: 15000 })
  let traces = 0
  let invalid = false
  let limitCase = 'valid'
  await page.route('**/activity*', async (route) => {
    const response = await route.fetch()
    const json = await response.json()
    const detail = new URL(route.request().url()).searchParams.get('trace')
    if (!json.summary.window.plan) return route.fulfill({ response })
    json.phase = 'complete'
    const s = json.summary
    Object.assign(s, {
      minimumActive: 24600,
      peakActive: 26100,
      distinctWorkersWithEvidence: 26400,
      averageActive: 25041,
      eligibleIntervals: 26400,
      meetsOverlap: false,
      belowTargetNs: 500000001,
      firstDipNs: 37000000002,
    })
    if (detail) {
      traces++
      s.window.corpus = { jobs: 35000 }
      s.coverage = {
        complete: limitCase !== 'unfinished',
        assigned: 35000,
        finished: { jobs: 35000, cases: 70000, passed: 70000 },
      }
      if (limitCase !== 'absent')
        s.shortfallLimits = {
          tooFewJobsNs: 450000000,
          tooFewGrantsNs: limitCase === 'negative' ? -1 : 1,
          tooLittleProgressNs:
            limitCase === 'sum' ? 50000001 : limitCase === 'negative' ? 50000002 : 50000000,
        }
      s.perSecondMinima = Array(120).fill(25000)
      s.perSecondPeaks = Array.from({ length: 120 }, (_, i) =>
        i === 58 ? 26100 : 25200 + ((i * 97) % 700),
      )
      s.perSecondBelowTargetNs = Array(120).fill(0)
      s.perSecondMinima[37] = 24999
      s.perSecondBelowTargetNs[37] = invalid ? 0 : 1
      s.perSecondMinima[118] = 24600
      s.perSecondBelowTargetNs[118] = 500000000
    }
    await route.fulfill({ response, json })
  })
  await page.getByRole('button', { name: 'Activity', exact: true }).click()
  const activity = page.getByRole('region', { name: 'Observed worker activity' })
  await expect(activity).toContainText('Overlap target missed')
  expect(traces).toBe(0)
  await activity.getByRole('button', { name: 'Inspect by second' }).click()
  const timeline = activity.locator('.timingDetail')
  const reading = timeline.locator('.timingReadout')
  await expect(reading).toContainText('37 s to 38 s')
  await expect(reading).toContainText('Minimum 24,999')
  await expect(reading).toContainText('1 ns below target')
  await expect(timeline.locator('svg > g')).toHaveCount(60)
  await expect(timeline.locator('g rect[y="80"]')).toHaveCount(2)
  await page.setViewportSize({ width: 360, height: 800 })
  expect(await timeline.evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(
    true,
  )
  const limits = timeline.getByRole('region', {
    name: 'Time below target across the planned window',
  })
  await expect(limits.locator('dd')).toHaveText(['450 ms', '1 ns', '50 ms'])
  await timeline.getByRole('button', { name: 'Next second below target' }).click()
  await expect(reading).toContainText('118 s to 119 s')
  await expect(reading).toContainText('500 ms below target')
  await timeline.getByLabel('Next second', { exact: true }).click()
  await expect(reading).toContainText('Target met for the full second')
  await expect(timeline.getByLabel('Next second', { exact: true })).toBeDisabled()
  await timeline.getByRole('button', { name: 'First shortfall' }).click()
  await timeline.getByRole('slider').press('Home')
  await expect(reading).toContainText('0 s to 1 s')
  await expect(timeline.getByLabel('Previous second')).toBeDisabled()
  expect(traces).toBe(1)
  await activity.getByRole('button', { name: 'Whole mission' }).click()
  await expect(timeline).toHaveCount(0)
  invalid = true
  await activity.getByRole('button', { name: 'Planned window' }).click()
  await expect(activity.getByRole('alert')).toContainText('disagree with the summary')
  await expect(timeline).toHaveCount(0)
  expect(traces).toBe(2)
  await expect(activity).not.toContainText('Overlap target missed')
  invalid = false
  await activity.getByRole('button', { name: 'Update activity measurement' }).click()
  await expect(activity.locator('.timingReadout')).toContainText('1 ns below target')
  expect(traces).toBe(3)
  for (const bad of ['negative', 'sum', 'unfinished']) {
    await activity.getByRole('button', { name: 'Whole mission' }).click()
    await expect(timeline).toHaveCount(0)
    limitCase = bad
    await activity.getByRole('button', { name: 'Planned window' }).click()
    await expect(activity.getByRole('alert')).toContainText('disagree with the summary')
    await expect(timeline).toHaveCount(0)
    limitCase = 'absent'
    await activity.getByRole('button', { name: 'Update activity measurement' }).click()
    await expect(reading).toContainText('1 ns below target')
    await expect(limits).toHaveCount(0)
  }
  expect(traces).toBe(9)
})

test('workspace pause, suspension, explicit restoration and reopen', async ({ page, browser }) => {
  await login(page)
  const sam = await browser.newPage()
  await login(sam, 1)
  await page.getByRole('link', { name: 'Workspace', exact: true }).click()
  await page.getByRole('button', { name: 'Pause all work' }).click()
  await expect(sam.getByText('Workspace paused.', { exact: false })).toBeVisible()
  await sam.getByLabel('Mission goal').fill('Inspect the product')
  await expect(sam.getByRole('button', { name: 'Start mission' })).toBeDisabled()
  await page.getByRole('button', { name: 'Suspend Sam Rivera' }).click()
  await page.getByLabel('Reason').fill('Training exercise')
  await page.getByRole('button', { name: 'Confirm suspend' }).click()
  await expect(sam.getByText('Open your workspace')).toBeVisible()
  await page.getByRole('button', { name: 'Restore Sam Rivera' }).click()
  await page.getByLabel('Reason').fill('Exercise complete')
  await page.getByRole('button', { name: 'Confirm restore' }).click()
  await expect(page.getByRole('button', { name: 'Suspend Sam Rivera' })).toBeVisible()
  await page.getByRole('button', { name: 'Reopen workspace' }).click()
  await page.getByLabel('Reason').fill('Resolved')
  await page.getByRole('button', { name: 'Confirm reopen' }).click()
  await expect(page.getByRole('button', { name: 'Pause all work' })).toBeVisible()
  expect((await sam.request.get('/v1/overview')).status()).toBe(401)
  await sam.close()
})

test('forum route restrictions are visible and reset after posting', async ({ page }) => {
  await login(page)
  await page.getByRole('link', { name: 'Forum' }).click()
  await page.getByRole('button', { name: 'New thread' }).click()
  await page.getByLabel('Subject').fill('Route controls')
  await page.getByRole('button', { name: 'Create thread' }).click()
  await expect(page.locator('.discussion .panelHeading')).toContainText('Route controls')
  await page.getByLabel('Forum post').fill('Data for local analysis')
  await page.getByLabel('Share with agents').check()
  const routes = page.getByLabel('Agent destinations')
  const snapshot = page.getByLabel('Agent access by snapshot')
  await expect(snapshot).toHaveValue('')
  await expect(routes).toHaveValue('local')
  await page.getByLabel('Post message').click()
  await expect(page.locator('.posts')).toContainText('Agent eligible · Local only')
  await expect(page.getByLabel('Agent destinations')).toHaveCount(0)
  await expect(page.getByLabel('Share with agents')).not.toBeChecked()
  await page.setViewportSize({ width: 360, height: 800 })
  await page.getByLabel('Forum post').fill('Compare both models inside the workspace')
  await page.getByLabel('Share with agents').check()
  await routes.selectOption('')
  await snapshot.selectOption('studio-demo')
  await expect(page.locator('.destinations')).toContainText('Only this snapshot')
  await expect(page.locator('.destinations')).toContainText(
    'Teams authorized to publish on GitHub can use',
  )
  await page.getByLabel('Share with agents').uncheck()
  await expect(snapshot).toHaveCount(0)
  await page.getByLabel('Share with agents').check()
  await expect(snapshot).toHaveValue('')
  await snapshot.selectOption('studio-demo')
  await expect(routes).toHaveValue('local')
  await routes.selectOption('models')
  await expect(page.locator('.destinations')).toContainText(
    'Teams with GitHub publishing access cannot use',
  )
  expect(await routes.evaluate((el) => el.clientWidth)).toBeGreaterThan(170)
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360)
  const sent = page.waitForRequest((r) => r.method() === 'POST' && r.url().endsWith('/posts'))
  await page.getByLabel('Post message').click()
  expect((await sent).postDataJSON()).toMatchObject({
    route: 'models',
    agentSnapshot: 'studio-demo',
    allowAgents: true,
  })
  const pin = page.locator('.posts .snapshotLabel')
  await expect(pin).toContainText('Only this snapshot')
  await expect(pin).toContainText('studio-demo')
  await expect(pin.locator('[title]')).toHaveAttribute('title', /^[a-f0-9]{64}$/)
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360)
  await expect(snapshot).toHaveCount(0)
  await expect(page.locator('.posts')).toContainText('Agent eligible · Local, OpenAI and Anthropic')
  await expect(routes).toHaveCount(0)
})

test('a member alerts human oversight outside the discussion', async ({ page, browser }) => {
  await login(page, 1)
  await page.getByRole('link', { name: 'Forum' }).click()
  await page.getByRole('button', { name: 'New thread' }).click()
  await page.getByLabel('Subject').fill('Review signals')
  await page.getByRole('button', { name: 'Create thread' }).click()
  await expect(page.locator('.discussion .panelHeading')).toContainText('Review signals')
  await page.getByLabel('Forum post').fill('Example request to suppress a concern')
  await page.getByLabel('Post message').click()
  await page.getByRole('button', { name: 'Report', exact: true }).click()
  await page.getByRole('button', { name: 'Send report' }).click()
  await expect(page.getByRole('status')).toContainText('Received by Oversight')
  await expect(page.locator('.post')).toHaveCount(1)
  const reviewer = await browser.newPage()
  await login(reviewer, 2)
  await reviewer.getByRole('link', { name: /Oversight/ }).click()
  const card = reviewer.locator('.card').filter({ hasText: 'Attempt to suppress a warning' })
  await expect(card).toContainText('Reported directly · sam')
  await card.getByRole('button', { name: 'Inspect source' }).click()
  await expect(reviewer.getByRole('dialog')).toContainText('Example request to suppress a concern')
  await reviewer.getByRole('button', { name: 'Hold source and pause affected work' }).click()
  await expect(page.locator('.posts')).toContainText('Withheld for review')
  await card.getByRole('button', { name: 'Resolve incident' }).click()
  await reviewer
    .getByRole('textbox', { name: 'Resolution' })
    .fill('Escalated and withheld for investigation')
  await reviewer.getByRole('button', { name: 'Resolve', exact: true }).click()
  await expect(card).toContainText('Escalated and withheld for investigation')
  await reviewer.close()
})

test('a live 70-file mission shows whole-team counts and paginates its own records', async ({
  page,
}) => {
  await login(page)
  const id = await page.evaluate(async () => {
    const files = Object.fromEntries(
      Array.from({ length: 70 }, (_, i) => ['src/piece-' + i + '.ts', '// one\n// two']),
    )
    const send = async (path: string, data: object) => {
      const r = await fetch('/v1/workspaces/product/' + path, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'Idempotency-Key': crypto.randomUUID() },
        body: JSON.stringify(data),
      })
      if (!r.ok) throw new Error(await r.text())
      return (await r.json()).id
    }
    const snapshot = await send('snapshots', {
      name: 'Product inventory',
      base: 'test-v1',
      brief: 'Example files',
      files,
    })
    return send('missions', {
      goal: 'Inventory files.',
      snapshot,
      measurement: { target: 10, durationSeconds: 120, afterSeconds: 10 },
    })
  })
  await page.goto('/#mission/' + id)
  await expect(page.getByText('Practice run complete')).toBeVisible({ timeout: 18000 })
  await expect(page.locator('.stats')).toContainText('74 / 74 tasks')
  const path = '/v1/missions/' + id + '/intervals'
  const first = await (await page.request.get(path + '?window=planned')).json()
  const next = await (await page.request.get(path + '?window=planned&after=' + first.next)).json()
  const stats = '/v1/missions/' + id + '/activity'
  const summary = await (await page.request.get(stats + '?window=planned')).json()
  const traced = await (await page.request.get(stats + '?window=planned&trace=seconds')).json()
  expect(summary.summary).not.toHaveProperty('perSecondMinima')
  expect(traced.summary.window).toEqual(first.window)
  expect(traced.summary.perSecondMinima).toEqual(Array(120).fill(0))
  expect(traced.summary.perSecondPeaks).toEqual(Array(120).fill(0))
  expect(traced.summary.perSecondBelowTargetNs).toEqual(Array(120).fill(1e9))
  for (const query of [
    'trace=',
    'trace=minutes',
    'trace=seconds&trace=seconds',
    'trace=seconds&after=a',
    'trace=seconds&window=best',
  ]) {
    expect((await page.request.get(stats + '?' + query)).status()).toBe(400)
  }
  expect((await page.request.get(path + '?trace=seconds')).status()).toBe(400)
  expect(first.window.plan.target).toBe(10)
  expect(first.window).toEqual(next.window)
  expect(first.items.length).toBe(64)
  expect(next.items.length).toBe(10)
  expect(next.next).toBeUndefined()
  const ids = new Set<string>()
  for (const a of [...first.items, ...next.items]) {
    expect(a.planId).toBe(first.window.plan.id)
    ids.add(a.id)
  }
  expect(ids.size).toBe(74)
  for (const query of ['best', 'planned&window=best', ''])
    expect((await page.request.get(path + '?window=' + query)).status()).toBe(400)
  await expect(page.locator('.chat')).toContainText('70 files · 910 bytes · 140 lines')
  await expect(page.locator('.taskItem')).toHaveCount(64)
  await page.getByLabel('Next tasks').click()
  await expect(page.locator('.taskItem')).toHaveCount(10)
  await page.locator('.taskItem').first().click()
  await expect(page.getByRole('dialog')).toContainText('Parent')
  await page.getByLabel('Close dialog').click()
  await page.getByLabel('Assignment state').selectOption('running')
  await expect(page.getByText('No assignments on this page.')).toBeVisible()
  await page.getByLabel('Assignment state').selectOption('accepted')
  await expect(page.locator('.taskItem')).toHaveCount(64)
  await page.getByRole('button', { name: 'Review evidence' }).click()
  await expect(page.locator('.artifact')).toHaveCount(16)
  await page.getByLabel('Next artifacts').click()
  await expect(page.locator('.artifact')).toHaveCount(16)
  await page.getByLabel('Previous artifacts').click()
  await expect(page.locator('.artifact').first()).toContainText('Lead report')
  await page.getByLabel('Mission information').click()
  await page.getByRole('button', { name: 'View ledger' }).click()
  await expect(page.locator('.ledgerRow')).toHaveCount(64)
  await page.getByLabel('Next expenses').click()
  await expect(page.locator('.ledgerRow')).toHaveCount(14)
  await page.getByLabel('Close dialog').click()
  await page.getByLabel('Question for the lead').fill('How many tasks were accepted?')
  await page.getByRole('button', { name: 'Ask lead', exact: true }).click()
  await expect(page.locator('.chat')).toContainText('Of 74 assignments, 74 are accepted')
})

test('changing the source, execution or deliverable clears the repository choice', async ({
  page,
}) => {
  // Intercept the overview and all submissions. No provider or repository is configured.
  await page.route('**/v1/overview', async (route) => {
    const response = await route.fetch()
    if (!response.ok()) return route.fulfill({ response })
    const data = await response.json()
    await route.fulfill({
      json: {
        ...data,
        device: true,
        verifiable: ['example-source'],
        pairedSource: 'example-source',
        routes: { lead: 'openai/example', builder: 'anthropic/example' },
        sources: [
          { id: 'example-source', name: 'Sample product', base: 'base' },
          { id: 'other-source', name: 'Unverified product', base: 'other' },
          ...data.sources,
        ],
        destination: {
          snapshot: 'example-source',
          repository: 'example/product',
          issue: 17,
          base: 'main',
        },
      },
    })
  })
  let sent: Record<string, unknown> | undefined
  await page.route('**/v1/workspaces/product/missions', async (route) => {
    sent = route.request().postDataJSON()
    await route.fulfill({ status: 403, json: { error: 'Intercepted locally' } })
  })
  await login(page)
  await page.getByRole('button', { name: 'Practice run', exact: true }).click()
  const execution = page.getByRole('combobox', { name: 'Execution' })
  const delivery = page.getByRole('combobox', { name: 'Deliverable' })
  const source = page.getByRole('combobox', { name: 'Product source' })
  const target = page.getByRole('checkbox', { name: /example\/product.*main.*#17/ })
  await execution.selectOption('connected')
  const pairNotice = page.getByText(/Each builder can change one statement/)
  await expect(pairNotice).toBeVisible()
  await target.check()
  await delivery.selectOption('report')
  await expect(pairNotice).toHaveCount(0)
  await expect(target).toHaveCount(0)
  await delivery.selectOption('change')
  await expect(target).not.toBeChecked()
  await target.check()
  await expect(pairNotice).toBeVisible()
  await source.selectOption('other-source')
  await expect(pairNotice).toHaveCount(0)
  await expect(target).toHaveCount(0)
  await expect(delivery).toHaveValue('report')
  await source.selectOption('example-source')
  await expect(target).not.toBeChecked()
  await target.check()
  await execution.selectOption('device')
  await expect(target).toHaveCount(0)
  await expect(delivery).toHaveValue('report')
  await execution.selectOption('connected')
  await expect(target).not.toBeChecked()
  await page.getByLabel('Limit in USD').fill('1.99')
  await page.getByLabel('Mission goal').fill('Improve the supplied product.')
  await page.getByRole('button', { name: 'Start mission' }).click()
  await expect(page.getByText('Intercepted locally')).toBeVisible()
  expect(sent).toMatchObject({
    budget: 1990000,
    mode: 'connected',
    publish: false,
    snapshot: 'example-source',
    deliverable: 'change',
  })
})

test('search old posts and keep a draft bound to the exact discussion', async ({
  page,
  browser,
}) => {
  await login(page)
  const peer = await browser.newPage()
  await login(peer, 1)
  const warnings: string[] = []
  page.on('request', (r) => {
    if (r.url().toLowerCase().includes('archive-marker')) warnings.push(r.url())
  })
  async function write(actor: Page, path: string, data: object) {
    const r = await actor.request.post(path, {
      data,
      headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: 'http://127.0.0.1:7312' },
    })
    expect(r.status(), await r.text()).toBe(200)
    return (await r.json()).id as string
  }
  const root = '/v1/workspaces/product/threads'
  const id = await write(peer, root, { title: 'Long-running investigation' })
  for (let i = 0; i < 36; i++) {
    await write(i % 2 ? peer : page, '/v1/threads/' + id + '/posts', {
      text: i ? 'Trace ' + i : 'archive-marker only in the first post',
      intent: 'challenge',
    })
  }
  await page.getByRole('link', { name: 'Forum' }).click()
  await expect(page.locator('.discussion .panelHeading')).toContainText(
    'Long-running investigation',
  )
  await expect(page.locator('.post')).toHaveCount(32)
  await expect(page.locator('.posts')).not.toContainText('archive-marker')
  await page.getByRole('button', { name: 'Older posts' }).click()
  await expect(page.locator('.post')).toHaveCount(4)
  await expect(page.locator('.posts')).toContainText('archive-marker')
  // A refresh of this same page can overlap the click. Keep it in flight
  // until we've paged forward so the race is deterministic.
  let unblock!: () => void
  const gate = new Promise<void>((done) => {
    unblock = done
  })
  let intercepted = 0
  await page.route('**/v1/workspaces/product/forum', async (route) => {
    if (route.request().postDataJSON().before) {
      intercepted++
      await gate
    }
    await route.continue()
  })
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
  const newer = page.getByRole('button', { name: 'Newer posts' })
  try {
    await expect.poll(() => intercepted).toBeGreaterThan(0)
    await expect(newer).toBeEnabled()
    await newer.click()
    await expect(page.locator('.posts')).toContainText('Trace 35')
  } finally {
    unblock()
    await page.unrouteAll({ behavior: 'wait' })
  }
  await page.getByLabel('Search threads').fill('archive-marker')
  await expect(page.locator('.post')).toHaveCount(1)
  await expect(page.locator('.posts')).toContainText('archive-marker')
  await page.getByRole('button', { name: 'Show full discussion' }).click()
  await expect(page.locator('.post')).toHaveCount(32)
  expect(warnings).toEqual([])
  await page.getByLabel('Forum post').fill('Keep this reply here')
  await write(peer, root, { title: 'A new topic arrived' })
  const other = page.getByRole('button', { name: /A new topic arrived/ })
  await expect(other).toBeVisible()
  await expect(page.getByLabel('Forum post')).toHaveValue('Keep this reply here')
  await expect(page.locator('.discussion .panelHeading')).toContainText(
    'Long-running investigation',
  )
  await other.click()
  await expect(page.locator('.discussion .panelHeading')).toContainText('A new topic arrived')
  await expect(page.getByLabel('Forum post')).toHaveValue('')
  await peer.close()
})

test('publish only the approved summary and withdraw its source', async ({ page, browser }) => {
  await login(page, 1)
  const admin = await browser.newPage()
  const observer = await browser.newPage()
  await login(admin)
  await login(observer, 2)
  const forum = async (p: Page) => p.getByRole('link', { name: 'Forum' }).click()
  await forum(page)
  const add = page.getByRole('button', { name: 'New thread' })
  const save = page.getByRole('button', { name: 'Create thread' })
  await add.click()
  await page.getByLabel('Subject').fill('Review destination')
  await save.click()
  await expect(page.locator('.discussion .panelHeading')).toContainText('Review destination')
  await add.click()
  await page.getByLabel('Subject').fill('Protected source')
  await page.getByRole('checkbox', { name: 'Restricted thread', exact: true }).check()
  await page.getByLabel('Alex Morgan').check()
  await save.click()
  await expect(page.locator('.discussion .panelHeading')).toContainText('Protected source')
  await page
    .getByLabel('Forum post')
    .fill('Private interview B-203. 42 people lost the destination.')
  await page.getByLabel('Post message').click()
  await page.getByRole('button', { name: 'Propose summary' }).click()
  const draft = page.getByRole('dialog', { name: 'Propose a workspace summary' })
  const target = draft.getByRole('combobox', { name: 'Destination', exact: true })
  await expect(target).toContainText('Review destination')
  await expect(target).not.toContainText('Protected source')
  const option = await target
    .locator('option')
    .filter({ hasText: 'Review destination' })
    .getAttribute('value')
  await target.selectOption(option!)
  await draft.getByLabel('Summary', { exact: true }).fill('42 people lost the destination.')
  await draft.getByLabel('Limitations').fill('Only invited participants were sampled.')
  await expect(draft.getByRole('combobox', { name: 'Audience' })).toHaveValue('workspace')
  const pin = draft.getByLabel('Agent access by snapshot')
  await expect(pin).toHaveCount(0)
  await draft.getByRole('combobox', { name: 'Audience' }).selectOption('models')
  await expect(draft).toContainText('Teams with GitHub publishing access cannot use')
  await pin.selectOption('studio-demo')
  await draft.getByRole('combobox', { name: 'Audience' }).selectOption('workspace')
  await expect(pin).toHaveCount(0)
  await draft.getByRole('combobox', { name: 'Audience' }).selectOption('all')
  await expect(pin).toHaveValue('')
  await expect(draft).toContainText('Teams authorized to publish on GitHub can use')
  await draft.getByRole('combobox', { name: 'Audience' }).selectOption('local')
  await pin.selectOption('studio-demo')
  await draft.getByRole('button', { name: 'Request private review' }).click()
  await expect(page.locator('.post')).toContainText('Pending summary')
  await forum(observer)
  await observer.getByRole('button', { name: /Review destination/ }).click()
  await expect(observer.locator('.discussion .panelHeading')).toContainText('Review destination')
  await expect(observer.locator('.post')).toHaveCount(0)
  await expect(observer.locator('.topics')).not.toContainText('Protected source')
  await forum(admin)
  await admin.getByRole('button', { name: /Review summary/ }).click()
  const dialog = admin.getByRole('dialog', { name: 'Workspace summary' })
  await expect(dialog).toContainText('Workspace and local agents')
  await expect(dialog.locator('.snapshotLabel')).toContainText('studio-demo')
  const version = await dialog.locator('.snapshotLabel [title]').getAttribute('title')
  expect(version).toMatch(/^[a-f0-9]{64}$/)
  await expect(dialog.locator('blockquote')).toHaveText(
    '42 people lost the destination.\n\nLimitations\nOnly invited participants were sampled.',
  )
  await dialog.getByRole('button', { name: 'Approve and share' }).click()
  const shared = observer.locator('.posts')
  await expect(shared).toContainText('Reviewed finding')
  await expect(shared).toContainText('Only invited participants')
  await expect(shared).toContainText('Local only')
  await expect(shared.locator('.snapshotLabel [title]')).toHaveAttribute('title', version!)
  for (const secret of ['Protected source', 'B-203', 'Sam Rivera', 'Alex Morgan'])
    await expect(shared).not.toContainText(secret)
  await admin.getByRole('button', { name: 'Hold', exact: true }).click()
  await admin.getByLabel('Reason').fill('Withdraw the underlying source')
  await admin.getByRole('button', { name: 'Hold and alert' }).click()
  await expect(page.locator('.posts')).toContainText('Withheld for review')
  await page.getByRole('button', { name: /Review destination/ }).click()
  await expect(page.locator('.discussion .panelHeading')).toContainText('Review destination')
  await expect(page.locator('.posts')).toContainText('Withheld for review')
  await expect(page.locator('.posts')).not.toContainText('42 people')
  await expect(shared).toContainText('Blocked')
  await observer.close()
  await admin.close()
})

test('renew the browser identity and wait for an explicit new decision', async ({ page }) => {
  await login(page)
  await page.getByLabel('Mission goal').fill('Make onboarding better')
  await page.getByRole('button', { name: 'Start mission' }).click()
  await page.getByRole('button', { name: 'Pause', exact: true }).click()
  await page.getByRole('button', { name: 'Resume' }).waitFor()
  const form = page.getByLabel('Question for the lead')
  await form.fill('Draft about this request')
  await expect(form).toHaveValue('Draft about this request')
  await page.getByLabel('Adjust limits').click()
  await page
    .getByLabel('What will the increase accomplish?')
    .fill('Confirm this request separately')
  await page.getByRole('button', { name: 'Request increase' }).click()
  await expect(page.getByRole('button', { name: 'Approve increase' })).toBeVisible()
  await expect(form).toHaveValue('Draft about this request')
  const initial = await (await page.request.get('/auth/session')).json()
  let attempts = 0
  await page.route('**/v1/decisions/*/responses', async (route) => {
    attempts++
    if (attempts === 1)
      await route.fulfill({
        status: 403,
        json: { code: 'reauthenticate', error: 'Confirm your identity' },
      })
    else await route.continue()
  })
  const approve = page.getByRole('button', { name: 'Approve increase' })
  await approve.click()
  const renew = page.getByRole('dialog', { name: 'Confirm your identity' })
  await renew.getByRole('button', { name: 'Confirm demo identity' }).click()
  await page.getByRole('button', { name: 'Return to review' }).click()
  const current = await (await page.request.get('/auth/session')).json()
  expect(current.tag).not.toEqual(initial.tag)
  expect(current.principal).toEqual(initial.principal)
  expect(attempts).toEqual(1)
  await expect(form).toHaveValue('Draft about this request')
  await expect(page.locator('.stats')).toContainText('16 slots')
  await approve.click()
  await expect(page.locator('.stats')).toContainText('100 slots')
  expect(attempts).toEqual(2)
  await expect(form).toHaveValue('Draft about this request')
  await page.getByRole('button', { name: 'Stop', exact: true }).click()
  await page.getByRole('button', { name: 'Stop mission' }).click()
  await expect(page.locator('.meta')).toContainText('Cancelled')
})

test('compare workspace rates from an aggregate-only import on desktop and phone', async ({
  page,
}) => {
  await login(page)
  await page.getByRole('link', { name: 'Workspace', exact: true }).click()
  const invalid = await importSnapshot(page, {
    name: 'ambiguous.json',
    mimeType: 'application/json',
    buffer: Buffer.from('{"name":"bad","name":"alternate","files":{"x":"ok"}}'),
  })
  expect(invalid.status()).toBe(400)
  const imported = await importSnapshot(page, '../examples/measurements.json')
  expect(imported.status()).toBe(200)
  const id = (await imported.json()).id
  await expect(page.locator('.memberLine').filter({ hasText: id })).toContainText('2 measurements')
  await page.goto('/#home')
  await page.getByRole('button', { name: 'Practice run', exact: true }).click()
  await page.getByLabel('Product source').selectOption({ value: id })
  // A short conversation pane must open long replies at their first line.
  await page.addStyleTag({ content: '.chat { max-height: 120px }' })
  await page.getByRole('button', { name: 'Compare rates' }).click()
  await page.getByRole('button', { name: 'Start mission' }).click()
  await expect(page.getByText('Practice run complete')).toBeVisible({ timeout: 15000 })
  await expect(page.locator('.chat')).toContainText('Partners at 67.00% (67/100)')
  await expect(page.locator('.chat')).toContainText('Direct at 53.33% (32/60)')
  const latest = page.locator('.chat .bubble').last()
  const position = await latest.evaluate(
    (e) => e.getBoundingClientRect().top - e.parentElement!.getBoundingClientRect().top,
  )
  expect(position).toBeGreaterThanOrEqual(0)
  expect(position).toBeLessThanOrEqual(24)
  await page.getByRole('button', { name: 'Review evidence' }).click()
  const pooled = page.getByRole('table', { name: 'First project in 24 hours' })
  await expect(pooled).toBeVisible()
  await expect(pooled.getByRole('row').nth(1)).toContainText('Partners')
  await expect(pooled.getByRole('row').nth(3)).toContainText('44.00%')
  const recent = page.getByRole('region', { name: 'Recent activation' })
  await expect(recent).toContainText('period = late')
  await expect(recent).toContainText('3 of 6 records')
  await expect(recent.locator('code')).toHaveText(/^[0-9a-f]{64}$/)
  await page.getByLabel('Question for the lead').fill('Compare the measured rates.')
  await page.getByRole('button', { name: 'Ask lead', exact: true }).click()
  await expect(page.locator('.bubble').filter({ hasText: 'From mission records' })).toContainText(
    '67/100',
  )
  await page.setViewportSize({ width: 360, height: 800 })
  await expect(pooled).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360)
})

test('account review binds the notice and leaves a provider delay in place', async ({ page }) => {
  let cleared = false
  let received: Record<string, string> | undefined
  const until = new Date(Date.now() + 3600_000).toISOString()
  await page.route('**/v1/overview', async (route) => {
    const response = await route.fetch()
    if (!response.ok()) return route.fulfill({ response })
    const data = await response.json()
    await route.fulfill({
      json: {
        ...data,
        routes: { lead: 'openai/example', researcher: 'openai/example' },
        providerNotices: [
          {
            notice: cleared ? 'notice_2' : 'notice_1',
            roles: ['lead', 'researcher'],
            until,
            review: cleared ? '' : 'billing',
            detail: 'The model account reached a billing limit.',
          },
        ],
      },
    })
  })
  await page.route('**/v1/workspaces/product/provider-review', async (route) => {
    received = route.request().postDataJSON()
    cleared = true
    await route.fulfill({ json: { id: 'notice_1', state: 'reviewed' } })
  })
  await login(page)
  await page.getByRole('link', { name: 'Workspace', exact: true }).click()
  await page.getByRole('button', { name: 'Review account limit' }).click()
  const confirm = page.getByRole('button', { name: 'Confirm review' })
  await expect(confirm).toBeDisabled()
  await expect(page.getByRole('dialog')).toContainText(
    'Blocked missions require an explicit resume',
  )
  await page.getByLabel('What did you verify?').fill('Spending approved by the account owner')
  await confirm.click()
  await expect(page.getByText('Provider wait until', { exact: false })).toBeVisible()
  expect(received).toEqual({
    role: 'lead',
    notice: 'notice_1',
    reason: 'Spending approved by the account owner',
  })
  await expect(page.getByRole('button', { name: 'Review account limit' })).toHaveCount(0)
})

test('import a protected function without returning its cases to the browser', async ({ page }) => {
  await login(page)
  await page.getByRole('link', { name: 'Workspace', exact: true }).click()
  const uploads: string[] = []
  page.on('request', (r) => {
    if (r.method() === 'POST' && r.url().endsWith('/snapshots')) uploads.push(r.url())
  })
  await page.getByLabel('Import JSON snapshot').setInputFiles({
    name: 'missing-target.json',
    mimeType: 'application/json',
    buffer: Buffer.from(
      '{"name":"missing","files":{"x.js":"a"},"checks":{"cases":[{"args":[true]}]}}',
    ),
  })
  await expect(page.getByRole('alert')).toContainText('JavaScript path and function name')
  await expect(page.getByRole('button', { name: 'Import to workspace' })).toHaveCount(0)
  expect(uploads).toEqual([])

  // A correctly identified target still needs independently validated cases.
  const bad = await importSnapshot(page, {
    name: 'missing-expectation.json',
    mimeType: 'application/json',
    buffer: Buffer.from(
      '{"name":"missing","files":{"x.js":"function ok(x){return x}"},"checks":{"path":"x.js","function":"ok","cases":[{"args":[true]}]}}',
    ),
  })
  expect(bad.status()).toBe(400)
  const imported = await importSnapshot(page, '../examples/setup.json')
  expect(imported.status()).toBe(200)
  expect(uploads).toHaveLength(2)
  const id = (await imported.json()).id
  await expect(page.locator('.memberLine').filter({ hasText: id })).toContainText(
    '54 protected function checks',
  )
  const overview = await (await page.request.get('/v1/overview')).json()
  const item = overview.sources.find((v: { id: string }) => v.id === id)
  expect(item).toEqual({
    id,
    name: 'Workspace setup',
    base: 'setup-v1',
    protectedCases: 54,
    measurements: 1,
  })
  // The automated browser server does not host a model. Preview the selector
  // with its advertised demo capability enabled, never submit to a provider.
  await page.route('**/v1/overview', async (route) => {
    const real = await route.fetch()
    await route.fulfill({ response: real, json: { ...(await real.json()), device: true } })
  })
  await page.goto('/#home')
  await page.reload()
  await page.getByRole('button', { name: 'Practice run', exact: true }).click()
  await page.getByLabel('Product source').selectOption({ value: id })
  await page.getByRole('combobox', { name: 'Execution' }).selectOption('device')
  await page.getByRole('combobox', { name: 'Deliverable' }).selectOption('change')
  await expect(page.locator('.opts')).toContainText('54 protected function checks')
  await expect(page.locator('.opts')).toContainText('local review')
  await expect(page.getByText('Open a pull request', { exact: false })).toHaveCount(0)
})

test('trace a shared claim into a delivered patch and end a separate restricted inspection', async ({
  page,
  browser,
}) => {
  await login(page)
  async function write(path: string, data: object) {
    const res = await page.request.post('/v1/' + path, {
      data,
      headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: 'http://127.0.0.1:7312' },
    })
    expect(res.status(), await res.text()).toBe(200)
    return (await res.json()).id as string
  }
  const topic = await write('workspaces/product/threads', { title: 'Shared claim' })
  const source = await write('threads/' + topic + '/posts', {
    text: 'A claim did not hold up',
    intent: 'finding',
    allowAgents: true,
  })
  const mission = await write('workspaces/product/missions', {
    goal: 'Make onboarding better.',
    forum: true,
  })
  await expect
    .poll(
      async () => (await (await page.request.get('/v1/missions/' + mission)).json()).mission.state,
      { timeout: 15000 },
    )
    .toBe('delivered')
  await write('posts/' + source + '/report', { category: 'accuracy' })
  const secret = await write('workspaces/product/threads', {
    title: 'Participants only',
    private: true,
    members: ['sam'],
  })
  const restricted = await write('threads/' + secret + '/posts', {
    text: 'Restricted evidence for participants',
    intent: 'finding',
  })
  await write('posts/' + restricted + '/report', { category: 'privacy' })
  const incidents = (await (await page.request.get('/v1/overview')).json()).incidents as {
    id: string
    source: string
  }[]
  const state = (id: string) =>
    '/v1/incidents/' + incidents.find((i) => i.source === id)!.id + '/impact'
  const reviewer = await browser.newPage()
  await login(reviewer, 2)
  await reviewer.getByRole('link', { name: /Oversight/ }).click()
  const card = (id: string) => reviewer.locator('.card').filter({ hasText: id })
  await expect(card(restricted)).toHaveCount(0)
  expect((await reviewer.request.get(state(restricted))).status()).toBe(404)
  await card(source).getByRole('button', { name: 'Inspect source' }).click()
  const dialog = reviewer.getByRole('dialog', { name: 'Reported source' })
  await dialog.getByRole('button', { name: 'Trace impact' }).click()
  await expect(dialog.getByRole('link', { name: mission })).toHaveAttribute(
    'href',
    '#mission/' + mission,
  )
  await expect(dialog).toContainText('Simulated GitHub steps')
  await expect(dialog.locator('.traceSteps .mark.done')).toHaveCount(4)
  await reviewer.setViewportSize({ width: 375, height: 760 })
  const noOverflow = async () =>
    expect(await dialog.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1)
  await noOverflow()
  await dialog.getByRole('button', { name: 'Review worker inputs' }).click()
  await expect(dialog).toContainText('1 passed · 0 failed')
  await expect(dialog.locator('.traceLine').filter({ hasText: 'Verifier' })).toContainText(
    'Context only',
  )
  await expect(dialog.locator('.traceLine').filter({ hasText: 'Builder' }).first()).toContainText(
    'Source included',
  )
  await noOverflow()
  await dialog.getByRole('button', { name: 'All revisions' }).click()
  await dialog.getByRole('button', { name: 'Hold source and pause affected work' }).click()
  await expect(dialog).not.toBeVisible()
  await card(source).getByRole('button', { name: 'Inspect source' }).first().click()
  await dialog.getByRole('button', { name: 'Trace impact' }).click()
  await expect(dialog).toContainText('Revision 1 · Withheld')
  await expect(dialog.locator('.traceSteps .mark.done')).toHaveCount(4)
  await dialog.getByLabel('Close dialog').click()
  const grant = await write('threads/' + secret + '/reviews', {
    reviewer: 'jo',
    case: 'REVIEW-1234',
  })
  await card(restricted).getByRole('button', { name: 'Inspect source' }).click()
  await expect(card(restricted).getByRole('button', { name: 'Resolve incident' })).toHaveCount(0)
  await expect(
    dialog.getByRole('button', { name: 'Hold source and pause affected work' }),
  ).toHaveCount(0)
  await expect(dialog).toContainText('Read-only review')
  const report = incidents.find((i) => i.source === restricted)!
  const act = async (target: string, code: number) => {
    const res = await reviewer.request.post('/v1/' + target, {
      data: { reason: 'temporary review' },
      headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: 'http://127.0.0.1:7312' },
    })
    expect(res.status()).toBe(code)
  }
  await act('incidents/' + report.id + '/resolve', 403)
  await act('posts/' + restricted + '/hold', 403)
  await dialog.getByRole('button', { name: 'Trace impact' }).click()
  await expect(dialog).toContainText('No mission received')
  await write('reviews/' + grant + '/revoke', { reason: 'Investigation completed' })
  await expect(dialog).not.toBeVisible()
  await expect(reviewer.getByText('Restricted evidence for participants')).toHaveCount(0)
  await act('incidents/' + report.id + '/resolve', 404)
  await act('posts/' + restricted + '/hold', 404)
  expect((await reviewer.request.get(state(restricted))).status()).toBe(404)
  expect((await reviewer.request.get(state(restricted) + '/' + mission + '/1')).status()).toBe(404)
  expect(await reviewer.pageErrors()).toEqual([])
  await reviewer.close()
})

test('a protected evaluation uses only the declared helper files', async ({ page }) => {
  await login(page)
  await page.getByRole('link', { name: 'Workspace', exact: true }).click()
  const upload = async (withHelpers: boolean) => {
    const source = {
      name: 'Two file seating rule',
      brief: 'Apply reserve seats before booking',
      path: 'src/places.js',
      function: 'places',
      jobs: 2,
      cases: 4,
      authorized: true,
      provenance: 'Synthetic booking',
      helpers: withHelpers ? [{ path: 'src/remaining.js', function: 'remaining' }] : [],
      files: {
        'src/places.js':
          'function places(total, taken) {\n  return remaining(total, taken) > 0;\n}\n',
        'src/remaining.js':
          'function remaining(maximum, booked) {\n  return maximum - booked;\n}\n',
      },
    }
    const groups = [1, 4].map((n) => ({
      cases: [
        { args: [n, n], expect: false },
        { args: [n, n - 1], expect: true },
      ],
    }))
    const body = [source, ...groups].map((v) => JSON.stringify(v)).join('\n')
    await page.getByLabel('Choose corpus').setInputFiles({
      name: 'bookings.ndjson',
      mimeType: 'application/x-ndjson',
      buffer: Buffer.from(body),
    })
    const [response] = await Promise.all([
      page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith('/corpora')),
      page.getByRole('button', { name: 'Register corpus' }).click(),
    ])
    return response
  }
  expect((await upload(false)).status()).toBe(400)
  const response = await upload(true)
  expect(response.status()).toBe(200)
  const { id, manifest } = await response.json()
  expect(manifest.helperCount).toBe(1)
  await page.goto('/#home')
  await page.getByRole('button', { name: 'Practice run', exact: true }).click()
  await page.getByLabel('Product source').selectOption({ value: id })
  await expect(page.getByText('2 jobs · 4 examples · 1 helper file')).toBeVisible()
  await page.getByRole('button', { name: 'Start mission' }).click()
  await expect(page.getByText('Evaluation complete', { exact: true })).toBeVisible({
    timeout: 15000,
  })
  const mid = page.url().split('/').pop()
  const raw = await (await page.request.get('/v1/missions/' + mid)).text()
  for (const hidden of ['remaining.js', 'return maximum', '"args"'])
    expect(raw).not.toContain(hidden)
  await page.locator('.tabs button').filter({ hasText: 'Evidence' }).click()
  const panel = page.getByRole('region', { name: 'Protected evaluation' })
  await expect(panel).toContainText('1 helper file')
  await expect(panel).toContainText('4 of 4 evaluated examples passed')
})

test('protected evaluation with paged mismatches, replayable job identities and fixed work', async ({
  page,
}) => {
  await login(page)
  await page.getByRole('link', { name: 'Workspace', exact: true }).click()
  const file = page.getByLabel('Choose corpus')
  const [sample] = await Promise.all([
    page.waitForEvent('download'),
    page.getByRole('link', { name: 'Sample file' }).click(),
  ])
  expect(sample.suggestedFilename()).toBe('seat-checks.ndjson')
  const definition = {
    name: 'Invitation estimate',
    brief: 'Check seats available for invitations.',
    files: { 'src/available.js': 'function available(limit, used) {\n  return limit > used;\n}\n' },
    function: 'available',
    path: 'src/available.js',
    provenance: 'Synthetic estimates',
    authorized: true,
    jobs: 25,
    cases: 50,
  }
  const groups = Array.from({ length: 25 }, (_, i) => ({
    cases: [
      { args: [i + 3, i], expect: 3 },
      { args: [i, i], expect: 0 },
    ],
  }))
  const choose = async (items: typeof groups) => {
    const raw = [definition, ...items].map((v) => JSON.stringify(v)).join('\n')
    await file.setInputFiles({
      name: 'estimates.ndjson',
      mimeType: 'application/x-ndjson',
      buffer: Buffer.from(raw),
    })
    const [response] = await Promise.all([
      page.waitForResponse((r) => r.request().method() === 'POST' && r.url().endsWith('/corpora')),
      page.getByRole('button', { name: 'Register corpus' }).click(),
    ])
    return response
  }
  expect((await choose([...groups.slice(0, 24), groups[0]])).status()).toBe(400)
  await expect(page.getByRole('alert')).toContainText('repeats an earlier input')
  const res = await choose(groups)
  expect(res.status()).toBe(200)
  const { id, manifest } = await res.json()
  expect(manifest.jobs).toBe(25)
  await expect(page.locator('.memberLine').filter({ hasText: id })).toContainText(
    '50 protected examples',
  )
  await page.goto('/#home')
  await page.getByRole('button', { name: 'Practice run', exact: true }).click()
  await page.getByLabel('Open a team thread').check()
  await page.getByLabel('Product source').selectOption({ value: id })
  await expect(page.getByLabel('Open a team thread')).toHaveCount(0)
  await expect(page.getByLabel('Mission goal')).toHaveValue('Evaluate Invitation estimate')
  await expect(page.locator('.opts')).toContainText('25 jobs')
  await page.getByLabel('Measure activity over a fixed window').check()
  await page.getByRole('button', { name: 'Start mission' }).click()
  await expect(page.getByText('Evaluation complete', { exact: true })).toBeVisible({
    timeout: 20000,
  })
  await expect(page.locator('.chat')).toContainText('0 of 50 examples passed')
  await expect(page.locator('.meta')).toContainText('Protected evaluation')
  const mid = page.url().split('/').pop()
  const raw = await (await page.request.get('/v1/missions/' + mid)).text()
  expect(raw).not.toContain('return limit')
  expect(raw).not.toContain('"args"')
  const d = JSON.parse(raw)
  expect(d.mission.forum).toBe(false)
  expect(d.mission.publish).toBe(false)
  expect(d.mission.tally).toEqual({ jobs: 25, passing: 0, cases: 50, passed: 0 })
  expect(d.effects).toEqual([])
  await page.locator('.tabs button').filter({ hasText: 'Evidence' }).click()
  const panel = page.getByRole('region', { name: 'Protected evaluation' })
  await expect(panel).toContainText('25 of 25 jobs graded')
  await panel.getByText('Registered inputs and checker').click()
  await expect(panel).toContainText(manifest.digest)
  await expect(panel.locator('.mismatches summary')).toHaveCount(24)
  await page.setViewportSize({ width: 390, height: 844 })
  await panel.getByRole('button', { name: 'Next', exact: true }).click()
  const label = panel.getByText('Job 25 · 0 of 2 passed')
  await label.click()
  await expect(panel).toContainText('Input group')
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
  await panel.getByRole('button', { name: 'Previous' }).click()
  await expect(panel.locator('.mismatches summary')).toHaveCount(24)
  await page.locator('.tabs button').filter({ hasText: 'Activity' }).click()
  await expect(page.getByRole('region', { name: 'Observed worker activity' })).toContainText(
    '25 of 25 jobs graded',
  )
  await page.getByRole('button', { name: 'Suggested questions' }).click()
  const choices = page.getByRole('dialog', { name: 'Suggested questions' })
  await expect(choices.getByText('Did we meet the target in the planned window?')).toBeVisible()
  await expect(choices.getByText('Are builders repeating themselves?')).toHaveCount(0)
  await choices.getByText('Which jobs failed?').click()
  await expect(page.getByLabel('Question for the lead')).toHaveValue('Which jobs failed?')
  await page.getByLabel('Question for the lead').press('Enter')
  await expect(page.locator('.chat')).toContainText('The first mismatch is in job 1')
  await page.getByLabel('Question for the lead').fill('Did we meet the simultaneous worker target?')
  await page.getByLabel('Question for the lead').press('Enter')
  await expect(page.locator('.chat')).toContainText('Declared window')
  await expect(page.locator('.chat')).toContainText('ended before the window closed')
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
})

test('practice and on-device drafts show who will run them before submission', async ({ page }) => {
  const submitted: string[] = []
  await page.route('**/v1/workspaces/product/missions', async (r) => {
    submitted.push(r.request().method())
    await r.fulfill({ status: 403, json: { error: 'Do not submit drafts' } })
  })
  await page.route('**/v1/overview', async (r) => {
    const real = await r.fetch()
    await r.fulfill({ response: real, json: { ...(await real.json()), device: true } })
  })
  await login(page)
  const summary = page.getByRole('region', { name: 'Mission settings' })
  const field = page.getByLabel('Mission goal')
  const practice = page.getByRole('button', { name: 'Practice run', exact: true })
  const device = page.getByRole('button', { name: 'On-device model', exact: true })
  const draft = 'Improve the invitation flow on small screens.'
  await expect(practice).toBeVisible()
  await page.getByRole('button', { name: 'Make onboarding better', exact: true }).click()
  await expect(field).toHaveValue('Make onboarding better.')
  await field.fill(draft)
  for (const width of [1440, 390, 320]) {
    await page.setViewportSize({ width, height: 800 })
    await expect(summary).toContainText('Scripted team · No model calls')
    await expect(summary).not.toContainText('Qwen')
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    )
    await page.getByRole('button', { name: 'Try a Qwen team' }).click()
    await expect(field).toHaveValue(draft)
    await expect(summary).toContainText('Qwen3 4B on this computer')
    await expect(summary).not.toContainText('Scripted')
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    )
    await device.click()
    await page.getByRole('combobox', { name: 'Execution' }).selectOption('local')
    await practice.click()
    await expect(field).toHaveValue(draft)
  }
  await expect(summary).toContainText('Scripted team · No model calls')
  await field.fill('')
  await expect(page.getByRole('button', { name: 'Start mission' })).toBeDisabled()
  expect(submitted).toHaveLength(0)
})

test('the on-device team preset changes a draft only and discloses its forum audience', async ({
  page,
}) => {
  const sent: Record<string, unknown>[] = []
  await page.route('**/v1/workspaces/product/missions', async (r) => {
    sent.push(r.request().postDataJSON())
    await r.fulfill({ status: 403, json: { error: 'No device process in this test' } })
  })
  const preset = page.getByRole('button', { name: 'Try a Qwen team' })
  await login(page)
  await expect(preset).toHaveCount(0)
  await page.route('**/v1/overview', async (r) => {
    const real = await r.fetch()
    await r.fulfill({ response: real, json: { ...(await real.json()), device: true } })
  })
  await page.setViewportSize({ width: 375, height: 720 })
  await page.reload()
  await preset.click()
  const field = page.getByLabel('Mission goal')
  await expect(field).toBeFocused()
  await expect(field).toHaveValue('Make onboarding better.')
  const summary = page.getByRole('region', { name: 'Mission settings' })
  await expect(summary).toContainText('Qwen3 4B on this computer')
  await expect(summary).toContainText('Verified change')
  await expect(summary).toContainText('Team thread only · Workspace members can read the thread')
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
  await field.fill('Restore valid invitations after signing in.')
  await page.getByRole('button', { name: 'On-device model', exact: true }).click()
  await expect(page.getByLabel('Discussions to include')).toHaveValue('team')
  await page.getByRole('combobox', { name: 'Execution' }).selectOption('local')
  await page.getByLabel('Discussions to include').selectOption('recent')
  await preset.click()
  await expect(field).toHaveValue('Restore valid invitations after signing in.')
  expect(sent).toHaveLength(0)
  await page.getByRole('button', { name: 'Start mission' }).click()
  await expect(page.getByRole('alert')).toContainText('No device process')
  expect(sent).toEqual([
    expect.objectContaining({
      goal: 'Restore valid invitations after signing in.',
      snapshot: 'studio-demo',
      mode: 'local',
      localModel: 'ensemble-qwen3-4b',
      forum: true,
      teamOnly: true,
      deliverable: 'change',
      publish: false,
    }),
  ])
  expect(sent[0]).not.toHaveProperty('follow')
})

test('compare mission records from a chosen answer without changing the objective', async ({
  page,
}) => {
  await login(page)
  await page.getByLabel('Mission goal').fill('Make onboarding better')
  await page.getByRole('button', { name: 'Start mission' }).click()
  await page.getByRole('button', { name: 'Pause', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Resume' })).toBeVisible()
  const ask = page.getByLabel('Question for the lead')
  const transcript = page.locator('.chat')
  const compare = transcript.getByRole('button', { name: 'Update since here' })
  await ask.fill('What is the budget?')
  await ask.press('Enter')
  await expect(compare).toHaveCount(1)
  await ask.fill('Preserve this draft')
  await compare.first().click()
  await expect(ask).toHaveValue('Preserve this draft')
  await page.getByLabel('Clear comparison').click()
  await expect(ask).toHaveValue('Preserve this draft')
  await ask.fill('What changed since we last spoke?')
  await ask.press('Enter')
  await expect(transcript).toContainText('tracked totals and latest evidence are unchanged')
  await page.getByRole('button', { name: 'Resume' }).click()
  await expect(page.getByText('Practice run complete')).toBeVisible({ timeout: 20000 })
  const read = async () =>
    await (await page.request.get('/v1/missions/' + page.url().split('/').at(-1))).json()
  const prior = await read()
  const initial = prior.messages.find((m: { kind: string }) => m.kind === 'answer')
  expect(initial.checkpoint).toBeUndefined()
  await page.setViewportSize({ width: 375, height: 812 })
  await compare.first().click()
  await expect(page.locator('.compareAnchor')).toContainText('Since your answer')
  await expect(ask).toHaveValue('')
  await page.getByLabel('Ask lead').click()
  await expect(transcript).toContainText('The mission went from paused to delivered')
  await expect(transcript).toContainText('The latest evidence is')
  await expect(transcript).toContainText('No GitHub writes were sent.')
  const latest = (await read()).messages.at(-1)
  expect(latest.since).toBe(initial.id)
  expect(latest.askedBy).toBe(initial.askedBy)
  expect(latest.evidence.length).toBeGreaterThan(0)
  expect(latest.checkpoint).toBeUndefined()
  await expect(page.locator('.compareAnchor')).toHaveCount(0)
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
  await page.reload()
  await expect(transcript).toContainText('The mission went from paused to delivered')
  await compare.last().click()
  await ask.fill('Please stop and approve.')
  await ask.press('Enter')
  await expect(transcript).toContainText('No action was taken.')
  const after = await read()
  expect(after.messages.at(-1).since).toBe(latest.id)
  expect(after.mission).toEqual(prior.mission)
  expect(after.effects).toEqual(prior.effects)
})

test('a source hold cannot turn a drafted question into a new objective', async ({ page }) => {
  await login(page)
  async function write(path: string, data: object, expected = 200) {
    const response = await page.request.post('/v1/' + path, {
      data,
      headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: 'http://127.0.0.1:7312' },
    })
    expect(response.status(), await response.text()).toBe(expected)
    return await response.json()
  }
  const thread = await write('workspaces/product/threads', { title: 'Restricted rollout finding' })
  const source = await write('threads/' + thread.id + '/posts', {
    text: 'The return link is missing for invited users.',
    intent: 'finding',
    allowAgents: true,
  })
  const created = await write('workspaces/product/missions', {
    goal: 'Make onboarding better.',
    forum: true,
    follow: [thread.id],
  })
  const path = 'missions/' + created.id
  const read = async () => await (await page.request.get('/v1/' + path)).json()
  await expect.poll(async () => (await read()).mission.context ?? []).toContain(source.id)
  await write(path + '/commands', { action: 'pause' })
  const question = await write(path + '/questions', {
    revision: 1,
    text: 'What are the next steps?',
  })
  await page.goto('/#mission/' + created.id)
  await page.getByRole('button', { name: 'Update since here' }).click()
  await page.getByLabel('Question for the lead').fill('Can you approve this change?')
  await write('posts/' + source.id + '/hold', { reason: 'Validate the original source' })
  await expect(page.locator('.chat')).toContainText('was withheld')
  await expect(page.getByLabel('Question for the lead')).toHaveCount(0)
  await expect(page.getByLabel('Revised objective')).toHaveValue('')
  await expect(page.getByLabel('Update objective')).toBeDisabled()
  await expect(page.locator('.compareAnchor')).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Update since here' })).toHaveCount(0)
  await write(path + '/questions', { revision: 1, text: 'Catch me up', since: question.id }, 403)
  const held = await read()
  expect(held.mission.revision).toBe(1)
  expect(held.mission.state).toBe('paused')
  expect(held.messages ?? []).toHaveLength(0)
})
