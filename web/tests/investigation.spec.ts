import { test, expect } from '@playwright/test'
import type { Detail, Overview } from '../src/api'

// The normal browser server owns no model credentials. Exercise the dialog
// against the same delivered shape for the connected and on-device modes.
// See TestInvestigateThroughTwoAPIs and make pilot-investigate for dispatch.
for (const width of [375, 1440]) {
  const local = width === 375
  test(`review a separate follow-up with ${local ? 'local' : 'connected'} models at ${width}px`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height: 820 })
    await page.goto('/')
    await page.getByLabel('Demo identity').selectOption('0')
    await page.getByRole('button', { name: 'Continue' }).click()
    await expect(page.getByText('Recent missions')).toBeVisible()
    const o: Overview = await (await page.request.get('/v1/overview')).json()
    const created = await page.request.post('/v1/workspaces/product/missions', {
      data: { goal: 'Review the signup flow' },
      headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: 'http://127.0.0.1:7312' },
    })
    expect(created.status()).toBe(200)
    const { id } = await created.json()
    const url = '/v1/missions/' + id
    const base: Detail = await (await page.request.get(url)).json()
    const mission = {
      ...base.mission,
      state: 'delivered',
      revision: 2,
      generation: 4,
      deliverable: 'report',
      result: 'Private decision text stays in the original conversation.',
      mode: local ? 'local' : 'connected',
      localModel: local ? 'ensemble-qwen3-4b' : undefined,
      baseBudget: 2500000,
      budget: 8000000,
      spent: 1000,
      held: 0,
    }
    const prior: Detail = {
      ...base,
      mission,
      counts: { total: 1, ready: 0, leased: 0, accepted: 1 },
      effects: [],
      expenses: [],
      messages: [],
    }
    const next = 'mission_' + crypto.randomUUID().replaceAll('-', '')
    const ref = { id, revision: 2, generation: 4 }
    const question = 'Which step failed after sign-in?'
    const child: Detail = {
      ...prior,
      mission: {
        ...mission,
        id: next,
        revision: 1,
        generation: 1,
        goal: question,
        investigationOf: ref,
      },
    }
    const submits: { body: string; key: string }[] = []
    await page.route('**/v1/overview', (r) =>
      r.fulfill({
        json: {
          ...o,
          device: local,
          routes: local
            ? {}
            : { lead: 'openai/primary', researcher: 'anthropic/reader', builder: 'unavailable' },
        },
      }),
    )
    await page.route('**' + url, (r) => r.fulfill({ json: prior }))
    await page.route('**/v1/missions/' + next, (r) => r.fulfill({ json: child }))
    await page.route('**/v1/workspaces/product/missions', (r) => {
      submits.push({
        body: r.request().postData() ?? '',
        key: r.request().headers()['idempotency-key'],
      })
      if (submits.length === 1)
        return r.fulfill({ status: 503, json: { error: 'No response on the first attempt' } })
      prior.messages.push({
        id: 'msg_link',
        kind: 'investigation',
        revision: 2,
        author: o.actor.id,
        at: mission.updated,
        text: 'Requested a separate report on the original snapshot.',
        investigation: next,
      })
      return r.fulfill({ json: { id: next, state: 'running' } })
    })
    await page.goto('/#mission/' + id)
    await page.reload()
    const open = page.getByRole('button', { name: 'New investigation' })
    const input = page.getByLabel('Question for the lead')
    await input.fill(question)
    await open.click()
    const modal = page.getByRole('dialog', { name: 'Investigate a new question' })
    const draft = modal.getByLabel('Question for the new team')
    await expect(draft).toHaveValue(question)
    await expect(modal).toContainText('original snapshot')
    await modal.getByRole('button', { name: 'Cancel' }).click()
    await expect(input).toHaveValue(question)
    expect(submits).toHaveLength(0)
    await open.click()
    const send = modal.getByRole('button', {
      name: local ? 'Start local report' : 'Start paid report',
    })
    if (!local) {
      await expect(modal).toContainText('anthropic/reader')
      await expect(modal).not.toContainText('unavailable')
      await expect(send).toBeDisabled()
      const cost = modal.getByLabel('New spending limit in USD')
      for (const value of ['2.500001', '1e-1', '0', '0.0000001', '-1', '8']) {
        await cost.fill(value)
        await expect(send).toBeDisabled()
      }
      await cost.fill('1.234567')
    }
    await expect(send).toBeEnabled()
    await expect
      .poll(() => page.evaluate(() => document.documentElement.scrollWidth))
      .toBeLessThanOrEqual(width)
    await send.click()
    await expect(modal.getByRole('alert')).toBeVisible()
    await send.click()
    const original = page.getByRole('link', { name: 'Original mission' })
    await expect(original).toBeVisible()
    expect(submits).toHaveLength(2)
    expect(submits[0].key).toBeTruthy()
    expect(submits[1]).toEqual(submits[0])
    expect(JSON.parse(submits[0].body)).toEqual({
      goal: question,
      mode: mission.mode,
      snapshot: mission.snapshot,
      deliverable: 'report',
      ...(local ? { localModel: mission.localModel } : {}),
      budget: local ? 2500000 : 1234567,
      investigationOf: ref,
    })
    await original.click()
    await page.getByRole('link', { name: 'Open investigation' }).click()
    await expect(original).toBeVisible()
    await expect
      .poll(() => page.evaluate(() => document.documentElement.scrollWidth))
      .toBeLessThanOrEqual(width)
    expect(await page.pageErrors()).toEqual([])
  })
}
