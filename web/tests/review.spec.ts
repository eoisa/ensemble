import { test, expect, type Page } from '@playwright/test'

async function login(page: Page, identity: number) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption(String(identity))
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
}

async function submit(page: Page, path: string, data: object) {
  const r = await page.request.post('/v1/' + path, {
    data,
    headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: 'http://127.0.0.1:7312' },
  })
  expect(r.status(), await r.text()).toBe(200)
  return (await r.json()).id as string
}

test('disputed team finding, independent check and reviewed sharing', async ({ page }) => {
  await login(page, 3)
  await page.getByRole('button', { name: 'Make onboarding better' }).click()
  await page.getByRole('button', { name: 'Practice run', exact: true }).click()
  await page.getByLabel('Open a team thread').check()
  await page.getByLabel('Discussions to include').selectOption('team')
  await page.getByRole('button', { name: 'Start mission' }).click()
  await expect(page.getByText('Practice run complete')).toBeVisible({ timeout: 15000 })
  await page.getByRole('link', { name: 'Team thread' }).click()
  const original = page.locator('.post').filter({ hasText: 'Activation baseline' }).first()
  const share = original.getByRole('button', { name: 'Share across missions' })
  await expect(share).toBeDisabled()
  await original.getByRole('button', { name: 'Open challenge' }).click()
  const dialog = page.getByRole('dialog', { name: 'Source history' })
  await expect(dialog.getByRole('region', { name: 'Related independent check' })).toContainText(
    '8/8 denied correctly',
  )
  await expect(dialog).toContainText('activation gap alone')
  await dialog.getByRole('button', { name: 'Review challenge' }).click()
  await dialog
    .getByLabel('Reason for the decision')
    .fill('Use the counts as sample evidence only. The test verifies the sign-in fix.')
  await dialog.getByLabel(/Cite the independent check/).check()
  await dialog.getByRole('button', { name: 'Record response' }).click()
  await expect(dialog).toContainText('Cited the independent check')
  await dialog.getByLabel('Open only').check()
  await expect(dialog).toContainText('No open challenges')
  await dialog.getByLabel('Close dialog').click()
  await expect(original.getByRole('button', { name: 'Challenge answered' })).toBeVisible()
  await expect(share).toBeEnabled()
  await share.click()
  await expect(page.getByRole('dialog', { name: 'Share across missions' })).toContainText(
    'All routes, including GitHub',
  )
  await page.getByLabel('Reason').fill('The counts apply to this sample.')
  await page.getByRole('button', { name: 'Share finding' }).click()
  await expect(original).toContainText('Agent eligible')
  const reply = page.locator('.post').filter({ hasText: 'Use the counts as sample evidence only.' })
  await reply.getByRole('button', { name: 'Source history' }).click()
  await expect(dialog).toContainText('1 original post · 2 citations')
  await dialog.locator('summary').click()
  await expect(dialog.locator('.citations button')).toHaveCount(2)
  await page.setViewportSize({ width: 375, height: 720 })
  expect(await dialog.evaluate((d) => d.scrollWidth <= d.clientWidth + 1)).toBe(true)
  await dialog.locator('.citations button').filter({ hasText: 'Original' }).first().click()
  await expect(dialog).toContainText('Cited the independent check')
  await dialog.getByRole('button', { name: 'Previous post' }).click()
  await expect(dialog).toContainText('1 original post · 2 citations')
  expect(await page.pageErrors()).toEqual([])
})

test('private challenges are hidden immediately after access is removed', async ({
  page,
  browser,
}) => {
  const member = await browser.newPage()
  await Promise.all([login(page, 3), login(member, 4)])
  const th = await submit(page, 'workspaces/product/threads', {
    title: 'Restricted finding',
    private: true,
    members: ['sam'],
  })
  const source = await submit(page, 'threads/' + th + '/posts', {
    intent: 'finding',
    text: 'Sensitive observation',
  })
  await member.goto('/#forum/' + th)
  await member.getByRole('button', { name: 'Challenge', exact: true }).click()
  await member.getByLabel('Forum post').fill('Restricted disagreement')
  await member.getByLabel('Post message').click()
  const button = member.getByRole('button', { name: 'Open challenge' })
  await button.click()
  const dialog = member.getByRole('dialog', { name: 'Source history' })
  await expect(dialog).toContainText('Restricted disagreement')
  await expect(dialog.getByRole('button', { name: 'Withdraw challenge' })).toBeVisible()
  await expect(dialog.getByRole('button', { name: 'Review challenge' })).toHaveCount(0)
  await page.goto('/#forum/' + th)
  await page.getByRole('button', { name: 'Access', exact: true }).click()
  await page.getByRole('button', { name: 'Remove', exact: true }).click()
  await expect(dialog).toHaveCount(0)
  await expect(member.locator('body')).not.toContainText('Restricted disagreement')
  const missing = await member.request.post('/v1/workspaces/product/claim', {
    data: { post: source },
    headers: { Origin: 'http://127.0.0.1:7312' },
  })
  expect(missing.status()).toBe(404)
  expect(await missing.text()).not.toContain('Sensitive observation')
  expect(await member.pageErrors()).toEqual([])
  await member.close()
})
