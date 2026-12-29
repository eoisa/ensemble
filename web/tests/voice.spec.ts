import { test, expect } from '@playwright/test'

// A virtual oscillator feeds the actual capture, WebRTC and server-side
// transcription code. The fixture never asks for a real microphone.
test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => {
    navigator.mediaDevices.getUserMedia = async () => {
      const synth = new AudioContext({ sampleRate: 16000 })
      const out = synth.createMediaStreamDestination()
      const osc = synth.createOscillator()
      osc.connect(out)
      osc.start()
      await synth.resume()
      Object.assign(window, { synth, osc, out, microphone: out.stream.getAudioTracks()[0] })
      return out.stream
    }
  })
  await page.goto('/')
  await page.getByRole('button', { name: 'Continue' }).click()
  await page.getByRole('button', { name: 'Dictate request' }).click()
  expect(await page.evaluate(() => 'microphone' in window)).toBe(false)
  await page.getByRole('button', { name: 'Start recording' }).click()
  await expect(page.getByRole('button', { name: 'Finish recording' })).toBeVisible({
    timeout: 15000,
  })
})
test('voice captions stay provisional until the edited draft is sent', async ({ page }) => {
  const goal = page.getByLabel('Mission goal')
  const count = await page.locator('.missionRow').count()
  await expect(page.locator('.recorder')).toContainText('Make onboarding better', {
    timeout: 10000,
  })
  await expect(goal).toHaveValue('')
  await page.getByRole('button', { name: 'Finish recording' }).click()
  await expect(page.getByLabel('Review transcript')).toHaveValue('Make onboarding better')
  expect(await page.evaluate(() => Reflect.get(window, 'microphone').readyState)).toBe('ended')
  await page.getByLabel('Review transcript').fill('Review invitations')
  await page.getByRole('button', { name: 'Use transcript' }).click()
  await expect(goal).toHaveValue('Review invitations')
  await expect(page.locator('.missionRow')).toHaveCount(count)
})
test('cancel turns off the input and drops the draft', async ({ page }) => {
  await page.getByRole('button', { name: 'Cancel', exact: true }).click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  expect(await page.evaluate(() => Reflect.get(window, 'microphone').readyState)).toBe('ended')
  await expect(page.getByLabel('Mission goal')).toHaveValue('')
})
test('logout invalidates an active voice channel', async ({ page }) => {
  await page.evaluate(async () => {
    await fetch('/auth/logout', { method: 'POST' })
  })
  await expect
    .poll(() => page.evaluate(() => Reflect.get(window, 'microphone').readyState), {
      timeout: 14000,
    })
    .toBe('ended')
  await expect(page.getByText('Open your workspace')).toBeVisible({ timeout: 10000 })
  await expect(page.getByRole('button', { name: 'Use transcript' })).toHaveCount(0)
})
test('a tab can reopen immediately after leaving an active session', async ({ page }) => {
  await page.reload()
  await page.getByRole('button', { name: 'Dictate request' }).click()
  await page.getByRole('button', { name: 'Start recording' }).click()
  await expect(page.getByRole('button', { name: 'Finish recording' })).toBeVisible({
    timeout: 8000,
  })
  await page.getByRole('button', { name: 'Cancel', exact: true }).click()
})
