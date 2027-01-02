import { test } from 'node:test'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { setTimeout as delay } from 'node:timers/promises'
import assert from 'node:assert/strict'
import { mkdtemp, rm, readFile } from 'node:fs/promises'
import { randomBytes } from 'node:crypto'
import { join } from 'node:path'
import { Ensemble, EnsembleError } from '../dist/index.js'
import { desktopConnection, startDesktop } from '../dist/node.js'
const binary = process.env.ENSEMBLE_TEST_BINARY,
  postgresBin = process.env.ENSEMBLE_TEST_POSTGRES
const skip = !binary || !postgresBin ? 'Set ENSEMBLE_TEST_BINARY and ENSEMBLE_TEST_POSTGRES' : false
const secret = () => randomBytes(32).toString('base64url')
test('desktop model calls are role-bound, capped and revocable', { skip, timeout: 90000 }, async (t) => {
  const root = await mkdtemp('/tmp/ensemble-models-')
  const applications = [
    { id: 'owlfred', token: secret(), full: true },
    { id: 'limited', token: secret() },
  ]
  const runtime = await startDesktop({ root, binary, postgresBin, applications })
  t.after(async () => {
    await runtime.stop()
    await rm(root, { force: true, recursive: true })
  })
  const client = await Ensemble.connect(runtime.connection)
  const limited = await Ensemble.connect(desktopConnection(runtime.socket, applications[1].token))
  assert.equal(client.identity.applicationModels, true)
  assert.ok(!limited.identity.applicationModels)
  const launch = async (maxCalls = 12, deliverable = 'report') => {
    const authorization = { grant: crypto.randomUUID(), maxCalls }
    const draft = {
      goal: 'Review the onboarding flow.',
      mode: 'connected',
      deliverable,
      applicationModel: authorization,
    }
    const review = await client.missions.preview(draft)
    await assert.rejects(client.missions.create(draft))
    await assert.rejects(
      client.missions.create({
        ...draft,
        applicationModel: { ...authorization, maxCalls: maxCalls + 1 },
        previewId: review.id,
      }),
    )
    const mission = await client.missions.create({ ...draft, previewId: review.id })
    return { mission, authorization }
  }
  const { mission, authorization } = await launch()
  const body = { grant: authorization.grant, revision: 1, generation: 1 }
  await assert.rejects(
    limited.missions.get(mission.id).api.claimApplicationTurn({ body }),
    (e) => e.status === 403,
  )
  await assert.rejects(
    mission.api.claimApplicationTurn({ body: { ...body, grant: crypto.randomUUID() } }),
    (e) => e.status === 403,
  )
  const routes = { defaultModel: 'private-default', overrides: { reviewer: 'private-review' } }
  const calls = []
  let lead = 0
  const done = await mission.runModels({
    authorization,
    models: routes,
    signal: AbortSignal.timeout(25000),
    async invoke(c) {
      calls.push([c.role, c.model])
      routes.overrides.reviewer = 'ignored-change'
      assert.ok(c.system && JSON.parse(c.input))
      if (c.role !== 'lead')
        return JSON.stringify({ kind: 'report', text: 'I found no direct evidence of a change.' })
      if (++lead === 1)
        return JSON.stringify({
          kind: 'fork',
          text: 'Gather independent evidence',
          team: ['coordinator', 'researcher', 'reviewer', 'analyst'].map((role) => ({
            role,
            name: role,
            goal: 'Review onboarding as ' + role,
          })),
        })
      if (lead === 2) return JSON.stringify({ kind: 'read', path: 'src/invite.js' })
      return JSON.stringify({
        kind: 'deliver',
        text: 'The current invitation function needs further investigation.',
      })
    },
  })
  const detail = await mission.detail()
  assert.equal(done, 'delivered', JSON.stringify([calls, detail.mission.reason, detail.events?.slice(-3)]))
  assert.equal(detail.mission.applicationCalls, 7)
  assert.deepEqual(calls.map((c) => c[0]).sort(), [
    'analyst',
    'coordinator',
    'lead',
    'lead',
    'lead',
    'researcher',
    'reviewer',
  ])
  for (const [role, model] of calls)
    assert.equal(model, role === 'reviewer' ? 'private-review' : 'private-default')
  assert.doesNotMatch(JSON.stringify(detail), /private-default|private-review|ignored-change/)
  const build = await launch(4, 'change')
  let editing = false
  const builders = []
  const verified = await build.mission.runModels({
    authorization: build.authorization,
    models: { ...routes, overrides: { builder: 'private-builder' } },
    signal: AbortSignal.timeout(20000),
    async invoke(c) {
      builders.push([c.role, c.model])
      if (c.role === 'lead') {
        const artifact = JSON.parse(c.input).verifiedPatches?.[0]
        return JSON.stringify(
          artifact
            ? { kind: 'deliver', text: 'The example checks passed.', artifact }
            : {
                kind: 'fork',
                text: 'Fix navigation after authentication',
                team: [{ role: 'builder', name: 'Editor', goal: 'Preserve the invitation destination' }],
              },
        )
      }
      if (!editing) {
        editing = true
        return JSON.stringify({ kind: 'read', path: 'src/invite.js' })
      }
      return JSON.stringify({
        kind: 'patch',
        text: 'Preserve the destination',
        edits: [
          {
            path: 'src/invite.js',
            before: '  if (returnedFromSignIn) return user.defaultWorkspace;\n',
            after: '',
          },
        ],
      })
    },
  })
  const built = await build.mission.detail()
  assert.equal(
    verified,
    'delivered',
    JSON.stringify([builders, built.mission.reason, built.events?.slice(-4)]),
  )
  assert.deepEqual(builders, [
    ['lead', 'private-default'],
    ['builder', 'private-builder'],
    ['builder', 'private-builder'],
    ['lead', 'private-default'],
  ])
  assert.ok(built.tasks.some((t) => t.role === 'verifier' && t.provider === 'local/sealed-js'))
  const failure = await launch()
  assert.equal(
    await failure.mission.runModels({
      authorization: failure.authorization,
      models: routes,
      signal: AbortSignal.timeout(10000),
      async invoke() {
        throw new Error('confidential provider failure')
      },
    }),
    'blocked',
  )
  assert.doesNotMatch(JSON.stringify(await failure.mission.detail()), /confidential provider failure/)
  const capped = await launch(1)
  let used = 0
  assert.equal(
    await capped.mission.runModels({
      authorization: capped.authorization,
      models: routes,
      signal: AbortSignal.timeout(15000),
      async invoke() {
        used++
        return JSON.stringify({ kind: 'read', path: 'src/invite.js' })
      },
    }),
    'blocked',
  )
  assert.equal(used, 1)
  const pause = await launch()
  let aborted = false
  assert.equal(
    await pause.mission.runModels({
      authorization: pause.authorization,
      models: routes,
      signal: AbortSignal.timeout(15000),
      async invoke(c) {
        c.signal.addEventListener(
          'abort',
          () => {
            aborted = true
          },
          { once: true },
        )
        await pause.mission.pause()
        return JSON.stringify({ kind: 'deliver', text: 'Should not be accepted' })
      },
    }),
    'paused',
  )
  assert.ok(aborted)
  assert.doesNotMatch(JSON.stringify(await pause.mission.detail()), /Should not be accepted/)
  const revise = await launch(3)
  const options = { authorization: revise.authorization, models: routes, signal: AbortSignal.timeout(20000) }
  const state = await revise.mission.runModels({
    ...options,
    async invoke() {
      await revise.mission.steer('Review the invitation path after login.')
      return JSON.stringify({ kind: 'deliver', text: 'superseded answer' })
    },
  })
  assert.equal(state, 'changed')
  const { mission: current } = await revise.mission.detail()
  assert.equal(current.generation, 2)
  assert.equal(current.revision, 2)
  let newCalls = 0
  assert.equal(
    await revise.mission.runModels({
      ...options,
      revision: current.revision,
      generation: current.generation,
      async invoke() {
        return JSON.stringify(
          ++newCalls === 1
            ? { kind: 'read', path: 'src/invite.js' }
            : { kind: 'deliver', text: 'The return path needs a closer look.' },
        )
      },
    }),
    'delivered',
  )
  const revised = await revise.mission.detail()
  assert.equal(revised.mission.applicationCalls, 3)
  assert.doesNotMatch(JSON.stringify(revised), /superseded answer/)
  const ledger = await revise.mission.api.accountUsage()
  assert.equal(ledger.unpricedAttempts, 3)
  assert.equal(ledger.heldMicros, 0)
  assert.equal(ledger.spentMicros, 0)
  assert.deepEqual(ledger.accounts, [])
})
test(
  'managed runtime, two applications, native assignments, vault, review, write and restart',
  { skip, timeout: 120000 },
  async (t) => {
    const root = await mkdtemp('/tmp/ensemble integrations-')
    const applications = [
      { id: 'owlfred', token: secret() },
      { id: 'other', token: secret(), full: true },
    ]
    const config = { root, binary, postgresBin, applications }
    let runtime
    t.after(async () => {
      if (runtime) await runtime.stop()
      await rm(root, { force: true, recursive: true })
    })
    runtime = await startDesktop(config)
    assert.ok(!(await readFile(join(root, 'desktop.json'), 'utf8')).includes(applications[0].token))
    await assert.rejects(startDesktop(config), /already managed/)
    const app = await Ensemble.connect(runtime.connection)
    const other = await Ensemble.connect(desktopConnection(runtime.socket, applications[1].token))
    assert.equal(app.identity.application, 'owlfred')
    await assert.rejects(app.api.overview(), (e) => e instanceof EnsembleError && e.status === 403)
    assert.equal((await other.api.overview()).workspace.id, 'other')
    const steps = [
      { id: 'a', tool: 'search', role: 'researcher' },
      { id: 'b', tool: 'search', role: 'analyst' },
      { id: 'lead', tool: 'summarize', role: 'lead', depends: ['a', 'b'] },
      { id: 'check', tool: 'review', role: 'reviewer', depends: ['lead'] },
      { id: 'save', tool: 'save', role: 'writer', write: true, depends: ['lead', 'check'] },
    ].map((s) => ({ ...s, timeout: 30, input: s.id, permission: s.write ? 'write' : 'read', maximum: 15 }))
    const plan = {
      kind: 'meeting.brief',
      goal: 'private-ref',
      deliverable: 'brief',
      result: 'lead',
      reviewer: 'check',
      budget: 75,
      forum: true,
      steps,
    }
    const create = () => app.workflows.create(plan, { idempotencyKey: 'fixed' })
    const flow = await create()
    assert.equal((await create()).id, flow.id)
    await assert.rejects(other.workflows.get(flow.id).detail(), (e) => e.status === 404)
    await flow.pause()
    assert.equal((await flow.detail()).state, 'paused')
    await flow.resume()
    let calls = 0,
      maxActive = 0,
      active = 0
    const tool = (name, execute) =>
      app.tools.register({
        name,
        permission: name === 'save' ? 'write' : 'read',
        write: name === 'save',
        parse: String,
        execute,
      })
    tool('search', async (input) => {
      maxActive = Math.max(maxActive, ++active)
      await new Promise((r) => setTimeout(r, 80))
      active--
      return { output: 'private meeting ' + input, charge: 3 }
    })
    const models = { defaultModel: 'private-default', overrides: { reviewer: 'private-review' } }
    const routed = []
    app.tools.registerReasoner({
      name: 'summarize',
      permission: 'read',
      parse: String,
      async execute(_, c) {
        routed.push([c.step.role, c.model])
        models.overrides.reviewer = 'changed-after-launch'
        return { output: c.dependencies.a + ' and ' + c.dependencies.b, charge: 2 }
      },
    })
    app.tools.registerReasoner({
      name: 'review',
      permission: 'read',
      parse: String,
      async execute(_, c) {
        routed.push([c.step.role, c.model])
        return { output: 'review', accepted: c.dependencies.lead.includes('private meeting b'), charge: 4 }
      },
    })
    tool('save', async (_, c) => {
      calls++
      assert.equal(c.model, undefined)
      assert.ok(c.dependencies.lead.includes('private meeting a'))
      return { output: 'saved', charge: 1 }
    })
    const records = new Map()
    const vault = {
      async save(k, v) {
        records.set(k, v)
        return 'ref-' + k
      },
      async load(k, ref) {
        assert.equal(ref, 'ref-' + k)
        return records.get(k)
      },
    }
    await assert.rejects(flow.run({ plan, approve: async () => true }), /Missing local model/)
    assert.equal((await flow.detail()).spent, 0)
    const state = await flow.run({
      plan,
      models,
      vault,
      approve: async () => true,
      signal: AbortSignal.timeout(10000),
      pollMs: 120,
    })
    assert.equal(state.state, 'delivered')
    assert.equal(state.spent, 13)
    assert.deepEqual(routed, [
      ['lead', 'private-default'],
      ['reviewer', 'private-review'],
    ])
    assert.doesNotMatch(JSON.stringify(state), /private-default|private-review|changed-after-launch/)
    assert.equal(maxActive, 2)
    assert.equal(calls, 1)
    assert.equal(state.posts.length, 5)
    assert.ok(!JSON.stringify(state).includes('private meeting'))
    const example = await other.missions.create({ goal: 'Make onboarding better.', forum: true })
    const delivered = await example.result({ signal: AbortSignal.timeout(30000) })
    assert.equal(delivered.mission.state, 'delivered')
    assert.ok(delivered.artifacts.length > 0)
    await runtime.stop()
    await assert.rejects(
      startDesktop({ ...config, applications: [{ ...applications[0], token: secret() }, applications[1]] }),
      /Desktop settings changed/,
    )
    runtime = await startDesktop(config)
    const restored = await Ensemble.connect(runtime.connection)
    assert.equal(await restored.workflows.get(flow.id).result(), 'ref-lead')
    assert.equal((await restored.workflows.list()).items.length, 1)
  },
)

