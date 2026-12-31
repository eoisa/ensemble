import { test, expect } from '@playwright/test'

for (const width of [375, 1440]) {
  test(`ask what remains without changing a waiting or finished run at ${width}px`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height: 820 })
    await page.goto('/')
    await page.getByLabel('Demo identity').selectOption('0')
    await page.getByRole('button', { name: 'Continue' }).click()
    await expect(page.getByText('Recent missions')).toBeVisible()
    async function create(waitForOwner: boolean) {
      const r = await page.request.post('/v1/workspaces/product/missions', {
        data: { goal: 'Make onboarding better.', waitForOwner },
        headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: new URL(page.url()).origin },
      })
      expect(r.status(), await r.text()).toBe(200)
      const { id } = await r.json()
      await page.goto('/#mission/' + id)
      return id
    }
    const id = await create(true)
    const field = page.getByLabel('Question for the lead')
    const ask = page.getByRole('button', { name: 'Ask lead', exact: true })
    const answer = page.locator('.bubble').filter({ hasText: 'From mission records' }).last()
    await expect(page.getByText('Owner instruction · Waiting for the owner')).toBeVisible()
    await field.fill('Resume. How much more work would you estimate needs to be done?')
    await ask.click()
    await expect(answer).toContainText('Revision 1 is blocked.')
    await expect(answer).toContainText('No action was taken.')
    await expect(answer).not.toContainText('checking would take')
    const after = await (await page.request.get('/v1/missions/' + id)).json()
    expect(after.mission.state).toBe('blocked')
    expect(after.counts.total).toBe(0)
    const done = await create(false)
    await expect(page.getByRole('figure', { name: 'Verified edit' })).toBeVisible({
      timeout: 20000,
    })
    await field.fill('What work is left?')
    await field.press('Enter')
    await expect(answer).toContainText('The requested delivery is complete.')
    await expect(answer).toContainText('No GitHub writes were sent.')
    await expect(answer).not.toContainText('remaining mission budget')
    expect((await (await page.request.get('/v1/missions/' + done)).json()).mission.state).toBe(
      'delivered',
    )
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    )
    expect((await page.pageErrors()).map((e) => e.message)).toEqual([])
  })
}
