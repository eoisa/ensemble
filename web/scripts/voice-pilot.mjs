import { chromium, expect } from '@playwright/test'
import { readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'

const [origin, fixtures, output] = process.argv.slice(2)
expect(origin).toMatch(/^http:\/\/127\.0\.0\.1:[0-9]+$/)
const browser = await chromium.launch()
const save = (name, data) =>
  writeFileSync(join(output, name + '.json'), JSON.stringify(data, null, 2) + '\n')
const words = (s) => s.trim().toLowerCase().replace(/[.?]$/, '')
try {
  const page = await browser.newPage({ viewport: { width: 390, height: 844 }, permissions: [] })
  page.setDefaultTimeout(18000)
  const button = (name) => page.getByRole('button', { name, exact: true })
  const read = async (path) => {
    const r = await page.request.get(origin + '/v1/' + path)
    expect(r.status()).toBe(200)
    return r.json()
  }
  // Replace only the capture source. The UI, worklet, WebRTC transport,
  // authenticated Go relay and speech recognizer all run unchanged.
  await page.addInitScript(() => {
    const signals = []
    window.signals = signals
    navigator.mediaDevices.getUserMedia = async () => {
      // Feed the recognizer's native rate, with time for the source
      // and the capture graph to start before the first consonant.
      const ctx = new AudioContext({ sampleRate: 16000 })
      await ctx.resume()
      const dest = ctx.createMediaStreamDestination()
      signals.push({ ctx, dest, track: dest.stream.getAudioTracks()[0] })
      return dest.stream
    }
  })
  const sent = []
  const recognized = []
  await page.goto(origin)
  await page.getByLabel('Demo identity').selectOption('0')
  await button('Continue').click()
  await expect(page.getByText('Recent missions')).toBeVisible()
  page.on('request', (r) => {
    const path = new URL(r.url()).pathname
    if (
      r.method() === 'POST' &&
      /\/(missions|questions|commands|control|mission-preview)$/.test(path)
    )
      sent.push(path)
  })
  async function speak(index) {
    await button('Start recording').click()
    await expect(button('Finish recording')).toBeVisible({ timeout: 15000 })
    const encoded = readFileSync(join(fixtures, String(index) + '.wav')).toString('base64')
    await page.evaluate(async (wav) => {
      const { ctx, dest } = window.signals.at(-1)
      const pcm = await ctx.decodeAudioData(
        Uint8Array.from(atob(wav), (c) => c.charCodeAt(0)).buffer,
      )
      const source = ctx.createBufferSource()
      source.buffer = pcm
      source.connect(dest)
      await new Promise((resolve) => {
        source.onended = resolve
        source.start(ctx.currentTime + 0.5)
      })
    }, encoded)
  }
  async function inputEnded() {
    const ended = await page.evaluate(async () => {
      const { ctx, track } = window.signals.at(-1)
      await ctx.close()
      return track.readyState
    })
    expect(ended).toBe('ended')
  }
  async function dictate(index, target, expected) {
    const before = [...sent]
    await expect(target).toHaveValue('')
    await button('Dictate request').click()
    expect(await page.evaluate(() => window.signals.length)).toBe(index)
    await speak(index)
    await expect(page.locator('.recorder')).toContainText(index === 0 ? /better/i : /plan/i, {
      timeout: 13000,
    })
    await expect(target).toHaveValue('')
    await button('Finish recording').click()
    const preview = page.getByLabel('Review transcript')
    await expect(preview).toBeVisible({ timeout: 14500 })
    await inputEnded()
    const heard = await preview.inputValue()
    recognized.push(heard)
    save('recognized', recognized)
    expect(words(heard)).toBe(words(expected))
    await expect(target).toHaveValue('')
    // Confirm only a complete match on the words. A capitalization or
    // punctuation edit is allowed at review, never a hidden substitution.
    if (heard !== expected) await preview.fill(expected)
    await button('Use transcript').click()
    await expect(target).toHaveValue(expected)
    expect(sent).toEqual(before)
  }
  const goal = 'Make onboarding better.'
  const input = page.getByLabel('Mission goal')
  const initial = await read('overview')
  expect(initial.missions).toHaveLength(0)
  await dictate(0, input, goal)
  const draft = await read('overview')
  expect(draft.missions).toHaveLength(0)
  expect(draft.cursor).toBe(initial.cursor)
  await button('Try a Qwen team').click()
  await expect(input).toHaveValue(goal)
  const waiting = page.waitForResponse((r) => r.url().endsWith('/mission-preview'))
  await button('Check limits').click()
  const check = await (await waiting).json()
  expect(check.leadReserve).toBe(0)
  expect(check.publish).toBe(false)
  expect(check.localCalls).toBe(96)
  await expect(page.getByRole('dialog', { name: 'Mission check' })).toContainText(
    'Team thread only',
  )
  const start = page.waitForResponse(
    (r) => r.request().method() === 'POST' && r.url().endsWith('/missions'),
  )
  await button('Start checked mission').click()
  const { id } = await (await start).json()
  expect(id).toMatch(/^mission_[a-z0-9]+$/)
  const detail = () => read('missions/' + id)
  await expect
    .poll(async () => (await detail()).mission.state, { intervals: [1000, 2000], timeout: 300000 })
    .toMatch(/^(delivered|failed|blocked|cancelled)$/)
  const before = await detail()
  save('before', before)
  expect(before.mission.state).toBe('delivered')
  expect(before.mission.previewId).toBe(check.id)
  expect(before.mission.goal).toBe(goal)
  expect(before.mission.teamOnly).toBe(true)
  expect(before.workingAssumption?.assumption).toBeTruthy()
  expect(before.checkComparison?.baseline).toBe(78)
  expect(before.checkComparison?.total).toBe(84)
  expect(
    before.checkComparison?.rows.find((r) => r.patch === before.mission.candidate),
  ).toMatchObject({ passed: true, candidate: 84 })
  const q = page.getByLabel('Question for the lead')
  const question = 'What assumption guided the plan?'
  await dictate(1, q, question)
  expect((await detail()).messages).toEqual(before.messages)
  await q.press('Enter')
  await expect(page.locator('.chat')).toContainText(before.workingAssumption.assumption.alternative)
  const after = await detail()
  expect(after.expenses).toEqual(before.expenses)
  expect(after.effects).toEqual(before.effects)
  expect(after.checkComparison).toEqual(before.checkComparison)
  expect(after.mission.deviceTurns).toBe(before.mission.deviceTurns)
  expect(after.messages.filter((m) => m.kind === 'question').map((m) => m.text)).toEqual([question])
  expect((await read('overview')).missions.map((m) => m.id)).toEqual([id])
  expect(sent).toEqual([
    '/v1/workspaces/product/mission-preview',
    '/v1/workspaces/product/missions',
    '/v1/missions/' + id + '/questions',
  ])
  save('speech', {
    id,
    previewId: check.id,
    goal,
    question,
    recognized,
    calls: before.mission.deviceTurns,
  })

  // Keep the intervention separate from the inference and retrieval scores.
  // This is a scripted, zero-cost local run with actual lease fencing.
  await page.goto(origin)
  await input.fill(goal)
  const another = page.waitForResponse(
    (r) => r.request().method() === 'POST' && r.url().endsWith('/missions'),
  )
  await button('Start mission').click()
  const control = (await (await another).json()).id
  const path = '/v1/missions/' + control + '/commands'
  const state = () => read('missions/' + control)
  await expect(button('Pause')).toBeVisible()
  expect((await state()).mission).toMatchObject({ state: 'running', revision: 1, generation: 1 })
  const size = sent.length
  await q.fill('Keep this question private')
  await button('Dictate request').click()
  await expect(page.locator('.recorder')).toContainText('Say “Please pause this mission”')
  await speak(2)
  const caption = page.locator('.recorder [role=status] p')
  await expect(caption).toHaveText(/^please pause this mission[.!]?$/i, { timeout: 13000 })
  const partial = await caption.innerText()
  expect(sent).toHaveLength(size)
  const result = page.waitForResponse((r) => r.url().endsWith(path))
  await button('Finish recording').click()
  const transcript = page.getByLabel('Review transcript')
  await expect(transcript).toHaveValue(/^please pause this mission[.!]?$/i)
  const finalText = await transcript.inputValue()
  expect(sent).toHaveLength(size)
  await button('Pause mission').click()
  const response = await result
  expect(response.status()).toBe(200)
  expect(response.request().postDataJSON()).toEqual({
    revision: 1,
    generation: 1,
    action: 'pause',
    currentOnly: true,
  })
  await expect(button('Resume')).toBeVisible()
  await inputEnded()
  await expect(q).toHaveValue('Keep this question private')
  const paused = await state()
  expect(paused.mission).toMatchObject({ state: 'paused', revision: 1, generation: 2, goal })
  expect(sent.slice(size)).toEqual([path])
  await button('Resume').click()
  await expect.poll(async () => (await state()).mission.state, { timeout: 65000 }).toBe('delivered')
  expect(sent.slice(size)).toEqual([path, path])
  expect((await state()).mission).toMatchObject({ goal, revision: 1 })
  save('pause', {
    id: control,
    partial,
    finalText,
    response: await response.json(),
    paused: paused.mission,
  })
} finally {
  await browser.close()
}
