import { test, expect } from '@playwright/test'

for (const width of [320, 390, 1440]) {
  test(`review a question before sending it at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 810 })
    await page.goto('/')
    await page.getByLabel('Demo identity').selectOption('0')
    await page.getByRole('button', { name: 'Continue' }).click()
    await expect(page.getByText('Recent missions')).toBeVisible()
    const create = async (waitForOwner: boolean) => {
      const response = await page.request.post('/v1/workspaces/product/missions', {
        data: { goal: 'Make onboarding better.', waitForOwner },
        headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: new URL(page.url()).origin },
      })
      expect(response.status(), await response.text()).toBe(200)
      const { id } = await response.json()
      await page.goto('/#mission/' + id)
      return id
    }
    const id = await create(true)
    const writes: string[] = []
    page.on('request', (r) => {
      if (r.method() === 'POST' && r.url().includes('/v1/missions/')) writes.push(r.url())
    })
    const picker = page.getByRole('button', { name: 'Suggested questions', exact: true })
    const dialog = page.getByRole('dialog', { name: 'Suggested questions' })
    const field = page.getByLabel('Question for the lead')
    const ask = page.getByRole('button', { name: 'Ask lead', exact: true })
    await picker.click()
    await expect(dialog.getByText('What do you need from me?')).toBeVisible()
    await expect(dialog.getByText('Did we meet the target in the planned window?')).toHaveCount(0)
    await expect(dialog).toContainText('workspace conversation')
    await expect(dialog.getByText('How much work is left?')).toBeVisible()
    expect(await dialog.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1)
    await page.keyboard.press('Escape')
    await expect(dialog).toHaveCount(0)
    await expect(field).toHaveValue('')
    await picker.click()
    await dialog.getByText('How much work is left?').click()
    await expect(field).toHaveValue('How much work is left?')
    await expect(field).toBeFocused()
    await expect(picker).toHaveCount(0)
    await field.fill('How much work is left on this mission?')
    await expect(picker).toHaveCount(0)
    expect(writes).toEqual([])
    await ask.click()
    const answer = page.locator('.bubble').filter({ hasText: 'From mission records' }).last()
    await expect(answer).toContainText('Revision 1 is blocked.')
    await expect(picker).toBeVisible()
    expect(writes).toEqual([new URL('/v1/missions/' + id + '/questions', page.url()).href])
    const unchanged = await (await page.request.get('/v1/missions/' + id)).json()
    expect(unchanged.mission.state).toBe('blocked')
    expect(unchanged.counts.total).toBe(0)
    await picker.click()
    const done = await create(false)
    await expect(page.getByRole('figure', { name: 'Verified edit' })).toBeVisible({
      timeout: 20000,
    })
    await expect(dialog).toHaveCount(0)
    await picker.click()
    await expect(dialog.getByText('How much work is left?')).toHaveCount(0)
    await expect(dialog.getByText('What did you assume and why?')).toBeVisible()
    await dialog.getByText('How much have we spent and reserved?').click()
    await expect(field).toBeFocused()
    await field.press('Enter')
    await expect(answer).toContainText('remaining mission budget')
    expect(writes.at(-1)).toBe(new URL('/v1/missions/' + done + '/questions', page.url()).href)
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    )
    expect((await page.pageErrors()).map((e) => e.message)).toEqual([])
  })
}
