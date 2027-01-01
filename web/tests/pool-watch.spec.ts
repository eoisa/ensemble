import { test, expect, type Page } from '@playwright/test'
import type { Detail, Overview } from '../src/api'

// Use a synthetic timeline for the operator's clock. The matrix integration
// tests exercise the authenticated server and an actual in-flight assignment.
const id = 'mission_watch_test'
const pool = '73d89ca6-74ab-4f4f-855b-0e22ba6b03ed'
const route = '/v1/missions/' + id
async function open(page: Page, role = 'admin', timed = false) {
  await page.clock.install()
  await page.goto('/')
  const identity = page.getByLabel('Demo identity')
  const choice = identity.getByRole('option', { name: new RegExp(' · ' + role + '$') }).first()
  await identity.selectOption((await choice.getAttribute('value'))!)
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(identity).toHaveCount(0)
  await expect(page.getByRole('main')).toBeVisible()
  const profile: Overview = await (await page.request.get('/v1/overview')).json()
  expect(profile.actor.role).toBe(role)
  const start = Date.now()
  const detail: Detail = {
    mission: {
      id,
      owner: profile.actor.id,
      goal: 'Review member access during a rollout',
      mode: 'evaluation',
      state: 'running',
      snapshot: 'src_test',
      generation: 1,
      revision: 1,
      slots: 2,
      corpus: {
        digest: 'd'.repeat(64),
        matrix: 'b'.repeat(64),
        program: 'e'.repeat(64),
        jobSeconds: 3600,
        jobs: 2,
        cases: 384,
        path: 'access.js',
        function: 'allow',
        provenance: 'Synthetic',
      },
      budget: 100000,
      spent: 0,
      held: 0,
      forum: false,
      publish: false,
      created: new Date(start).toISOString(),
      updated: new Date(start).toISOString(),
      expires: new Date(start + 3_600_000).toISOString(),
    },
    counts: { total: 2, leased: 2, ready: 0, accepted: 0 },
    next: {},
    tasks: [],
    artifacts: [],
    events: [],
    messages: [],
    effects: [],
    decisions: [],
    expenses: [],
  }
  const plan = 'a'.repeat(64)
  if (timed)
    detail.mission.measurement = {
      created: detail.mission.created,
      afterSeconds: 5,
      durationSeconds: 20,
      target: 1,
      revision: 1,
      generation: 1,
      id: plan,
    }
  let graded = 0
  let tamper = ''
  await page.route('**' + route, (r) => r.fulfill({ json: detail }))
  let grouped = 0
  let next: 'clear' | 'warning' | 'wrong' | 'repeat' | 'fail' | 'hold' = 'clear'
  let release: (() => void) | undefined
  let firstDueMillis: number | undefined = 8500
  await page.route('**' + route + '/pace*', async (request) => {
    const params = new URL(request.request().url()).search
    const row = { unexpired: 2, expired: 0, noPage: 0, assessed: 2, behind: 0 }
    const reading = {
      mission: id,
      revision: 1,
      generation: 1,
      jobs: 2,
      graded: 0,
      unassigned: 0,
      jobSeconds: 3600,
      ...row,
      pastBudget: 0,
      oldestMillis: 3456,
      reportedCases: 192,
      assignedCases: 384,
      progress: { p10: 5000, p50: 5000, p90: 5000 },
      at: new Date(start).toISOString(),
    }
    if (!params && timed) {
      const open = 2 - graded
      const elapsed = tamper === 'late' || tamper === 'end' ? 26 : graded * 5
      const supply = {
        plan: tamper === 'plan' ? 'f'.repeat(64) : plan,
        phase: elapsed < 5 ? 'scheduled' : 'counting',
        target: 1,
        open: tamper === 'open' ? 2 : open,
        shortBy: tamper === 'short' ? 0 : Math.max(0, 1 - open),
      }
      return request.fulfill({
        json: {
          ...reading,
          at: new Date(start + elapsed * 1000).toISOString(),
          graded,
          unexpired: open,
          assessed: open,
          supply: tamper === 'end' ? undefined : supply,
        },
      })
    }
    if (!params) return request.fulfill({ json: reading })
    expect(params).toBe('?pools=1')
    grouped++
    const state = next
    if (state === 'fail')
      return request.fulfill({ status: 403, json: { error: 'No longer available' } })
    if (state === 'hold')
      await new Promise<void>((resolve) => {
        release = resolve
      })
    const expiring = state === 'warning' || state === 'hold' ? 2 : 0
    const at = new Date(start + (grouped - Number(state === 'repeat')) * 5000).toISOString()
    await request.fulfill({
      json: {
        ...reading,
        at,
        generation: state === 'wrong' ? 2 : 1,
        pools: {
          count: 1,
          expiring,
          seconds: 10,
          rows: [
            {
              ...row,
              tag: pool,
              p50: 5000,
              expiring,
              firstDueMillis: expiring ? firstDueMillis : undefined,
            },
          ],
        },
      },
    })
  })
  await page.goto('/#mission/' + id)
  const panel = page.getByRole('region', { name: 'Job pace' })
  const button = (name: string) => panel.getByRole('button', { name, exact: true })
  const compare = async () => {
    await button('Check job pace').click()
    await button('Compare worker pools').click()
    await expect(button('Watch pools')).toBeVisible()
  }
  return {
    panel,
    button,
    compare,
    count: () => grouped,
    set: (v: typeof next) => {
      next = v
    },
    due: (ms?: number) => {
      firstDueMillis = ms
    },
    release: () => release?.(),
    grades: (n: number, change = '') => {
      graded = n
      tamper = change
    },
  }
}