test('never adopts unrelated database or socket directories', { skip, timeout: 60000 }, async (t) => {
  const { mkdir, writeFile } = await import('node:fs/promises')
  const root = await mkdtemp('/tmp/ensemble-guard-')
  const applications = [{ id: 'one', token: secret() }]
  const config = { root, binary, postgresBin, applications }
  t.after(() => rm(root, { force: true, recursive: true }))
  const data = join(root, 'postgres')
  await mkdir(data, { mode: 0o700 })
  await writeFile(join(data, 'PG_VERSION'), '17\n')
  await writeFile(join(data, 'postgresql.auto.conf'), 'unchanged')
  await assert.rejects(startDesktop(config), /Unmanaged PostgreSQL/)
  assert.equal(await readFile(join(data, 'postgresql.auto.conf'), 'utf8'), 'unchanged')
  const sockets = join(root, 'sockets')
  await mkdir(sockets, { mode: 0o700 })
  await writeFile(join(sockets, '.ensemble-root'), 'unrelated')
  await assert.rejects(startDesktop({ ...config, root: join(root, 'second'), sockets }), /another runtime/)
})

test(
  'one slot queues independent tasks, cancellation fences a late tool and preserves the debit',
  { skip, timeout: 60000 },
  async (t) => {
    const root = await mkdtemp('/tmp/ensemble-queue-')
    const config = {
      root,
      binary,
      postgresBin,
      applications: [{ id: 'one', token: secret(), workers: 1, budget: 100 }],
    }
    let runtime
    t.after(async () => {
      await runtime?.stop()
      await rm(root, { recursive: true, force: true })
    })
    runtime = await startDesktop(config)
    const app = await Ensemble.connect(runtime.connection)
    const step = { timeout: 20, maximum: 5, role: 'reader', permission: 'read', tool: 'search', input: 'ref' }
    const plan = {
      kind: 'research',
      goal: 'ref',
      deliverable: 'text',
      result: 'a',
      steps: [
        { ...step, id: 'a' },
        { ...step, id: 'b' },
      ],
      budget: 10,
    }
    let working = 0,
      peak = 0,
      calls = 0
    const revoke = app.tools.register({
      name: 'search',
      permission: 'read',
      parse: String,
      execute: async () => {
        peak = Math.max(peak, ++working)
        calls++
        await delay(150)
        working--
        return { output: 'done', charge: 1 }
      },
    })
    const first = await app.workflows.create(plan)
    const done = await first.run({ plan, signal: AbortSignal.timeout(15000) })
    assert.equal(peak, 1)
    assert.equal(calls, 2)
    assert.equal(done.spent, 2)
    assert.equal(done.state, 'delivered')
    revoke()
    const controller = new AbortController()
    let cancelled = false
    app.tools.register({
      name: 'search',
      permission: 'read',
      parse: String,
      execute: async (_, ctx) => {
        ctx.signal.addEventListener(
          'abort',
          () => {
            cancelled = true
          },
          { once: true },
        )
        controller.abort()
        await delay(100)
        return { output: 'late' }
      },
    })
    const next = await app.workflows.create(plan)
    await assert.rejects(
      next.run({ plan, concurrency: 1, signal: controller.signal }),
      (e) => e.name === 'AbortError',
    )
    await next.pause()
    await delay(150)
    assert.ok(cancelled)
    const paused = await next.detail()
    assert.equal(paused.state, 'paused')
    assert.equal(paused.spent, 5)
    assert.equal(paused.tasks[0].output, undefined)
  },
)

