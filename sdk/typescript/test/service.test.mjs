import { test } from 'node:test'
import assert from 'node:assert/strict'
import { spawn, execFile } from 'node:child_process'
import { once } from 'node:events'
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises'
import { createServer } from 'node:net'
import { join } from 'node:path'
import { setTimeout as wait } from 'node:timers/promises'
import { promisify } from 'node:util'
import Ajv from 'ajv/dist/2020.js'
import { Ensemble, operations, createAPI } from '../dist/index.js'
import { authorize } from '../dist/node.js'
const binary = process.env.ENSEMBLE_TEST_BINARY,
  postgresBin = process.env.ENSEMBLE_TEST_POSTGRES
const skip = !binary || !postgresBin ? 'Set ENSEMBLE_TEST_BINARY and ENSEMBLE_TEST_POSTGRES' : false
const exec = promisify(execFile)
const principal = { tenant: 'example', space: 'demo', user: 'alex' }

async function service(t) {
  const root = await mkdtemp('/tmp/ensemble-approval-')
  const data = join(root, 'postgres')
  const env = {
    PATH: postgresBin + ':/usr/bin:/bin',
    HOME: root,
    LANG: 'C',
    LC_ALL: 'C',
    ENSEMBLE_DEMO_DELAY: '80ms',
    ENSEMBLE_CONFIG: join(root, 'config.json'),
  }
  if (process.platform === 'linux') env.LD_LIBRARY_PATH = join(postgresBin, '..', 'lib')
  const run = (cmd, ...args) => exec(join(postgresBin, cmd), args, { env, timeout: 60000 })
  const pg = (...args) => run('pg_ctl', '-D', data, '-w', '-t', '40', ...args)
  let started = false,
    child
  t.after(async () => {
    if (child?.pid && child.exitCode === null && child.signalCode === null) {
      const ended = once(child, 'exit')
      child.kill()
      await ended
    }
    if (started) await pg('-m', 'fast', 'stop')
    await rm(root, { force: true, recursive: true })
  })
  const port = createServer().listen(0, '127.0.0.1')
  await once(port, 'listening')
  const origin = 'http://127.0.0.1:' + port.address().port
  port.close()
  await once(port, 'close')
  await run(
    'initdb',
    '-D',
    data,
    '-U',
    'ensemble_setup',
    '--auth-local=trust',
    '--auth-host=reject',
    '--encoding=UTF8',
    '--locale=C',
  )
  await pg('-l', join(root, 'db.log'), '-o', "-c listen_addresses='' -k " + root + ' -p 55439', 'start')
  started = true
  await run(
    'psql',
    '-X',
    '-v',
    'ON_ERROR_STOP=1',
    '-h',
    root,
    '-p',
    '55439',
    '-U',
    'ensemble_setup',
    '-d',
    'postgres',
    '-c',
    'CREATE ROLE ensemble_runtime LOGIN',
  )
  const dsn = 'host=' + root + ' port=55439 dbname=postgres sslmode=disable user='
  env.ENSEMBLE_DATABASE_URL = dsn + 'ensemble_runtime'
  const config = {
    demo: true,
    origin,
    workspaces: [
      {
        tenant: principal.tenant,
        space: principal.space,
        applications: [{ id: 'owlfred', full: true }],
        policy: { id: principal.space, name: 'SDK conformance', budget: 100000000, maxWorkers: 16 },
        accounts: [{ id: principal.user, name: 'Alex', role: 'admin' }],
      },
    ],
  }
  await writeFile(env.ENSEMBLE_CONFIG, JSON.stringify(config), { mode: 0o600 })
  await exec(binary, ['init'], { env: { ...env, ENSEMBLE_ADMIN_URL: dsn + 'ensemble_setup' } })
  child = spawn(binary, ['serve'], { env, stdio: 'ignore' })
  for (let n = 0; n < 200; n++) {
    if (child.exitCode !== null) throw new Error('test server exited')
    if ((await fetch(origin + '/readyz').catch(() => undefined))?.ok) return origin
    await wait(50)
  }
  throw new Error('test server not ready')
}