test('staff retain a five-second pool warning through recovery and can stop refreshing', async ({
  page,
}) => {
  await page.setViewportSize({ width: 375, height: 812 })
  const v = await open(page)
  await v.compare()
  await page.clock.fastForward(10_000)
  expect(v.count()).toBe(1)
  v.set('warning')
  await v.button('Watch pools').click()
  await expect(v.panel).toContainText('Lease warning')
  await expect(v.panel).toContainText('when sampled. This reading took')
  await expect(v.panel).not.toContainText('deadline may have passed')
  await v.panel.getByText('Which pools were affected?').click()
  await expect(v.panel.locator('.deadlineNotice')).toContainText(pool)
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
  v.set('clear')
  await page.clock.fastForward(5_100)
  await expect(v.panel).toContainText('Last lease warning')
  await expect(v.panel).toContainText('0 leases due')
  expect(v.count()).toBe(3)
  await v.button('Stop watching').click()
  await page.clock.fastForward(15_000)
  expect(v.count()).toBe(3)
  await expect(v.panel).toContainText('last sample')
  await v.button('Watch pools').click()
  await expect.poll(v.count).toBe(4)
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')))
  await expect(v.panel).toContainText('stopped when you left')
  await expect(v.panel).not.toContainText(pool)
  await page.clock.fastForward(15_000)
  expect(v.count()).toBe(4)
  expect((await page.pageErrors()).length).toBe(0)
})

test('pool watch stops on missing rights, a changed generation or a repeated reading', async ({
  page,
}) => {
  const v = await open(page)
  for (const reason of ['fail', 'wrong', 'repeat'] as const) {
    v.set('clear')
    await v.compare()
    v.set('warning')
    await v.button('Watch pools').click()
    await expect(v.panel).toContainText('Lease warning')
    v.set(reason)
    await page.clock.fastForward(5_100)
    await expect(v.panel).toContainText('A current sample is unavailable')
    await expect(v.panel).not.toContainText(pool)
    const n = v.count()
    await page.clock.fastForward(10_100)
    expect(v.count()).toBe(n)
  }
})

test('watch rejects an initial repeat of a manual reading', async ({ page }) => {
  const v = await open(page)
  await v.compare()
  v.set('repeat')
  await v.button('Watch pools').click()
  await expect(v.panel).toContainText('A current sample is unavailable')
  await expect(v.panel).not.toContainText(pool)
  await page.clock.fastForward(10_000)
  expect(v.count()).toBe(2)
})

