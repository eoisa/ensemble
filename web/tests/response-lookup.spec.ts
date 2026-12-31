import { test, expect, type Page } from '@playwright/test'
import { createHash } from 'node:crypto'

async function openHistory(page: Page, identity: number) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption(String(identity))
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
  if (identity === 1) {
    // The full history control is available after the first mission.
    const send = async (path: string, data: object) => {
      const r = await page.request.post('/v1/' + path, {
        data,
        headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: new URL(page.url()).origin },
      })
      expect(r.status(), await r.text()).toBe(200)
      return await r.json()
    }
    const mission = await send('workspaces/product/missions', {
      goal: 'Check the customer account fixture',
    })
    await send('missions/' + mission.id + '/commands', { action: 'pause' })
    await page.reload()
  }
  await page.getByRole('button', { name: 'Browse mission history' }).click()
  await expect(page.getByText('Mission history', { exact: true })).toBeVisible()
}

test('look up a model receipt without forwarding the raw response ID', async ({
  page,
  browser,
}) => {
  const member = await browser.newPage()
  await openHistory(member, 1)
  await expect(member.getByText('Trace a model response')).toHaveCount(0)
  await member.close()
  await openHistory(page, 0)
  const o = await (await page.request.get('/v1/overview')).json()
  const id = 'msg_Example.1'
  const responseSHA256 = createHash('sha256').update(id).digest('hex')
  const button = page.getByRole('button', { name: 'Trace a model response' })
  await button.click()
  const box = page.getByRole('region', { name: 'Model response lookup' })
  const field = box.getByLabel('Model response ID')
  await field.fill('invalid value')
  await box.getByRole('button', { name: 'Find receipt' }).click()
  await expect(box.getByText(/Do not enter credentials/)).toBeVisible()
  await field.fill(id)
  await box.getByRole('button', { name: 'Find receipt' }).click()
  await expect(box.getByText(/No accessible receipt/)).toBeVisible()
  await expect(field).toHaveValue('')
  let sent = 0
  await page.route('**/v1/workspaces/*/model-response', async (route) => {
    const r = route.request()
    expect(r.method()).toBe('POST')
    expect(r.url()).not.toContain(id)
    expect(r.postDataJSON()).toEqual({ provider: 'anthropic', responseSHA256 })
    const m = {
      mission: 'mission_example',
      owner: 'alex',
      revision: 2,
      account: 'a'.repeat(64),
      model: 'demo-claude',
      issued: new Date().toISOString(),
      input: 614,
      output: 22,
      expired: false,
      reservedMicros: 22000,
      chargedMicros: 3401,
      requestSHA256: 'e'.repeat(64),
      chain: [
        { role: 'lead', id: 'lead' },
        { role: 'reviewer', id: 'check' },
      ],
    }
    sent++
    await route.fulfill({
      json: {
        scope: { tenant: sent === 1 ? o.tenant : 'different', space: o.workspace.id },
        provider: 'anthropic',
        responseSHA256,
        multiple: true,
        more: false,
        matches: [
          { ...m, attempt: 'a1' },
          { ...m, attempt: 'a2' },
        ],
      },
    })
  })
  await box.getByLabel('Response provider').selectOption('anthropic')
  await field.fill(id)
  await box.getByRole('button', { name: 'Find receipt' }).click()
  await expect(box.getByText(/Multiple attempts/)).toBeVisible()
  await expect(box.getByText(/0.003401 USD/)).toHaveCount(2)
  await box.getByText('Account and request details').first().click()
  await expect(box.getByText('e'.repeat(64)).first()).toBeVisible()
  for (const width of [375, 1440]) {
    await page.setViewportSize({ width, height: 820 })
    expect(await box.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThan(2)
  }
  await field.fill(id)
  await expect(box.getByText(/0.003401 USD/)).toHaveCount(0)
  await box.getByRole('button', { name: 'Find receipt' }).click()
  await expect(box.getByText(/No accessible receipt/)).toBeVisible()
  await button.click()
  await expect(field).toHaveCount(0)
  expect(sent).toBe(2)
})
