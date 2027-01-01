import { test, expect, type Page } from '@playwright/test'

async function open(page: Page, identity: number) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption(String(identity))
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
  const overview = await (await page.request.get('/v1/overview')).json()
  expect(overview.actor.role).toBe(
    identity === 3 ? 'admin' : identity === 4 ? 'member' : 'security',
  )
  const res = await page.request.post('/v1/workspaces/product/missions', {
    data: { goal: 'Make onboarding better.' },
    headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: new URL(page.url()).origin },
  })
  expect(res.status()).toBe(200)
  const id = (await res.json()).id
  await page.goto('/#mission/' + id)
  await expect(page.getByText('Practice run complete')).toBeVisible({ timeout: 20000 })
  const detail = await (await page.request.get('/v1/missions/' + id)).json()
  const mission = { ...detail.mission, mode: 'connected', state: 'delivered', spent: 2670, held: 0 }
  const route = '/v1/missions/' + id
  await page.route('**' + route, (r) => r.fulfill({ json: { ...detail, mission } }))
  let reads = 0
  const account = {
    firstReservation: '2026-01-02T03:04:05Z',
    lastReservation: '2026-01-02T03:04:06Z',
    receipts: 1,
    input: 800,
    output: 30,
    zeroUsage: 0,
    unverified: 0,
    unverifiedMicros: 0,
    repeatedReferences: 0,
    held: 0,
    unknown: 0,
    heldMicros: 0,
  }
  await page.route('**' + route + '/account-usage', (r) => {
    expect(r.request().method()).toBe('GET')
    reads++
    const unverified = reads === 3
    return r.fulfill({
      json: {
        mission: id,
        revision: mission.revision,
        generation: mission.generation,
        state: mission.state,
        spentMicros: reads === 1 ? 2600 : 2670,
        heldMicros: 0,
        unpricedAttempts: 5,
        comparable: !unverified,
        ledgerSHA256: 'e'.repeat(64),
        accounts: [
          { ...account, provider: 'anthropic', account: 'a'.repeat(64), chargedMicros: 1780 },
          {
            ...account,
            provider: 'openai',
            account: 'b'.repeat(64),
            chargedMicros: 890,
            ...(unverified
              ? { unverified: 1, unverifiedMicros: 890, input: 0, output: 0, receipts: 0 }
              : {}),
          },
        ],
      },
    })
  })
  await page.reload()
  await page.getByLabel('Mission information').click()
  await page.getByRole('button', { name: 'View ledger' }).click()
  const dialog = page.getByRole('dialog', { name: 'Mission ledger' })
  await expect(dialog).toBeVisible()
  return { dialog, reads: () => reads, id }
}

for (const width of [375, 1440]) {
  test('check model charges before comparing a statement at ' + width + 'px', async ({ page }) => {
    await page.setViewportSize({ width, height: 820 })
    const { dialog, reads, id } = await open(page, 3)
    expect(reads()).toBe(0)
    await dialog.getByRole('button', { name: 'Review model accounts' }).click()
    await expect(dialog.getByRole('alert')).toContainText('match the current mission')
    await expect(dialog.getByText('Ledger SHA-256')).toHaveCount(0)
    const refresh = dialog.getByRole('button', { name: 'Refresh totals' })
    await refresh.click()
    await expect(dialog.getByText('Ledger SHA-256')).toBeVisible()
    await expect(dialog.getByRole('region', { name: 'openai account' })).toContainText('$0.00089')
    await expect(dialog.getByRole('region', { name: 'anthropic account' })).toContainText(
      '800 in · 30 out',
    )
    await expect(dialog.getByText('ensemble usage ' + id, { exact: false })).toBeVisible()
    expect(await dialog.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThan(2)
    await refresh.click()
    await expect(dialog.getByText(/without a verified receipt/)).toBeVisible()
    await expect(dialog.getByText(/ensemble usage /)).toHaveCount(0)
    await dialog.getByRole('button', { name: 'Hide model accounts' }).click()
    await expect(dialog.getByText('Ledger SHA-256')).toHaveCount(0)
    expect(reads()).toBe(3)
  })
}
for (const [identity, width] of [
  [4, 1440],
  [4, 375],
  [5, 375],
]) {
  test(
    'an unprivileged user never requests the account report for role ' + identity + ' at ' + width,
    async ({ page }) => {
      await page.setViewportSize({ width, height: 820 })
      const { dialog, reads } = await open(page, identity)
      await expect(dialog.getByRole('button', { name: 'Review model accounts' })).toHaveCount(0)
      expect(reads()).toBe(0)
    },
  )
}