test('one slow sample cannot stack reads or repopulate the panel after timeout', async ({
  page,
}) => {
  const v = await open(page)
  await v.compare()
  v.set('hold')
  await v.button('Watch pools').click()
  await expect.poll(v.count).toBe(2)
  await page.clock.fastForward(6_000)
  expect(v.count()).toBe(2)
  await page.clock.fastForward(4_200)
  await expect(v.panel).toContainText('took 10 seconds')
  v.release()
  await page.clock.fastForward(20_000)
  expect(v.count()).toBe(2)
  await expect(v.panel).not.toContainText(pool)
})

test('a mission owner without oversight rights only gets the combined reading', async ({
  page,
}) => {
  const v = await open(page, 'member')
  await v.button('Check job pace').click()
  await expect(v.panel.getByText('Median progress')).toBeVisible()
  await expect(v.button('Compare worker pools')).toHaveCount(0)
  await expect(v.button('Watch pools')).toHaveCount(0)
  expect(v.count()).toBe(0)
})

test('security review can watch pools for at most half an hour', async ({ page }) => {
  const v = await open(page, 'security')
  await v.compare()
  v.set('warning')
  await v.button('Watch pools').click()
  await expect(v.panel).toContainText('Lease warning')
  await page.clock.fastForward(30 * 60 * 1000)
  await expect(v.panel).toContainText('30-minute pool watch ended')
  const n = v.count()
  await page.clock.fastForward(6_000)
  expect(v.count()).toBe(n)
})

test('a late sample keeps the original lease timing through recovery', async ({ page }) => {
  const v = await open(page)
  await v.compare()
  v.set('hold')
  v.due(400)
  await v.button('Watch pools').click()
  await expect.poll(v.count).toBe(2)
  await page.clock.fastForward(1100)
  v.release()
  const warning = v.panel.locator('.deadlineNotice')
  await expect(warning).toContainText('first lease was due in 400 ms')
  await expect(warning).toContainText('deadline may have passed')
  const delivery = await warning.getByRole('status').textContent()
  v.set('clear')
  await page.clock.fastForward(5200)
  await expect(warning).toContainText('Last lease warning')
  expect(await warning.getByRole('status').textContent()).toEqual(delivery)
  await v.button('Stop watching').click()
})

test('tiny, missing and out-of-range deadlines are distinguished', async ({ page }) => {
  const v = await open(page)
  await v.compare()
  v.set('warning')
  v.due(0)
  await v.button('Watch pools').click()
  await expect(v.panel).toContainText('first lease was due in under 1 ms')
  await expect(v.panel).toContainText('deadline may have passed')
  v.due()
  await page.clock.fastForward(5200)
  await expect(v.panel).toContainText('First expiry time unavailable')
  await expect(v.panel).not.toContainText('deadline may have passed')
  v.due(10001)
  await page.clock.fastForward(5200)
  await expect(v.panel).toContainText('A current sample is unavailable')
  await expect(v.panel).not.toContainText(pool)
})

test('the available job count warns before a shortfall and rejects a different measurement', async ({
  page,
}) => {
  await page.setViewportSize({ width: 375, height: 812 })
  const v = await open(page, 'admin', true)
  await v.button('Check job pace').click()
  await expect(v.panel).toContainText('At most 2 jobs remain')
  await expect(v.panel).toContainText('Before measurement')
  v.grades(1)
  await v.button('Refresh job pace').click()
  await expect(v.panel).toContainText('Every remaining job is needed')
  await expect(v.panel).toContainText('During measurement')
  v.grades(2)
  await v.button('Refresh job pace').click()
  await expect(v.panel).toContainText('short by at least 1 job')
  await expect(v.panel).toContainText('Active workers require verified progress')
  expect(await v.panel.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1)
  for (const [i, tamper] of ['short', 'open', 'plan', 'late'].entries()) {
    v.grades(2, tamper)
    await v.button(i ? 'Check job pace' : 'Refresh job pace').click()
    await expect(v.panel).toContainText('sample is unavailable')
    await expect(v.panel).not.toContainText('At most')
  }
  v.grades(2, 'end')
  await v.button('Check job pace').click()
  await expect(v.panel).toContainText('2 graded')
  await expect(v.panel).not.toContainText('At most')
})
