import { test, expect, type Page } from '@playwright/test'

// Use deterministic ledger rows in the browser. The service tests below
// the UI exercise actual reservations through two HTTP handlers.
async function review(page: Page, identity: number) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption(String(identity))
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
  const r = await page.request.post('/v1/workspaces/product/missions', {
    data: { goal: 'Make onboarding better.' },
    headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: 'http://127.0.0.1:7312' },
  })
  expect(r.status()).toBe(200)
  const id = (await r.json()).id
  await page.goto('/#mission/' + id)
  await expect(page.getByText('Practice run complete')).toBeVisible({ timeout: 15000 })
  const detail = await (await page.request.get('/v1/missions/' + id)).json()
  const entries = Array.from({ length: 14 }, (_, n) => ({
    attempt: 'attempt_' + n,
    provider: n % 2 ? 'openai/a' : 'anthropic/b',
    reserved: n === 0 ? 1000001 : 100000,
    account: (n % 2 ? 'a' : 'b').repeat(64),
    at: '2026-01-02T03:04:05Z',
    revision: 1,
  }))
  const expenses = entries.map((e) => ({
    ...e,
    id: e.attempt,
    task: detail.tasks[0].id,
    state: 'unknown',
    charged: 0,
  }))
  const maximum = 2300001
  const receipt = {
    entries,
    maximum,
    digest: 'd'.repeat(64),
    count: entries.length,
    mission: id,
    revision: 1,
    generation: 2,
    more: false,
  }
  const actions: { [key: string]: unknown }[] = []
  let response: 'stale' | 'success' | 'invalid' = 'stale'
  await page.route('**/v1/missions/' + id, (route) =>
    route.fulfill({
      json: {
        ...detail,
        expenses,
        mission: {
          ...detail.mission,
          state: 'paused',
          revision: 1,
          generation: 2,
          held: maximum,
          spent: 700000,
        },
      },
    }),
  )
  await page.route('**/v1/missions/' + id + '/expense-review', (route) => {
    if (route.request().method() === 'GET')
      return route.fulfill({ json: response === 'invalid' ? { ...receipt, count: 100 } : receipt })
    actions.push(route.request().postDataJSON())
    return response === 'success'
      ? route.fulfill({ json: { id: receipt.digest, state: 'settled' } })
      : route.fulfill({ status: 409, json: { error: 'changed' } })
  })
  await page.reload()
  await page.getByRole('button', { name: 'Review holds', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: 'Mission ledger' })
  return {
    dialog,
    actions,
    set: (v: typeof response) => {
      response = v
    },
  }
}

for (const width of [375, 1440])
  test(
    'review each reservation and require the exact maximum at ' + width + 'px',
    async ({ page }) => {
      await page.setViewportSize({ width, height: 820 })
      const { dialog, actions, set } = await review(page, 3)
      const open = dialog.getByRole('button', { name: 'Review unresolved calls together' })
      await open.click()
      await expect(dialog).toContainText('Spent after confirmation')
      await expect(dialog).toContainText('$3.000001')
      await expect(dialog).toContainText('openai/a')
      await expect(dialog).toContainText('anthropic/b')
      await dialog.getByText('Inspect all 14 attempts').click()
      await expect(dialog.getByText('attempt_0', { exact: true })).toBeVisible()
      await dialog.getByRole('button', { name: 'Next', exact: true }).click()
      await expect(dialog.getByText('attempt_13', { exact: true })).toBeVisible()
      await expect
        .poll(() => dialog.evaluate((e) => e.scrollWidth - e.clientWidth))
        .toBeLessThanOrEqual(1)
      const approve = dialog.getByRole('button', { name: 'Record $2.300001 as spent' })
      const total = dialog.getByLabel('Confirm total in USD')
      const note = dialog.getByLabel('Review note')
      await total.fill('2.300001')
      await expect(approve).toBeDisabled()
      await note.fill('Verified export')
      for (const wrong of ['2.30', '-2.300001', '2.3000011', '2300001e-6', '2.300002', '']) {
        await total.fill(wrong)
        await expect(approve).toBeDisabled()
      }
      await total.fill('2.300001')
      await expect(approve).toBeEnabled()
      await dialog.getByRole('button', { name: 'Back to ledger' }).click()
      await open.click()
      await expect(note).toHaveValue('')
      await expect(total).toHaveValue('')
      expect(actions).toHaveLength(0)
      await note.fill('Verified export')
      await total.fill('2.300001')
      await approve.click()
      await expect(page.getByText(/Couldn’t confirm the group/)).toBeVisible()
      expect(actions).toEqual([
        {
          generation: 2,
          revision: 1,
          reason: 'Verified export',
          count: 14,
          maximum: 2300001,
          digest: 'd'.repeat(64),
          acceptMaximum: true,
        },
      ])
      set('invalid')
      await page.getByRole('button', { name: 'Review holds', exact: true }).click()
      await open.click()
      await expect(dialog.getByRole('alert')).toContainText('unavailable')
      await expect(approve).toHaveCount(0)
      await dialog.getByRole('button', { name: 'Back to ledger' }).click()
      set('success')
      await open.click()
      await note.fill('Verified again')
      await total.fill('2.300001')
      await approve.click()
      await expect(dialog).toHaveCount(0)
      expect(actions).toHaveLength(2)
      expect(await page.pageErrors()).toEqual([])
    },
  )

test('ordinary members cannot approve a group of reservations', async ({ page }) => {
  const { dialog, actions } = await review(page, 4)
  await expect(dialog).toBeVisible()
  await expect(
    dialog.getByRole('button', { name: 'Review unresolved calls together' }),
  ).toHaveCount(0)
  expect(actions).toHaveLength(0)
})
