import { test, expect, type Page } from '@playwright/test'
import { readFile } from 'node:fs/promises'
import type { Overview } from '../src/api'

// Exercise the browser without giving the demo server credentials. The same
// requests go through the two authenticated servers in TestHostedDelivery.
async function draft(page: Page, local: boolean, singlePilot = false) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption('0')
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
  const o: Overview = await (await page.request.get('/v1/overview')).json()
  if (singlePilot) {
    o.workspace.singlePilot = true
    o.missions = []
  }
  const snapshot = o.sources[0].id
  const destination = {
    repository: 'orbit/entry',
    issue: 47,
    base: 'main',
    repairLimit: 2,
    snapshot,
  }
  const routes = local
    ? {}
    : { lead: 'openai/test', reviewer: 'anthropic/reader', builder: 'openai/next' }
  await page.route('**/v1/overview', (r) =>
    r.fulfill({
      json: { ...o, device: local, routes, verifiable: [snapshot], destination, publishing: true },
    }),
  )
  const previews: unknown[] = []
  const sends: { body: string; key: string }[] = []
  let stale = false
  let differentWorkspace = false
  let omissionMismatch = false
  let allowanceMismatch = false
  await page.route('**/v1/workspaces/product/mission-preview', (r) => {
    const q = r.request().postDataJSON()
    expect(r.request().headers()['x-ensemble-view']).toBe(
      [o.tenant, o.workspace.id, o.actor.id, o.actor.role].join('/'),
    )
    previews.push(q)
    const at = new Date().toISOString()
    const shared = {
      pool: 1,
      requestsLeft: 42,
      tokensLeft: 780000,
      concurrentLeft: 3,
      tokens: 16384,
    }
    return r.fulfill({
      json: {
        id: 'a'.repeat(64),
        singlePilot,
        at,
        pilot: q.publish
          ? {
              previewId: 'a'.repeat(64),
              at,
              scope: {
                tenant: o.tenant,
                space: differentWorkspace ? 'elsewhere' : o.workspace.id,
                ignore: 'private-actor',
              },
              snapshot,
              budget: q.budget,
              ownerChecksRequired: true,
              singlePilot: allowanceMismatch ? undefined : singlePilot,
              requireEachFile: omissionMismatch ? undefined : true,
              binding: 'b'.repeat(64),
              sourceReview: 'd'.repeat(64),
              goal: 'Make onboarding better.',
              actor: 'private-actor',
            }
          : undefined,
        mode: q.mode,
        snapshot,
        base: '3a'.repeat(20),
        files: 5,
        source: 'Orbit signup',
        deliverable: q.deliverable,
        budget: q.budget ?? 5000000,
        workspaceRemaining: 12345000,
        slots: 2,
        availableSlots: 1,
        recentProcesses: 3,
        checkinSeconds: 30,
        leadStatus: local ? 'fits' : 'account_review',
        leadReserve: local ? 0 : 250001,
        localCalls: local ? 96 : undefined,
        routes: local
          ? [{ ...shared, role: 'device', provider: 'local/ensemble-qwen3-4b', price: 0 }]
          : [
              { ...shared, role: 'lead', provider: routes.lead, price: 250001, review: true },
              { ...shared, role: 'builder', provider: routes.builder, price: 500000 },
              { ...shared, role: 'reviewer', pool: 2, provider: routes.reviewer, price: 120000 },
            ],
        forum: q.forum,
        waitForOwner: false,
        publish: q.publish,
        assignFiles: q.publish,
        requireHoldout: q.publish,
        requireEachFile: q.publish || undefined,
        destination: q.publish
          ? {
              ...destination,
              issue: stale ? 49 : 47,
              repairLimit: q.repairLimit ?? 0,
              files: ['src/invite.js', 'src/continue.js'],
            }
          : undefined,
      },
    })
  })
  await page.route('**/v1/workspaces/product/missions', (r) => {
    sends.push({ body: r.request().postData()!, key: r.request().headers()['idempotency-key'] })
    return sends.length === 1 ? r.abort('failed') : r.fulfill({ json: { id: 'mission_checked' } })
  })
  await page.reload()
  await page.getByLabel('Mission goal').fill('Make onboarding better.')
  if (!singlePilot) {
    await page.getByRole('button', { name: 'Practice run' }).click()
    await page.getByLabel('Execution').selectOption(local ? 'device' : 'connected')
  } else {
    await expect(page.getByRole('button', { name: 'Check limits' })).toBeDisabled()
    await expect(page.getByLabel('Open a pull request against')).not.toBeChecked()
    await expect(page.getByLabel('Execution')).toHaveValue('connected')
    await expect(page.getByLabel('Execution')).toBeDisabled()
    await expect(page.getByLabel('Product source')).toBeDisabled()
    await expect(page.getByLabel('Wait for my answer')).toHaveCount(0)
  }
  if (!local) {
    await page.getByLabel('Open a pull request against').check()
    await page.getByLabel('Follow-up commits').selectOption('1')
  }
  return {
    previews,
    sends,
    omitAllowance: () => {
      allowanceMismatch = true
    },
    omitCheck: () => {
      omissionMismatch = true
    },
    wrongScope: () => {
      differentWorkspace = true
    },
    stale: (v: boolean) => {
      stale = v
    },
  }
}

