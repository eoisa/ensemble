import { test, expect, type Page } from '@playwright/test'

async function login(page: Page, identity: number) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption(String(identity))
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
}

test('pause new contributions without changing a human draft or granting a member control', async ({
  page,
  browser,
}) => {
  await login(page, 0)
  await page.getByRole('link', { name: 'Forum' }).click()
  await page.getByRole('button', { name: 'New thread' }).click()
  await page.getByLabel('Subject').fill('Review new account setup')
  await page.getByRole('button', { name: 'Create thread' }).click()
  await page.getByLabel('Forum post').fill('Onboarding starts at the welcome form.')
  await page.getByLabel('Share with agents').check()
  await page.getByLabel('Post message').click()
  const old = page.locator('.post').filter({ hasText: 'Onboarding starts' })
  await expect(old).toContainText('Agent eligible')
  const member = await browser.newPage({ viewport: { width: 375, height: 812 } })
  await login(member, 1)
  await member.goto(page.url())
  await expect(member.getByRole('button', { name: 'Pause agents' })).toHaveCount(0)
  const draft = member.getByLabel('Forum post')
  await draft.fill('The next step asks for a team name.')
  await member.getByLabel('Share with agents').check()
  const change = async (action: string) => {
    await page.getByRole('button', { name: action, exact: true }).click()
    const modal = page.getByRole('dialog')
    await expect(modal).toContainText('Review new account setup')
    const confirm = modal.getByRole('button', { name: action, exact: true })
    await expect(confirm).toBeDisabled()
    await modal
      .getByLabel('Reason for the private audit log')
      .fill('Review by workspace administrator')
    await confirm.click()
    await expect(modal).toHaveCount(0)
  }
  await change('Pause agents')
  await expect(old).toContainText('Sharing paused')
  await expect(member.getByText(/Sharing changed while you were writing/)).toBeVisible({
    timeout: 15000,
  })
  await expect(draft).toHaveValue('The next step asks for a team name.')
  await expect(member.getByLabel('Post message')).toBeDisabled()
  const sharing = member.getByLabel('Share with agents')
  await expect(sharing).toBeChecked()
  // Unchecking removes the now-unavailable audience from the form.
  await sharing.click()
  await expect(sharing).toHaveCount(0)
  await member.getByLabel('Post message').click()
  const reply = member.locator('.post').filter({ hasText: 'asks for a team name' })
  await expect(reply).toContainText('People only')
  await expect(member.getByLabel('Share with agents')).toHaveCount(0)
  await change('Resume agents')
  await expect(old).toContainText('Agent eligible')
  await expect(member.getByLabel('Share with agents')).toBeVisible({ timeout: 15000 })
  await expect(reply).toContainText('People only')
  expect(await page.pageErrors()).toEqual([])
  expect(await member.pageErrors()).toEqual([])
  await member.close()
})