async function validated() {
  const spec = JSON.parse(await readFile(new URL('../../../api/openapi.json', import.meta.url)))
  const validator = new Ajv({ strict: false, validateFormats: false })
  const schemas = new Map()
  return async (url, init) => {
    const res = await fetch(url, init)
    if (!res.ok || !res.headers.get('Content-Type')?.startsWith('application/json')) return res
    const path = new URL(url).pathname
    const [name, [method, template]] = Object.entries(operations).find(
      ([, [method, template]]) =>
        init.method === method && new RegExp('^' + template.replace(/\{\w+\}/g, '[^/]+') + '$').test(path),
    )
    if (!schemas.has(name)) {
      const schema =
        spec.paths[template][method.toLowerCase()].responses[res.status].content['application/json'].schema
      schemas.set(name, validator.compile({ components: spec.components, ...schema }))
    }
    const check = schemas.get(name)
    assert.ok(
      check(await res.clone().json()),
      name + ' violated the contract: ' + validator.errorsText(check.errors),
    )
    return res
  }
}

test(
  'browser-approved native grants work with the real service, missions, events and forum',
  { skip, timeout: 120000 },
  async (t) => {
    const endpoint = await service(t)
    const check = await validated()
    let cookie = ''
    const browser = createAPI({
      endpoint,
      fetch: async (url, init) => {
        init.headers.set('Origin', endpoint)
        if (cookie) init.headers.set('cookie', cookie)
        const result = await check(url, init)
        if (result.headers.has('set-cookie')) cookie = result.headers.get('set-cookie').split(';')[0]
        return result
      },
    })
    await browser.login({ body: principal })
    assert.ok(cookie)
    const login = async (access) => {
      const auth = await authorize({
        endpoint,
        ...principal,
        application: 'owlfred',
        access,
        signal: AbortSignal.timeout(10000),
        prompt: async ({ url, match }) => {
          const target = new URL(url)
          assert.equal(target.origin, endpoint)
          const [tag, tenant, space, user, scope, p, state, challenge] = target.hash.slice(1).split('/')
          assert.deepEqual(
            [tag, tenant, space, user, scope],
            ['terminal', principal.tenant, principal.space, principal.user, 'app:' + access + ':owlfred'],
          )
          const port = Number(p)
          const body = {
            ...principal,
            application: 'owlfred',
            access,
            port,
            state,
            challenge,
            control: false,
            match,
          }
          await assert.rejects(
            browser.approveTerminal({ body: { ...body, match: 'INVALID' } }),
            (e) => e.status === 403,
          )
          const { code } = await browser.approveTerminal({ body })
          const callback = 'http://127.0.0.1:' + port + '/ensemble/return?state='
          assert.equal((await fetch(callback + challenge + '&code=' + code)).status, 400)
          assert.equal((await fetch(callback + state + '&code=' + code)).status, 200)
        },
      })
      return Ensemble.connect({ endpoint, token: auth.access, fetch: check })
    }
    const workflows = await login('workflows')
    assert.equal(workflows.identity.application, 'owlfred')
    await workflows.workflows.list()
    await assert.rejects(workflows.missions.list(), (e) => e.status === 403)
    await workflows.api.logoutTerminal()
    await assert.rejects(workflows.api.capabilities(), (e) => e.status === 401)
    const client = await login('full')
    assert.equal(client.identity.role, 'admin')
    assert.equal(client.identity.access, 'full')
    assert.ok(!client.identity.applicationModels)
    const applicationModel = { grant: crypto.randomUUID(), maxCalls: 4 }
    await assert.rejects(
      client.missions.preview({
        goal: 'Reject host model',
        mode: 'connected',
        budget: 1,
        deliverable: 'report',
        applicationModel,
      }),
      (e) => e.status === 403,
    )
    const api = client.api,
      space = client.space
    await api.overview()
    const draft = { goal: 'Make onboarding better.', forum: true }
    const create = () => client.missions.create(draft, { idempotencyKey: 'one-mission' })
    const mission = await create()
    const id = mission.id
    await assert.rejects(
      mission.api.claimApplicationTurn({
        body: { grant: applicationModel.grant, revision: 1, generation: 1 },
      }),
      (e) => e.status === 403,
    )
    await assert.rejects(
      mission.runModels({
        authorization: applicationModel,
        models: { defaultModel: 'unavailable' },
        invoke: async () => '',
      }),
      /desktop connection/,
    )
    assert.equal((await create()).id, id)
    assert.ok((await client.missions.list()).items.some((m) => m.id === id))
    const result = await mission.result({ signal: AbortSignal.timeout(30000) })
    assert.equal(result.mission.state, 'delivered')
    await mission.ask('What assumption guided the plan?')
    assert.ok((await mission.agents.list()).items.length)
    const artifacts = await mission.artifacts.list()
    assert.ok(artifacts.items.length)
    await mission.artifacts.get(artifacts.items[0].id)
    await mission.audit()
    await mission.costs()
    await api.messages({ id })
    await api.activity({ id })
    await mission.forum.traffic()
    const primary = (await mission.forum.threads()).find((t) => t.primary)
    assert.equal(primary.id, result.mission.topic)
    assert.equal((await mission.forum.discussion()).discussion.thread.id, primary.id)
    assert.ok((await Array.fromAsync(mission.conversation.all())).length)
    await api.outcomes()
    await api.tools()
    await api.fleet()
    const thread = await api.createThread({
      space,
      body: { title: 'SDK discussion', private: false, members: [] },
    })
    await api.post({
      id: thread.id,
      body: { text: 'The checks passed.', intent: 'result', allowAgents: false },
    })
    assert.ok((await client.forum.threads()).topics.length)
    assert.equal((await client.forum.discussion(thread.id)).discussion.posts[0].text, 'The checks passed.')
    await browser.logout()
    await assert.rejects(api.overview(), (e) => [401, 403].includes(e.status))
  },
)

