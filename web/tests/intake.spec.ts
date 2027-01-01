import { test, expect, type Page } from '@playwright/test'
import { createHash, randomUUID } from 'node:crypto'
import { execFileSync } from 'node:child_process'
import { copyFileSync, mkdirSync, mkdtempSync, readFileSync, rmSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { tmpdir } from 'node:os'

test.afterEach(async ({ page }) => {
  expect((await page.pageErrors()).map((error) => error.message)).toEqual([])
})

async function login(page: Page) {
  await page.goto('/')
  await page.getByLabel('Demo identity').selectOption('0')
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByText('Recent missions')).toBeVisible()
  await page.getByRole('link', { name: 'Workspace', exact: true }).click()
}

function snapshot(name: string) {
  const body =
    JSON.stringify(
      {
        name,
        brief: 'private-brief',
        base: 'b'.repeat(40),
        files: { 'src/test.js': 'private-file', 'src/summary.txt': 'Δ calculation' },
      },
      null,
      2,
    ) + '\n'
  const buffer = Buffer.from(body)
  return { name: 'snapshot.json', mimeType: 'application/json', buffer }
}

test('an optional same-file comparison is visible before and after import', async ({ page }) => {
  await login(page)
  const entry = 'examples/intake/entry.js'
  const { paths, ...plan } = JSON.parse(readFileSync('../examples/intake/entry-plan.json', 'utf8'))
  expect(paths).toEqual([entry])
  const name = 'Two checks ' + randomUUID()
  const source = {
    ...plan,
    name,
    base: 'a'.repeat(40),
    files: { [entry]: readFileSync('../' + entry, 'utf8') },
  }
  const upload = (checks: unknown) =>
    page.getByLabel('Import JSON snapshot').setInputFiles({
      name: 'entry.json',
      mimeType: 'application/json',
      buffer: Buffer.from(JSON.stringify({ ...source, checks })),
    })
  await upload({ ...source.checks, pairStatements: 'true' })
  await expect(page.getByRole('alert')).toContainText('Combining two statements')
  await upload({ ...source.checks, PairStatements: true })
  await expect(page.getByRole('alert')).toContainText('exact field names')
  await upload({ ...source.checks, helpers: [{ path: entry, function: 'f' }] })
  await expect(page.getByRole('alert')).toContainText('Combining two statements')
  await upload(source.checks)
  const dialog = page.getByRole('dialog', { name: 'Review product source' })
  await expect(dialog).toContainText('combine two separately checked statements')
  await dialog.getByRole('button', { name: 'Import to workspace' }).click()
  await expect(page.locator('.memberLine').filter({ hasText: name })).toContainText(
    'two statements may be combined',
  )
  const overview = await (await page.request.get('/v1/overview')).json()
  expect(overview.sources.find((s: { name: string }) => s.name === name)).toMatchObject({
    protectedCases: 48,
    pairStatements: true,
  })
})

test('preview exact Git source bytes locally and compare before upload', async ({ page }) => {
  await login(page)
  const name = 'Source ' + randomUUID()
  const file = snapshot(name)
  const received: Buffer[] = []
  page.on('request', (request) => {
    if (request.url().endsWith('/snapshots')) received.push(request.postDataBuffer()!)
  })
  const sha = createHash('sha256').update(file.buffer).digest('hex')
  const input = page.getByLabel('Import JSON snapshot')
  const review = page.getByRole('dialog', { name: 'Review product source' })
  await input.setInputFiles({
    ...file,
    buffer: Buffer.from('{"name":"a","files":{"x":"ok"},"Checkſ":{}}'),
  })
  await expect(page.getByRole('alert').filter({ hasText: 'exact field names' })).toBeVisible()
  await expect(review).toHaveCount(0)
  await input.setInputFiles(file)
  await expect(review).toBeVisible()
  await expect(review).toContainText('Northstar Studio')
  await expect(review).toContainText('b'.repeat(40))
  await expect(review).toContainText(sha)
  await expect(review).toContainText('src/summary.txt')
  await expect(review).not.toContainText('private-')
  await review.getByRole('button', { name: 'Cancel' }).click()
  await expect(review).toHaveCount(0)
  await page.setViewportSize({ width: 375, height: 720 })
  await input.setInputFiles(file)
  const expected = review.getByLabel(/Expected SHA-256/)
  await expected.fill('a'.repeat(64))
  const confirm = review.getByRole('button', { name: 'Import to workspace' })
  await expect(confirm).toBeDisabled()
  await expect(review.getByRole('alert')).toContainText('differs')
  await expected.fill(sha.toUpperCase())
  await expect(review.getByRole('status')).toContainText('matches')
  expect(await review.evaluate((d) => d.scrollWidth <= d.clientWidth + 1)).toBe(true)
  expect(received).toHaveLength(0)
  const [response] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/snapshots')),
    confirm.click(),
  ])
  expect(response.status()).toBe(200)
  expect(response.request().headers()['x-ensemble-view']).toMatch(/northstar\/product\/alex\/admin$/)
  expect(received).toHaveLength(1)
  expect(received[0].equals(file.buffer)).toBe(true)
  await expect(review).toHaveCount(0)
  await expect(page.locator('.memberLine').filter({ hasText: name })).toBeVisible()
})