for (const [width, local] of [
  [375, true],
  [375, false],
  [1440, false],
] as const) {
  test(`review ${local ? 'on-device' : 'connected'} launch limits and recover a submission at ${width}px`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height: 820 })
    const goal = await draft(page, local)
    const check = page.getByRole('button', { name: 'Check limits' })
    expect(goal.previews).toHaveLength(0)
    if (!local) {
      goal.stale(true)
      await check.click()
      await expect(
        page.getByText('The GitHub destination changed.', { exact: false }),
      ).toBeVisible()
      await expect(page.getByRole('dialog', { name: 'Mission check' })).toHaveCount(0)
      goal.stale(false)
    }
    await check.click()
    const modal = page.getByRole('dialog', { name: 'Mission check' })
    await expect(modal).toBeVisible()
    await expect(modal).toContainText('Orbit signup')
    await expect(modal).toContainText(local ? '96 calls' : '$0.250001')
    await expect(modal).toContainText(
      local ? 'first lead call fits' : 'An administrator needs to review',
    )
    await expect(modal).toContainText('1 of 2')
    await expect(modal).toContainText(local ? 'No GitHub writes' : 'CI corrections allowed · 1')
    const save = modal.getByRole('button', { name: 'Save launch receipt' })
    if (local) await expect(save).toHaveCount(0)
    else {
      const [download] = await Promise.all([page.waitForEvent('download'), save.click()])
      expect(download.suggestedFilename()).toBe('launch.json')
      const data = await readFile(await download.path(), 'utf8')
      const saved = JSON.parse(data)
      expect(Object.keys(saved).sort()).toEqual([
        'at',
        'binding',
        'budget',
        'ownerChecksRequired',
        'previewId',
        'requireEachFile',
        'scope',
        'snapshot',
        'sourceReview',
      ])
      expect(Object.keys(saved.scope).sort()).toEqual(['space', 'tenant'])
      expect(saved.scope.space).toBe('product')
      expect(saved.previewId).toBe('a'.repeat(64))
      expect(saved.ownerChecksRequired).toBe(true)
      expect(saved.requireEachFile).toBe(true)
      expect(data).not.toContain('private-actor')
      expect(data).not.toContain('Make onboarding better.')
      expect(goal.sends).toHaveLength(0)
    }
    await modal.getByText('Models and account limits').click()
    await expect(
      modal.getByText(local ? 'local/ensemble-qwen3-4b' : 'anthropic/reader', { exact: false }),
    ).toBeVisible()
    if (!local) {
      await expect(modal).toContainText('issue #47')
      await expect(modal).toContainText('leaves out one changed file at a time')
      await expect(modal).toContainText('Extra owner checks must pass before GitHub')
      await expect(modal).toContainText('src/invite.js, src/continue.js')
      await expect(modal).toContainText('Each builder can read and edit one assigned source file.')
      await expect(modal).toContainText('src/invite.js')
      await expect(modal.getByText(/Pool 1/)).toHaveCount(2)
    }
    expect(await modal.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThan(2)
    await modal.getByRole('button', { name: 'Back to draft' }).click()
    await expect(modal).toHaveCount(0)
    expect(goal.sends).toHaveLength(0)
    await check.click()
    await modal.getByRole('button', { name: 'Start checked mission' }).click()
    await expect(modal.getByRole('alert')).toContainText('could not be confirmed')
    await expect(save).toHaveCount(0)
    await modal.getByRole('button', { name: 'Back to draft' }).click()
    await page.getByRole('button', { name: 'Start mission', exact: true }).click()
    await modal.getByRole('button', { name: 'Retry submission' }).click()
    await expect(page).toHaveURL(/#mission\/mission_checked$/)
    expect(goal.previews).toHaveLength(local ? 2 : 3)
    expect(goal.sends).toHaveLength(2)
    expect(goal.sends[0].key).toBeTruthy()
    expect(goal.sends[0]).toEqual(goal.sends[1])
    expect(JSON.parse(goal.sends[0].body)).toEqual({
      ...(goal.previews.at(-1) as object),
      previewId: 'a'.repeat(64),
    })
  })
}
test('direct model launch still replays a lost request without a check', async ({ page }) => {
  const goal = await draft(page, false)
  const send = page.getByRole('button', { name: 'Start mission', exact: true })
  await send.click()
  await expect(page.getByRole('button', { name: 'Check limits' })).toBeDisabled()
  await send.click()
  await expect(page).toHaveURL(/#mission\/mission_checked$/)
  expect(goal.sends).toHaveLength(2)
  expect(goal.sends[0]).toEqual(goal.sends[1])
  expect(JSON.parse(goal.sends[0].body)).not.toHaveProperty('previewId')
  expect(goal.previews).toHaveLength(0)
})

test('a different workspace cannot supply the checked publication receipt', async ({ page }) => {
  const goal = await draft(page, false)
  goal.wrongScope()
  await page.getByRole('button', { name: 'Check limits' }).click()
  await expect(page.getByRole('alert')).toContainText('launch receipt differs')
  await expect(page.getByRole('dialog', { name: 'Mission check' })).toHaveCount(0)
  expect(goal.sends).toHaveLength(0)
})

test('pilot launch requires matching start limits on the receipt', async ({ page }) => {
  const goal = await draft(page, false, true)
  goal.omitAllowance()
  await page.getByLabel('Mission goal').press('Enter')
  await expect(page.getByRole('alert')).toContainText('launch receipt differs')
  await expect(page.getByRole('dialog', { name: 'Mission check' })).toHaveCount(0)
  expect(goal.sends).toHaveLength(0)
})

test('a receipt cannot silently drop the file check', async ({ page }) => {
  const goal = await draft(page, false)
  goal.omitCheck()
  await page.getByRole('button', { name: 'Check limits' }).click()
  await expect(page.getByRole('alert')).toContainText('launch receipt differs')
  await expect(page.getByRole('dialog', { name: 'Mission check' })).toHaveCount(0)
  expect(goal.sends).toHaveLength(0)
})

for (const width of [375, 1440])
  test('single pilot checks first and recovers a lost reply at ' + width, async ({ page }) => {
    await page.setViewportSize({ width, height: 820 })
    const goal = await draft(page, false, true)
    const modal = page.getByRole('dialog', { name: 'Mission check' })
    await expect(page.getByRole('button', { name: 'Start mission', exact: true })).toHaveCount(0)
    await page.getByLabel('Mission goal').press('Enter')
    await expect(modal).toContainText('One pilot mission.')
    const [download] = await Promise.all([
      page.waitForEvent('download'),
      modal.getByRole('button', { name: 'Save launch receipt' }).click(),
    ])
    const receipt = JSON.parse(await readFile(await download.path(), 'utf8'))
    expect(receipt.singlePilot).toBe(true)
    expect(goal.previews).toHaveLength(1)
    expect(goal.sends).toHaveLength(0)
    expect(await modal.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThan(2)
    await modal.getByRole('button', { name: 'Start checked mission' }).click()
    await expect(modal.getByRole('alert')).toContainText('could not be confirmed')
    await modal.getByRole('button', { name: 'Back to draft' }).click()
    await page.getByRole('button', { name: 'Review pilot launch' }).click()
    await modal.getByRole('button', { name: 'Retry submission' }).click()
    await expect(page).toHaveURL(/#mission\/mission_checked$/)
    expect(goal.sends).toHaveLength(2)
    expect(goal.sends[0]).toEqual(goal.sends[1])
    expect(JSON.parse(goal.sends[0].body).previewId).toBe('a'.repeat(64))
    expect(goal.previews).toHaveLength(1)
  })

test('a used pilot points to the original mission on each start surface', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption('0')
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
  const created = await page.request.post('/v1/workspaces/product/missions', {
    data: { goal: 'Pilot navigation example' },
    headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: new URL(page.url()).origin },
  })
  expect(created.status()).toBe(200)
  const { id } = await created.json()
  const overview: Overview = await (await page.request.get('/v1/overview')).json()
  overview.missions = overview.missions.filter((m) => m.id === id)
  expect(overview.missions).toHaveLength(1)
  overview.workspace.singlePilot = true
  await page.route('**/v1/overview', (r) => r.fulfill({ json: overview }))
  await page.reload()
  const original = page.getByRole('link', { name: 'Open the original mission' })
  await expect(original).toHaveAttribute('href', '#mission/' + id)
  await expect(page.getByLabel('Mission goal')).toHaveCount(0)
  await page.getByRole('button', { name: /Pilot mission/ }).click()
  const dlg = page.getByRole('dialog', { name: 'Pilot mission' })
  await expect(dlg.getByRole('link', { name: 'Open the original mission' })).toHaveAttribute(
    'href',
    '#mission/' + id,
  )
  await dlg.getByRole('button', { name: 'Close dialog' }).click()
  await page.getByRole('link', { name: 'Workspace', exact: true }).click()
  await expect(page.getByRole('link', { name: 'View the existing pilot' })).toHaveAttribute(
    'href',
    '#mission/' + id,
  )
})