test(
  'pair and revoke Owlfred in Chromium',
  {
    skip: skip || (process.env.ENSEMBLE_TEST_BROWSER !== '1' ? 'Run make sdk-browser' : false),
    timeout: 90000,
  },
  async (t) => {
    const { createRequire } = await import('node:module')
    const { chromium } = createRequire(new URL('../../../web/package.json', import.meta.url))('playwright')
    const endpoint = await service(t)
    const browser = await chromium.launch()
    t.after(() => browser.close())
    for (const access of ['workflows', 'full']) {
      const page = await browser.newPage({ viewport: { width: 390, height: 844 } })
      page.setDefaultTimeout(10000)
      const errors = []
      page.on('pageerror', (e) => errors.push(e.message))
      const result = await authorize({
        endpoint,
        ...principal,
        application: 'owlfred',
        access,
        signal: AbortSignal.timeout(20000),
        prompt: async ({ url, match }) => {
          await page.goto(url)
          await page.getByRole('button', { name: 'Continue' }).click()
          await page.getByRole('heading', { name: 'Connect owlfred' }).waitFor()
          await page
            .getByRole('heading', {
              name: access === 'full' ? 'Full delegated access' : 'Application workflows only',
            })
            .waitFor()
          const approve = page.getByRole('button', { name: 'Allow application access' })
          assert.ok(await approve.isDisabled())
          await page.getByLabel('Code from owlfred').fill(match)
          assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
          await approve.click()
        },
      })
      const client = await Ensemble.connect({ endpoint, token: result.access })
      assert.equal(client.identity.access, access)
      await page.getByText('Connected. You can close this tab and return to the application.').waitFor()
      await page.goto(endpoint + '/#workspace')
      const grants = page.getByRole('region', { name: 'Your terminals' })
      await grants.getByText('owlfred · ' + access).waitFor()
      const revoke = grants.getByRole('button', { name: 'Revoke application' })
      await revoke.click()
      await revoke.waitFor({ state: 'detached' })
      await assert.rejects(client.api.capabilities(), (e) => e.status === 401)
      assert.deepEqual(errors, [])
      await page.close()
    }
  },
)