test('shared cookies cannot redirect an existing source preview to another customer', async ({
  page,
}) => {
  await login(page)
  const other = await page.context().newPage()
  await other.goto('/')
  const accounts = (await (await other.request.get('/auth/options')).json()).accounts
  const name = 'Untouched ' + randomUUID()
  await page.getByLabel('Import JSON snapshot').setInputFiles(snapshot(name))
  await expect(page.getByRole('dialog')).toContainText(accounts[0].workspace)
  async function switchSession(index: number) {
    const { tenant, space, user } = accounts[index]
    const resp = await other.request.post('/auth/login', {
      headers: { Origin: new URL(other.url()).origin, 'Idempotency-Key': randomUUID() },
      data: { tenant, space, user },
    })
    expect(resp.status()).toBe(200)
    const overview = await (await other.request.get('/v1/overview')).json()
    expect(overview.tenant).toBe(tenant)
    expect(JSON.stringify(overview)).not.toContain(name)
  }
  expect(accounts[0].space).toBe(accounts[3].space)
  expect(accounts[0].user).toBe(accounts[3].user)
  expect(accounts[0].tenant).not.toBe(accounts[3].tenant)
  await switchSession(3)
  const [response] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith('/snapshots')),
    page.getByRole('button', { name: 'Import to workspace' }).click(),
  ])
  expect(response.status()).toBe(409)
  expect((await response.json()).code).toBe('view_changed')
  expect(response.request().headers()['x-ensemble-view']).toContain(accounts[0].tenant + '/')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(page.getByText('Recent missions')).toBeVisible()
  await expect(page.locator('.top')).toContainText(accounts[3].workspace)
  await switchSession(3)
  await switchSession(0)
  await other.close()
})

// Use the real preparation contract and protected WASI baseline,
// without relying on a particular checkout or modifying a user's repo.
function prepareComparison() {
  const cwd = resolve('..')
  const temp = mkdtempSync(join(tmpdir(), 'ensemble-compare-'))
  try {
    const repo = join(temp, 'app')
    const files = join(repo, 'examples', 'intake')
    mkdirSync(files, { recursive: true })
    for (const name of ['profile.js', 'setup.js', 'invitation.js', 'destination.js']) {
      copyFileSync(join(cwd, 'examples', 'intake', name), join(files, name))
    }
    const git = (...args: string[]) =>
      execFileSync(
        'git',
        [
          '-c',
          'user.name=Test',
          '-c',
          'user.email=test@example.invalid',
          '-c',
          'commit.gpgSign=false',
          '-c',
          'core.hooksPath=/dev/null',
          ...args,
        ],
        {
          cwd: repo,
          encoding: 'utf8',
          env: { PATH: process.env.PATH, GIT_CONFIG_GLOBAL: '/dev/null', GIT_CONFIG_NOSYSTEM: '1' },
        },
      )
    git('init', '-q', '--object-format=sha1')
    git('add', 'examples')
    git('commit', '-qm', 'Reviewed example')
    const base = git('rev-parse', 'HEAD').trim()
    const command = (operation: string, ...args: string[]) =>
      JSON.parse(
        execFileSync(
          join(cwd, '.local/bin/ensemble'),
          ['snapshot', operation, '--repo', repo, '--portfolio', '--commit', base, ...args],
          { cwd, encoding: 'utf8' },
        ),
      )
    const output = join(temp, 'chosen.json')
    const plan = 'examples/intake/portfolio.json'
    const survey = command('prepare', '--out', output, plan)
    const repeated = command('check', plan, output)
    return { raw: readFileSync(output, 'utf8'), survey, repeated }
  } finally {
    rmSync(temp, { recursive: true, force: true })
  }
}

