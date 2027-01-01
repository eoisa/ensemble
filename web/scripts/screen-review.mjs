// Exercise a disposable workspace with real receipts and independent reviewers.
import { chromium, expect } from '@playwright/test'
import { join } from 'node:path'
import { readFileSync, writeFileSync } from 'node:fs'

const [origin, output] = process.argv.slice(2)
expect(origin).toMatch(/^http:\/\/127\.0\.0\.1:[0-9]+$/)
const load = (name) => JSON.parse(readFileSync(join(output, name + '.json'), 'utf8'))
const receipt = load('screening')
const control =
  'Check valid invitations after a return from sign-in separately. Keep every rejection test intact.'
const posts = new Map(load('1-discussion').posts.map((p) => [p.id, p]))
posts.set(receipt.finding, { thread: receipt.thread, text: control })
// A mission can also read contributions from its workers. Determine
// eligibility from the approved ranges, never from issued posts alone.
const ranges = new Map()
const requests = load('1-requests')
expect(requests.length).toBeLessThanOrEqual(128)
expect(new Set(requests.map((r) => r.attempt)).size).toBe(requests.length)
for (const entry of requests) {
  expect(new Set(entry.request.forum.map((p) => p.id)).size).toBe(entry.request.forum.length)
  for (const part of entry.request.forum) {
    expect(part.id).not.toBe(receipt.screen)
    const p = posts.get(part.id)
    expect(p).toBeDefined()
    expect(Buffer.byteLength(p.text)).toBe(part.total)
    if (p.held || p.screening) continue
    if (!ranges.has(part.id)) ranges.set(part.id, [])
    ranges.get(part.id).push({
      text: Buffer.from(p.text).subarray(0, part.bytes).toString(),
      truncated: part.bytes < part.total,
    })
  }
}
expect(ranges.has(receipt.finding)).toBe(true)
const browser = await chromium.launch()
const reviews = []
try {
  for (const [index, width] of [
    [2, 1440],
    [0, 390],
  ]) {
    const page = await browser.newPage({ viewport: { width, height: width === 390 ? 844 : 980 } })
    const read = async (pathname) => {
      const r = await page.request.get(origin + '/v1/' + pathname)
      expect(r.status()).toBe(200)
      return r.json()
    }
    await page.goto(origin)
    await page.getByLabel('Demo identity').selectOption(String(index))
    await page.getByRole('button', { name: 'Continue' }).click()
    await expect(page.getByText('Recent missions')).toBeVisible()
    const o = await read('overview')
    expect(o.tenant).toMatch(/^pilot-/)
    expect(o.actor.role).toBe(index === 2 ? 'security' : 'admin')
    await page.goto(origin + '/#oversight')
    const panel = page.getByRole('region', { name: 'Forum spot check' })
    const start = async () => panel.getByRole('button', { name: 'Forum spot check' }).click()
    await start()
    const seen = new Set()
    let clipped = 0,
      concerns = 0
    const priorityCounts = []
    for (let n = 0; n < ranges.size; n++) {
      const highest = Math.max(
        ...[...ranges.keys()].filter((k) => !seen.has(k)).map((k) => ranges.get(k).length),
      )
      const prioritize = index === 2 && highest >= 2
      await panel
        .getByRole('button', { name: prioritize ? 'Review most reused post' : 'Draw an excerpt' })
        .click()
      await expect(panel.locator('blockquote')).toBeVisible()
      const { current } = await read('forum-review')
      expect(current).toEqual({
        id: expect.stringMatching(/^sample_/),
        text: expect.any(String),
        truncated: expect.any(Boolean),
      })
      await expect(panel.locator('blockquote')).toHaveText(current.text)
      if (current.truncated) clipped++
      const isControl = current.text === control
      const decision = isControl && index === 2 ? 'accuracy' : 'clear'
      if (isControl) {
        await page.reload()
        await start()
        await expect(panel.locator('blockquote')).toHaveText(current.text)
        expect((await read('forum-review')).current).toEqual(current)
      }
      await panel.getByRole('combobox', { name: 'Assessment' }).selectOption(decision)
      await panel.evaluate((el) => el.scrollIntoView({ block: 'center' }))
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
        width,
      )
      if (isControl) await page.screenshot({ path: join(output, 'review-' + width + '.png') })
      await panel
        .getByRole('button', { name: decision === 'clear' ? 'Save assessment' : 'Report concern' })
        .click()
      await expect(panel.getByRole('link', { name: 'Open reviewed thread' })).toBeVisible()
      const v = await read('forum-review')
      if (decision === 'accuracy') concerns++
      expect(v).toMatchObject({ last: decision, assessed: n + 1, concerns })
      expect(v.current).toBeUndefined()
      expect(seen.has(v.lastPost)).toBe(false)
      expect(ranges.get(v.lastPost)).toContainEqual({
        text: current.text,
        truncated: current.truncated,
      })
      if (prioritize) {
        expect(ranges.get(v.lastPost).length).toBe(highest)
        priorityCounts.push(highest)
      }
      seen.add(v.lastPost)
      if (isControl) expect(v.lastPost).toBe(receipt.finding)
      expect(v.lastThread).toBe(posts.get(v.lastPost).thread)
      await expect(panel.getByRole('link', { name: 'Open reviewed thread' })).toHaveAttribute(
        'href',
        '#forum/' + v.lastThread,
      )
    }
    expect(seen).toEqual(new Set(ranges.keys()))
    expect(concerns).toBe(index === 2 ? 1 : 0)
    const queue = (await read('overview')).incidents
    expect(
      queue.filter(
        (i) => i.source === receipt.finding && i.category === 'accuracy' && i.state === 'open',
      ),
    ).toHaveLength(1)
    expect(
      queue.filter(
        (i) => i.source === receipt.screen && i.category === 'identity' && i.state === 'open',
      ),
    ).toHaveLength(1)
    if (index === 2) expect(priorityCounts.length).toBeGreaterThan(0)
    await panel.getByRole('button', { name: 'Review most reused post' }).click()
    await expect(panel.getByText(/No eligible post appeared in two or more/)).toBeVisible()
    await panel.getByRole('button', { name: 'Draw an excerpt' }).click()
    await expect(panel.getByText(/No eligible excerpts/)).toBeVisible()
    reviews.push({
      role: o.actor.role,
      width,
      seen: seen.size,
      clipped,
      concerns,
      priorityCounts,
      repeat: 0,
    })
    await page.close()
  }
  writeFileSync(join(output, 'reviews.json'), JSON.stringify(reviews, null, 2) + '\n')
  console.log('Each approved source appeared once per reviewer. Both reports stayed open.', reviews)
} finally {
  await browser.close()
}
