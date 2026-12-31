// The generated page is restricted to public example code. A test failure
// here has no bearing on whether an arbitrary customer patch is safe to run.
import { strict as assert } from 'node:assert'
import { resolve } from 'node:path'
import { pathToFileURL } from 'node:url'
import { chromium } from '@playwright/test'

const pageURL = pathToFileURL(resolve('.local/first-day/index.html')).href
const browser = await chromium.launch()
try {
  const page = await browser.newPage({
    viewport: { width: 1440, height: 1000 },
    serviceWorkers: 'block',
  })
  const problems = []
  page.on('pageerror', (e) => problems.push(e.message))
  page.on('console', (m) => {
    if (m.type() === 'error') problems.push(m.text())
  })
  await page.route('**/*', (route) => {
    if (route.request().url() === pageURL) return route.continue()
    problems.push('unexpected network request')
    return route.abort()
  })
  await page.goto(pageURL)
  const result = async () =>
    await page.locator('article').evaluateAll((nodes) => nodes.map((n) => n.dataset.result))
  assert.deepEqual(await result(), ['workspace', 'home'])
  await page.screenshot({ path: '.local/first-day/return-desktop.png', fullPage: true })
  const point = page.getByLabel('Starting point').filter({ visible: true })
  await point.selectOption('consent')
  assert.deepEqual(await result(), ['workspace', 'denied'])
  await page.getByLabel('Gave consent').check()
  assert.deepEqual(await result(), ['workspace', 'workspace'])
  await page.getByLabel('Has an invitation').uncheck()
  assert(await page.getByLabel('Invitation age').isDisabled())
  assert.deepEqual(await result(), ['home', 'home'])
  await page.getByRole('button', { name: 'Reset visit' }).click()
  await page.getByLabel('Invitation age').press('ArrowLeft')
  assert.deepEqual(await result(), ['workspace', 'workspace'])
  await page.getByLabel('Invitation age').press('ArrowRight')
  assert.deepEqual(await result(), ['workspace', 'home'])
  await page.getByRole('button', { name: 'Finish setup' }).click()
  assert.deepEqual(await result(), ['continue', 'ready'])
  await point.selectOption('short')
  assert.deepEqual(await result(), ['continue', 'continue'])
  await page.getByLabel('Steps completed').press('ArrowRight')
  assert.deepEqual(await result(), ['continue', 'ready'])
  await page.getByLabel('Steps completed').press('ArrowRight')
  assert.deepEqual(await result(), ['invalid', 'invalid'])
  await page.getByRole('button', { name: 'Reset visit' }).click()
  await page.setViewportSize({ width: 375, height: 820 })
  await page.screenshot({ path: '.local/first-day/setup-mobile.png', fullPage: true })
  await page.getByText('Compare the running code').click()
  for (const flow of ['Finish setup', 'Return from sign-in']) {
    await page.getByRole('button', { name: flow }).click()
    for (const width of [320, 375, 640, 768, 982, 1280, 1440]) {
      await page.setViewportSize({ width, height: 820 })
      assert(
        await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
        'layout overflow at ' + width,
      )
    }
  }
  assert.match(await page.locator('#beforeCode').innerText(), /ageMinutes <= 30/)
  assert.match(await page.locator('#afterCode').innerText(), /ageMinutes < 30/)
  const totals = await page.evaluate(() => {
    const input = (id) => document.getElementById(id)
    const update = (id) => input(id).dispatchEvent(new Event('input', { bubbles: true }))
    const stats = { return: [0, 0, 0], setup: [0, 0, 0] }
    const check = (step, want) => {
      const [a, b] = ['original', 'proposed'].map((id) => input(id))
      if (
        b.dataset.result !== want ||
        b.dataset.passes !== 'true' ||
        (a.dataset.result === want) !== (a.dataset.passes === 'true')
      ) {
        throw new Error('inconsistent visit outcome for ' + step + ' with expected result ' + want)
      }
      stats[step][0] += Number(a.dataset.result === want)
      stats[step][1] += Number(b.dataset.result === want)
      stats[step][2]++
    }
    for (let i = 0; i < 8; i++) {
      const allowed = (i & 3) === 3
      input('consent').checked = !!(i & 1)
      input('member').checked = !!(i & 2)
      input('invited').checked = !!(i & 4)
      for (let age = 0; age <= 60; age++) {
        input('age').value = age
        update('invited')
        check('return', !allowed ? 'denied' : i === 7 && age <= 29 ? 'workspace' : 'home')
      }
    }
    input('steps').click()
    for (let total = 0; total <= 8; total++)
      for (let done = 0; done <= 8; done++) {
        input('required').value = total
        input('completed').value = done
        update('completed')
        check(
          'setup',
          total > 0 && done <= total ? (done < total ? 'continue' : 'ready') : 'invalid',
        )
      }
    return stats
  })
  assert.deepEqual(totals, { return: [243, 488, 488], setup: [73, 81, 81] })
  assert.deepEqual(problems, [])
  console.log('Offline Chromium visits · invitation 243/488 → 488/488 · setup 73/81 → 81/81')
} finally {
  await browser.close()
}
