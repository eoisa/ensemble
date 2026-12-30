import { test, expect } from '@playwright/test'
import type { Detail } from '../src/api'

// The database and transport tests exercise real composition. Use a rendered
// response fixture here so we can also substitute mismatched older records.
test('combined patch shows labeled files and independently matched source checks', async ({
  page,
}) => {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption('3')
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
  const created = await page.request.post('/v1/workspaces/product/missions', {
    data: { goal: 'Make onboarding better.' },
    headers: { 'Idempotency-Key': crypto.randomUUID(), Origin: 'http://127.0.0.1:7312' },
  })
  expect(created.status()).toBe(200)
  const id = (await created.json()).id
  const url = '/v1/missions/' + id
  const detail = async () => (await (await page.request.get(url)).json()) as Detail
  await expect
    .poll(async () => (await detail()).mission.state, { timeout: 15000 })
    .toBe('delivered')
  const d = await detail()
  const patch = d.artifacts.find((a) => a.id === d.mission.candidate)!
  const verdict = d.artifacts.find((a) => a.verifies === patch.id)!
  const names = ['entry.json', 'resume.json']
  patch.title = 'Combined changes'
  patch.paths = names
  patch.parts = names.map((_, i) => ({
    patch: 'artifact_part' + i,
    verdict: 'artifact_verdict' + i,
  }))
  const bodies = names.map(
    (name, i) => `--- a/${name}\n+++ b/${name}\n@@ -1 +1 @@\n-step${i}=false\n+step${i}=true\n`,
  )
  patch.body = bodies.join('')
  verdict.body = 'Baseline 7/10 · Candidate 10/10'
  const first = {
    ...patch,
    id: patch.parts[0].patch,
    title: 'At entry',
    author: 'attempt_first',
    paths: [names[0]],
    parts: undefined,
    body: bodies[0],
    hash: 'a'.repeat(64),
  }
  d.artifacts.unshift(first, {
    ...verdict,
    id: patch.parts[0].verdict,
    verifies: first.id,
    hash: first.hash,
    passed: false,
    body: 'Baseline 7/10 · Candidate 8/10',
  })
  const second = {
    ...first,
    id: patch.parts[1].patch,
    title: 'At return',
    author: 'attempt_second',
    paths: [names[1]],
    body: bodies[1],
    hash: 'b'.repeat(64),
  }
  const check = {
    ...verdict,
    id: patch.parts[1].verdict,
    verifies: second.id,
    hash: second.hash,
    passed: false,
    body: 'Second policy on its own passed 8/10',
  }
  await page.route('**' + url, (r) => r.fulfill({ json: d }))
  await page.route('**' + url + '/artifacts/' + second.id, (r) => r.fulfill({ json: second }))
  await page.route('**' + url + '/artifacts/' + check.id, (r) => r.fulfill({ json: check }))
  await page.goto('/#mission/' + id)
  const figure = page.getByRole('figure', { name: 'Verified edit' })
  await expect(figure.getByText('Verified edits in 2 files')).toBeVisible()
  await expect(figure.locator('code')).toHaveText(names)
  await expect(figure).not.toContainText('--- a/')
  await page.getByRole('button', { name: 'View 2 sources', exact: true }).click()
  const sources = page.getByRole('region', { name: 'Source changes' })
  await sources.getByRole('button', { name: '2 source patches' }).click()
  await expect(sources).toContainText('At entry')
  await expect(sources).toContainText('Candidate 8/10')
  await expect(sources).not.toContainText('Candidate 10/10')
  await sources.getByRole('button', { name: 'Patch 2' }).click()
  await expect(sources).toContainText('At return')
  await expect(sources).toContainText('Second policy on its own')
  await page.setViewportSize({ width: 375, height: 812 })
  await expect(sources.getByText('At return')).toBeVisible()
  expect(await sources.evaluate((e) => e.scrollWidth - e.clientWidth)).toBeLessThan(2)
  await sources.getByRole('button', { name: 'Patch 1' }).click()
  check.hash = first.hash
  check.body = 'Unrelated test result.'
  await sources.getByRole('button', { name: 'Patch 2' }).click()
  await expect(sources).toContainText('could not be matched')
  await expect(sources).not.toContainText(check.body)
  await expect(sources).not.toContainText('At return')
  expect(await page.pageErrors()).toEqual([])
})
