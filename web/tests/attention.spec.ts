import { test, expect } from '@playwright/test'
import type { Page } from '@playwright/test'

async function open(page: Page, identity: string) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption(identity)
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
}

test('personal review queue keeps approvals separate from routine pauses', async ({
  page,
  browser,
}) => {
  await open(page, '0')
  const goal = 'Make onboarding better · queue ' + Date.now()
  await page.getByLabel('Mission goal').fill(goal)
  await page.getByRole('button', { name: 'Start mission' }).click()
  await page.getByRole('button', { name: 'Pause', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Resume' })).toBeVisible()
  const assignments = page.getByLabel('Assignment state')
  await assignments.selectOption('cancelled')
  await expect(page.locator('.teamPanel .taskItem')).toHaveCount(0)
  await assignments.selectOption('')
  await expect(page.locator('.teamPanel .taskItem').first()).toBeVisible()
  await page.getByLabel('Adjust limits').click()
  await page.getByLabel('What will the increase accomplish?').fill('Compare onboarding options')
  await page.getByRole('button', { name: 'Request increase' }).click()
  await expect(page.getByRole('button', { name: 'Approve increase' })).toBeVisible()
  const queue = page.getByRole('link', { name: /Review queue/ })
  await expect(queue.getByRole('img', { name: 'Review needed' })).toBeVisible()
  await queue.click()
  const list = page.getByRole('main')
  const row = list.getByRole('link', { name: goal })
  await expect(row).toContainText('final request expires')
  const other = await browser.newPage()
  await open(other, '1')
  await other.getByRole('link', { name: /Review queue/ }).click()
  await expect(other.getByRole('heading', { name: 'Review queue' })).toBeVisible()
  await expect(other.getByRole('main').getByText('Checking missions…')).toHaveCount(0)
  await expect(other.getByRole('main')).not.toContainText(goal)
  await other.close()
  await page.setViewportSize({ width: 375, height: 812 })
  await expect(row).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
  await row.click()
  await page.getByRole('button', { name: 'Approve increase' }).click()
  await expect(page.getByRole('button', { name: 'Resume', exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Menu', exact: true }).click()
  await queue.click()
  await expect(list.getByRole('button', { name: 'Needs attention' })).toHaveAttribute(
    'aria-pressed',
    'true',
  )
  await expect(list.getByText('Checking missions…')).toHaveCount(0)
  await expect(row).toHaveCount(0)
  await list.getByRole('button', { name: 'Paused' }).click()
  await expect(row).toContainText('Review before resuming')
  await row.click()
  await page.setViewportSize({ width: 1280, height: 840 })
  await page.getByRole('button', { name: 'Stop', exact: true }).click()
  await page.getByRole('button', { name: 'Stop mission' }).click()
  await expect(page.locator('.meta')).toContainText('Cancelled')
  await queue.click()
  await list.getByRole('button', { name: 'Paused' }).click()
  await expect(list.getByText('Checking missions…')).toHaveCount(0)
  await expect(row).toHaveCount(0)
  expect(await page.pageErrors()).toEqual([])
})
