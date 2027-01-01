import { expect, test } from '@playwright/test'
import type { Locator, Page } from '@playwright/test'

async function expectLogo(surface: Locator) {
  await expect(surface.getByRole('img', { name: 'Ensemble', exact: true })).toBeVisible()
  const images = surface.locator('.brand img')
  await expect(images).toHaveCount(2)
  await images.evaluateAll((elements) =>
    Promise.all(elements.map((image) => (image as HTMLImageElement).decode())),
  )
}

async function expectNoOverflow(page: Page) {
  const clipped = await page
    .locator('body, main, .content, .top, .side')
    .evaluateAll((elements) =>
      elements
        .filter((el) => el.scrollWidth > el.clientWidth + 1)
        .map((el) => el.className || el.tagName),
    )
  expect(clipped).toEqual([])
}

test('the Ensemble identity follows a session and keeps workspace data out of tab titles', async ({
  page,
}) => {
  let resume!: () => void
  const pending = new Promise<void>((resolve) => (resume = resolve))
  await page.route(
    '**/v1/overview',
    async (route) => {
      await pending
      await route.continue()
    },
    { times: 1 },
  )
  await page.goto('/')
  try {
    await expectLogo(page.locator('.loading'))
    await expect(page.getByRole('status')).toHaveText('Opening workspace…')
  } finally {
    resume()
  }
  await expect(page).toHaveTitle('Ensemble')
  await expectLogo(page.getByRole('main'))
  for (const rel of ['icon', 'apple-touch-icon']) {
    const href = await page.locator('link[rel="' + rel + '"]').getAttribute('href')
    const icon = await page.request.get(href!)
    expect(icon.ok()).toBe(true)
    expect(icon.headers()['content-type']).toMatch(/^image\//)
  }
  await page.getByLabel('Demo identity').selectOption('0')
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page).toHaveTitle('Missions · Ensemble')
  await expectLogo(page.locator('.sideTitle'))
  const nav = page.getByRole('navigation', { name: 'Workspace' })
  await nav.getByRole('link', { name: 'Workspace', exact: true }).click()
  await expect(page).toHaveTitle('Workspace · Ensemble')
  await expect(nav.locator('[aria-current="page"]')).toHaveText('Workspace')
  await page.getByRole('link', { name: 'Ensemble home' }).click()
  await expect(page.getByLabel('Mission goal')).toBeVisible()
  await expect(page).toHaveTitle('Missions · Ensemble')
  const confirmation = await page.context().newPage()
  await confirmation.goto('/#confirmed')
  await expectLogo(confirmation.getByRole('main'))
  await expect(confirmation).toHaveTitle('Ensemble')
  await confirmation.close()
  await page.getByRole('button', { name: 'Sign out' }).click()
  await expectLogo(page.getByRole('main'))
  await expect(page).toHaveTitle('Ensemble')
})

test('the phone header and drawer provide a keyboard-accessible route home', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 640 })
  await page.goto('/')
  await expectLogo(page.getByRole('main'))
  await page.getByLabel('Demo identity').selectOption('0')
  const submit = page.getByRole('button', { name: 'Continue' })
  await expect(submit).toBeInViewport({ ratio: 1 })
  await expectNoOverflow(page)
  await submit.click()
  await expectLogo(page.getByRole('banner'))
  await expectNoOverflow(page)
  const menu = page.getByRole('button', { name: 'Menu', exact: true })
  await menu.press('Enter')
  const home = page.getByRole('link', { name: 'Ensemble home' })
  await expect(home).toBeFocused()
  await expectLogo(home)
  await expectNoOverflow(page)
  await page.keyboard.press('Escape')
  await expect(menu).toBeFocused()
  await menu.click()
  await page.getByRole('link', { name: 'Forum', exact: true }).click()
  await expect(page).toHaveTitle('Forum · Ensemble')
  await page
    .getByRole('banner')
    .getByRole('link', { name: /Ensemble/ })
    .click()
  await expect(page.getByLabel('Mission goal')).toBeVisible()
  await menu.click()
  await page.setViewportSize({ width: 1280, height: 820 })
  await expect(page.locator('.content')).not.toHaveAttribute('inert')
  await expectNoOverflow(page)
})