// The normal CI server has no local model. Simulate only its profile and
// reply here. The real transaction and rollback use PostgreSQL in
// TestLocalSolvePinsAndRollback. The private file stays in the renderer.
test('a local comparison starts only the selected source and retries with the same key', async ({
  page,
}) => {
  const hash = (s: string) => createHash('sha256').update(s).digest('hex')
  test.setTimeout(90000)
  const { raw, survey, repeated } = prepareComparison()
  const profile = hash('ensemble-qwen3-4b\n' + survey.selection.checker)
  const hidden = 'Profile'
  expect(raw).not.toContain('profile.js')
  expect(repeated.action).toBe('matched')
  expect(survey.action).toBe('created')
  const launch: { key: string; body: string }[] = []
  const sent: string[] = []
  page.on('request', (req) => {
    if (req.postData()) sent.push(req.postData()!)
  })
  await page.route('**/v1/overview', async (route) => {
    const res = await route.fetch()
    if (!res.ok()) {
      await route.fulfill({ response: res })
      return
    }
    await route.fulfill({
      response: res,
      json: { ...(await res.json()), device: true, deviceBinding: profile },
    })
  })
  await page.route('**/local-solves', async (route) => {
    const req = route.request()
    expect(req.headers()['x-ensemble-device']).toBe(profile)
    expect(req.headers()['x-ensemble-view']).toContain('/product/alex/admin')
    launch.push({ key: req.headers()['idempotency-key'], body: req.postData()! })
    await route.fulfill({ status: 503, json: { error: 'Unable to read the receipt.' } })
  })
  await login(page)
  const upload = (s: string) => ({
    name: 'review.json',
    mimeType: 'application/json',
    buffer: Buffer.from(s),
  })
  const invalid = JSON.parse(raw)
  invalid.checks.helpers[0].Function = 'bad'
  await page.getByLabel('Import JSON snapshot').setInputFiles(upload(JSON.stringify(invalid)))
  await expect(page.getByRole('alert').filter({ hasText: 'Each check target' })).toBeVisible()
  await page.getByLabel('Import JSON snapshot').setInputFiles(upload(raw))
  const dialog = page.getByRole('dialog', { name: 'Review product source' })
  await expect(dialog).toBeVisible()
  await expect(dialog).toContainText('currentInvitation()')
  await expect(dialog).toContainText('destination()')
  const compare = dialog.getByLabel('Add portfolio survey')
  for (const invalid of [
    { ...survey, sha256: hash('wrong') },
    { ...survey, pairStatements: true },
    { ...survey, selection: { ...survey.selection, selected: hidden } },
    { ...survey, selection: { ...survey.selection, checker: hash('changed') } },
  ]) {
    await compare.setInputFiles(upload(JSON.stringify(invalid)))
    await expect(dialog.getByRole('alert')).toContainText('Review stopped')
    await expect(dialog.getByRole('button', { name: 'Import to workspace' })).toBeDisabled()
  }
  await compare.setInputFiles(upload(JSON.stringify(survey)))
  const comparison = dialog.getByRole('region', { name: 'Portfolio comparison' })
  await expect(comparison).toContainText(hidden)
  await expect(comparison).toContainText('All checks passed')
  await expect(comparison).toContainText('152 of 405')
  await expect(comparison).toContainText('23 of 48')
  await expect(comparison.getByRole('columnheader')).toHaveCount(3)
  await expect(comparison.getByRole('rowheader', { name: /Invitation return/ })).toContainText(
    'Selected',
  )
  await comparison.getByText('Selected brief and checker').click()
  await expect(comparison.getByText(survey.selection.checker)).toBeVisible()
  await dialog.getByRole('button', { name: 'Remove survey' }).click()
  await compare.setInputFiles(upload(JSON.stringify(repeated)))
  await expect(comparison).toContainText('Invitation return')
  expect(launch).toEqual([])
  await dialog.getByLabel('Goal for the team').fill('Make setup easier')
  await dialog.getByRole('button', { name: 'Start or resume mission' }).click()
  await expect(dialog.getByRole('alert')).toContainText('Retry here')
  await expect(dialog.getByLabel('Goal for the team')).toBeDisabled()
  await dialog.getByRole('button', { name: 'Retry launch' }).click()
  await expect.poll(() => launch.length).toBe(2)
  expect(launch[0]).toEqual(launch[1])
  expect(launch[0].key).toMatch(/^console-[a-f0-9]{64}$/)
  expect(JSON.parse(launch[0].body)).toEqual({
    source: Buffer.from(raw).toString('base64'),
    sha256: hash(raw),
    binding: profile,
    goal: 'Make setup easier',
  })
  expect(sent.join('')).not.toContain(hidden)
  expect(sent.join('')).not.toContain(survey.selection.portfolioSHA256)
})

test('review the ordered fields of a signup event before sending its examples', async ({
  page,
}) => {
  await login(page)
  const fixture = JSON.parse(readFileSync('../examples/signup.json', 'utf8'))
  const name = 'Signup event ' + randomUUID()
  const upload = (objectFields: unknown) =>
    page.getByLabel('Import JSON snapshot').setInputFiles({
      name: 'signup.json',
      mimeType: 'application/json',
      buffer: Buffer.from(
        JSON.stringify({ ...fixture, name, checks: { ...fixture.checks, objectFields } }),
      ),
    })
  for (const fields of [
    true,
    [],
    ['verified', 'completed'],
    ['a', 'b', 'b'],
    ['a', 'b', '__proto__'],
    ['a', 1, 'c'],
  ]) {
    await upload(fields)
    await expect(page.getByRole('alert')).toContainText('distinct object fields')
  }
  await upload(fixture.checks.objectFields)
  const dialog = page.getByRole('dialog', { name: 'Review product source' })
  await expect(dialog).toContainText('One object with 3 fields in order')
  await expect(dialog.getByText('verified, completed, required', { exact: true })).toBeVisible()
  await expect(dialog).not.toContainText('"expect"')
  await dialog.getByRole('button', { name: 'Import to workspace' }).click()
  await expect(page.locator('.memberLine').filter({ hasText: name })).toBeVisible()
  const overview = await (await page.request.get('/v1/overview')).json()
  const saved = overview.sources.find((s: { name: string }) => s.name === name)
  expect(saved).toBeTruthy()
  expect(JSON.stringify(saved)).not.toContain('objectFields')
  expect(JSON.stringify(saved)).not.toContain('"args"')
})
