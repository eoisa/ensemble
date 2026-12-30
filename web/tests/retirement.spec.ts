import { expect, test } from '@playwright/test'
import type { Page } from '@playwright/test'

async function open(page: Page, identity = '0', mobile = false) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption(identity)
  await page.getByRole('button', { name: 'Continue' }).click()
  if (mobile) await page.getByRole('button', { name: 'Menu', exact: true }).click()
  await page.getByRole('link', { name: 'Workspace', exact: true }).click()
}

test('retirement needs explicit authorization and stays reversible until offline review', async ({
  page,
  browser,
}) => {
  await page.setViewportSize({ width: 375, height: 812 })
  await open(page, '0', true)
  const { tenant, workspace } = await (await page.request.get('/v1/overview')).json()
  const member = await browser.newPage()
  await open(member, '1')
  const region = page.getByRole('region', { name: 'Workspace retirement' })
  await expect(region).toHaveCount(0)
  await page.getByRole('button', { name: 'Pause all work' }).click()
  await expect(member.getByText('Workspace paused.', { exact: false })).toBeVisible()
  await expect(member.getByRole('region', { name: 'Workspace retirement' })).toHaveCount(0)
  await region.getByRole('button', { name: 'Review retirement' }).click()
  const dialog = page.getByRole('dialog', { name: 'Authorize workspace retirement?' })
  const authorize = dialog.getByRole('button', { name: 'Authorize offline removal' })
  const identity = dialog.getByLabel(/Type .* to confirm/)
  await expect(authorize).toBeDisabled()
  await dialog.getByLabel(/Customer request reference/).fill('example-04')
  await identity.fill('another/' + workspace.id)
  await expect(authorize).toBeDisabled()
  await identity.fill(tenant + '/' + workspace.id)
  await authorize.click()
  await expect(region.getByText('example-04', { exact: true })).toBeVisible()
  await expect(region.getByText(/Awaiting offline review/)).toBeVisible()
  await expect(member.getByText('example-04', { exact: true })).toHaveCount(0)
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
  await page.reload()
  await region.getByRole('button', { name: 'Withdraw retirement request' }).click()
  await expect(region.getByText('Previous request withdrawn.')).toBeVisible()
  await page.getByRole('button', { name: 'Reopen workspace' }).click()
  await page.getByLabel('Reason').fill('Review withdrawn')
  await page.getByRole('button', { name: 'Confirm reopen' }).click()
  await expect(page.getByRole('button', { name: 'Pause all work' })).toBeVisible()
  await expect(region).toHaveCount(0)
  expect(await page.pageErrors()).toEqual([])
  await member.close()
})
