import { test, expect, type Page } from '@playwright/test'
import { spawn, type ChildProcess } from 'node:child_process'
import { once } from 'node:events'

// Use a second tenant in this suite's temporary database. No worker starts
// for it, so each mission can stay active for as long as recording needs.
const baseURL = 'http://127.0.0.1:7313'
test.use({ baseURL })
let server: ChildProcess
test.beforeAll(async () => {
  if (await fetch(baseURL + '/healthz').catch(() => undefined))
    throw new Error('Port 7313 is already in use')
  server = spawn('../scripts/test-browser', ['--controls'], { stdio: 'inherit' })
  await expect
    .poll(
      async () => {
        if (server.exitCode !== null) throw new Error('Voice test server exited')
        return (await fetch(baseURL + '/healthz').catch(() => undefined))?.ok
      },
      { timeout: 20000 },
    )
    .toBe(true)
})
test.afterAll(async () => {
  if (server && server.exitCode === null && server.signalCode === null) {
    const done = once(server, 'exit')
    server.kill('SIGTERM')
    await done
  }
})
test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => {
    navigator.mediaDevices.getUserMedia = async () => {
      const ctx = new AudioContext({ sampleRate: 16000 })
      const out = ctx.createMediaStreamDestination()
      const osc = ctx.createOscillator()
      osc.frequency.value = Reflect.get(window, 'hz')
      osc.connect(out)
      osc.start()
      await ctx.resume()
      const input = out.stream.getAudioTracks()[0]
      Object.assign(window, { ctx, osc, out, input })
      return out.stream
    }
  })
  await page.goto('/')
  await page.getByRole('button', { name: 'Continue' }).click()
  await page.getByLabel('Mission goal').fill('Review the first day')
  await page.getByRole('button', { name: 'Start mission' }).click()
  await expect(page.getByRole('button', { name: 'Pause', exact: true })).toBeVisible()
  await page.getByLabel('Question for the lead').fill('Keep this draft')
})
test.afterEach(async ({ page }) => {
  expect((await page.pageErrors()).map((e) => e.message)).toEqual([])
})

const prompt = 'Say “Please pause this mission”'
const pause = (page: Page) => page.getByRole('button', { name: 'Pause mission', exact: true })
async function record(page: Page, hz = 900) {
  await page.evaluate((hz) => {
    Reflect.set(window, 'hz', hz)
  }, hz)
  await page.getByRole('button', { name: 'Dictate request' }).click()
  await expect(page.locator('.recorder')).toContainText(prompt)
  await expect(pause(page)).toHaveCount(0)
  await page.getByRole('button', { name: 'Start recording' }).click()
  const finish = page.getByRole('button', { name: 'Finish recording' })
  await expect(finish).toBeVisible({ timeout: 10000 })
  return finish
}

function watch(page: Page) {
  const commands: unknown[] = []
  page.on('request', (r) => {
    if (r.method() === 'POST' && !r.url().includes('/v1/voice')) commands.push(r.postDataJSON())
  })
  return commands
}

test('a final phrase offers a separate confirmation and leaves the draft alone', async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 })
  const sent = watch(page)
  const finish = await record(page)
  await expect(page.locator('.recorder [role=status] p')).toHaveText('Pause this mission.', {
    timeout: 10000,
  })
  expect(sent).toEqual([])
  await expect(pause(page)).toHaveCount(0)
  await finish.click()
  await expect(pause(page)).toBeVisible()
  expect(sent).toEqual([])
  await pause(page).click()
  await expect(page.getByRole('button', { name: 'Resume', exact: true })).toBeVisible()
  expect(sent).toEqual([{ action: 'pause', currentOnly: true, revision: 1, generation: 1 }])
  await expect(page.getByLabel('Question for the lead')).toHaveValue('Keep this draft')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  expect(await page.evaluate(() => Reflect.get(window, 'input').readyState)).toBe('ended')
  await page.getByRole('button', { name: 'Dictate request' }).click()
  await expect(page.locator('.recorder')).not.toContainText(prompt)
})

for (const [hz, expected] of [
  [900, 'Pause this mission.'],
  [1300, 'Pause this mission?'],
  [1700, '"Pause this mission."'],
  [2100, 'Yes. Approve. Resume this mission.'],
  [2500, 'Do not pause this mission.'],
  [2900, 'Stop this mission.'],
] as const)
  test('review only · ' + expected, async ({ page }) => {
    const sent = watch(page)
    const finish = await record(page, hz)
    await expect(page.locator('.recorder [role=status] p')).toHaveText(expected, { timeout: 10000 })
    await finish.click()
    await expect(page.getByLabel('Review transcript')).toHaveValue(expected)
    if (hz === 900) await expect(pause(page)).toBeVisible()
    else await expect(pause(page)).toHaveCount(0)
    await page.getByLabel('Review transcript').fill('Correction')
    await page.getByLabel('Review transcript').fill('Pause this mission.')
    await expect(pause(page)).toHaveCount(0)
    await page.getByRole('button', { name: 'Use transcript' }).click()
    await expect(page.getByLabel('Question for the lead')).toHaveValue(
      'Keep this draft Pause this mission.',
    )
    expect(sent).toEqual([])
    await page.getByRole('button', { name: 'Dictate request' }).click()
    await expect(pause(page)).toHaveCount(0)
  })

test('a late final transcript cannot pause a resumed version', async ({ page }) => {
  const sent = watch(page)
  const finish = await record(page)
  await expect(page.locator('.recorder [role=status] p')).toHaveText('Pause this mission.', {
    timeout: 10000,
  })
  await page.route('**/commands', async (route) => {
    const cmd = route.request()
    const headers = await cmd.allHeaders()
    for (const [action, generation] of [
      ['pause', 1],
      ['resume', 2],
    ] as const) {
      const reply = await page.request.post(cmd.url(), {
        headers: {
          'X-Ensemble-View': headers['x-ensemble-view'],
          Origin: baseURL,
          'Idempotency-Key': crypto.randomUUID(),
        },
        data: { action, revision: 1, generation },
      })
      expect(reply.status()).toBe(200)
    }
    await route.continue()
  })
  const result = page.waitForResponse((r) => r.url().endsWith('/commands'))
  await finish.click()
  await pause(page).click()
  expect((await result).status()).toBe(409)
  await expect(page.getByRole('alert')).toContainText('Couldn’t confirm the spoken pause')
  expect(sent).toEqual([{ action: 'pause', currentOnly: true, revision: 1, generation: 1 }])
  await expect(page.getByRole('button', { name: 'Pause', exact: true })).toBeVisible()
  await expect(page.getByLabel('Question for the lead')).toHaveValue('Keep this draft')
})

test('switching away disarms the recording and stops the input', async ({ page }) => {
  const sent = watch(page)
  await record(page)
  await page.evaluate(() => {
    Object.defineProperty(document, 'visibilityState', { value: 'hidden', configurable: true })
    document.dispatchEvent(new Event('visibilitychange'))
  })
  await expect(page.getByRole('dialog')).toHaveCount(0)
  expect(await page.evaluate(() => Reflect.get(window, 'input').readyState)).toBe('ended')
  expect(sent).toEqual([])
})