test(
  'service closes on lost owner pipe and recovers its managed cluster',
  { skip, timeout: 90000 },
  async (t) => {
    const root = await mkdtemp('/tmp/ensemble-lost-owner-')
    const config = { root, binary, postgresBin, applications: [{ id: 'one', token: secret() }] }
    const worker = spawn(
      process.execPath,
      [
        '--input-type=module',
        '-e',
        `
    import { startDesktop } from './dist/node.js'
    import { Ensemble } from './dist/index.js'
    process.once('message',async config=>{
      const runtime=await startDesktop(config)
      const app=await Ensemble.connect(runtime.connection)
      const plan={kind:'draft',goal:'ref',deliverable:'text',result:'a',budget:0,steps:[{id:'a',role:'reader',tool:'read',permission:'read',input:'ref',maximum:0,timeout:10}]}
      const record=await app.workflows.create(plan)
      process.send({id:record.id,socket:runtime.socket},()=>process.exit(0))
    })
  `,
      ],
      { cwd: new URL('../', import.meta.url), stdio: ['ignore', 'ignore', 'inherit', 'ipc'] },
    )
    let runtime
    t.after(async () => {
      if (worker.exitCode === null && worker.signalCode === null) worker.kill()
      runtime ??= await startDesktop(config)
      await runtime.stop()
      await rm(root, { force: true, recursive: true })
    })
    const exit = once(worker, 'exit')
    const result = once(worker, 'message', { signal: AbortSignal.timeout(25000) })
    worker.send(config)
    const [{ id, socket }] = await result
    assert.equal((await exit)[0], 0)
    const connect = () =>
      Ensemble.connect(desktopConnection(socket, config.applications[0].token), AbortSignal.timeout(1000))
    for (let i = 0; i < 100; i++) {
      if (!(await connect().catch(() => undefined))) break
      await delay(50)
    }
    await assert.rejects(connect())
    runtime = await startDesktop(config)
    const restored = await Ensemble.connect(runtime.connection)
    assert.equal((await restored.workflows.get(id).detail()).state, 'running')
  },
)
