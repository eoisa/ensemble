import { test } from 'node:test'
import assert from 'node:assert/strict'
import { randomBytes, randomUUID } from 'node:crypto'
import { mkdtemp, rm } from 'node:fs/promises'
import {
  Ensemble,
  TaskReviewError,
  taskEstimate,
  simpleTask,
  parseTaskStrategy,
  validTaskPath,
  applyTaskEdits,
} from '../dist/index.js'
import { startDesktop } from '../dist/node.js'
const binary = process.env.ENSEMBLE_TEST_BINARY,
  postgresBin = process.env.ENSEMBLE_TEST_POSTGRES
const skip = !binary || !postgresBin ? 'Set ENSEMBLE_TEST_BINARY and ENSEMBLE_TEST_POSTGRES' : false

function session() {
  const values = new Map()
  return {
    async save(step, value) {
      const id = randomUUID()
      values.set(id, { step, value })
      return id
    },
    async load(step, id) {
      const item = values.get(id)
      assert.equal(item?.step, step)
      return item.value
    },
  }
}
const request = () => ({
  id: randomUUID(),
  price: 7,
  instruction: 'Write a message to announce the Ochre project',
  output: 'auto',
  sources: [{ id: 'notes', description: 'Allowed notes' }],
  models: { defaultModel: 'normal-model', overrides: { 'Independent-reviewer': 'review-model' } },
})
const strategy = () => ({
  summary: 'Prepare the team announcement',
  output: 'email',
  reads: [{ source: 'notes', query: 'Ochre' }],
  assignments: [{ role: 'Researcher', assignment: 'Confirm the launch date' }],
})
test('task plans never elevate read, role or edit authority', () => {
  const r = request()
  for (const s of [
    { ...strategy(), reads: [{ source: 'repository', query: '*' }] },
    { ...strategy(), output: 'change' },
    { ...strategy(), assignments: [{ role: 'Operator', assignment: 'send' }] },
    { ...strategy(), reads: [...strategy().reads, ...strategy().reads] },
  ])
    assert.throws(() => parseTaskStrategy(r, s))
  assert.throws(() => parseTaskStrategy({ ...r, output: 'answer' }, strategy()))
  for (const path of [
    '../foo',
    './test',
    '/abs',
    'a//b',
    'a/.Git/config',
    'a/.env.local',
    'a/cert.pem',
    '.github/workflows/test.yml',
    'private.key',
    'a/b\\c',
    'a/\u202eexe',
  ])
    assert.equal(validTaskPath(path), false, path)
  const files = new Map([['index.js', 'one two two']])
  assert.throws(() => applyTaskEdits(files, [{ path: 'index.js', before: 'two', after: 'hello' }]))
  assert.throws(() => applyTaskEdits(files, [{ path: 'absent', before: 'one', after: 'hello' }]))
  assert.deepEqual(
    [
      ...applyTaskEdits(files, [
        { path: 'index.js', before: 'one', after: '$&' },
        { create: true, path: 'test.js', before: '', after: 'test' },
      ]),
    ],
    [
      ['index.js', '$& two two'],
      ['test.js', 'test'],
    ],
  )
  assert.equal(files.get('index.js'), 'one two two')
})

test(
  'task approval, source and model isolation, durable review, one-time effects and cancellation',
  { skip, timeout: 90000 },
  async (t) => {
    const root = await mkdtemp('/tmp/ensemble-tasks-')
    const runtime = await startDesktop({
      root,
      binary,
      postgresBin,
      applications: [{ id: 'host', token: randomBytes(32).toString('base64url') }],
    })
    t.after(async () => {
      await runtime.stop()
      await rm(root, { recursive: true, force: true })
    })
    const client = await Ensemble.connect(runtime.connection)
    const tasks = client.tasks
    assert.equal(tasks.supported, true)
    assert.equal(client.identity.access, 'workflows')
    const vault = session()
    const models = [],
      history = []
    let accepted = true
    const options = {
      vault,
      signal: AbortSignal.timeout(60000),
      onChange(w) {
        history.push(w)
      },
      async invoke(c) {
        models.push([c.role, c.model])
        switch (c.role) {
          case 'Coordinator':
            assert.doesNotMatch(c.input, /secret-first/)
            return JSON.stringify(strategy())
          case 'Researcher':
            assert.match(c.input, /secret-first/)
            return 'specialist-only'
          case 'Lead':
            assert.match(c.input, /specialist-only/)
            return JSON.stringify({ subject: 'Ochre', text: 'Monday', citations: [1] })
          case 'Independent-reviewer':
            assert.doesNotMatch(c.input, /specialist-only/)
            assert.match(c.input, /secret-first/)
            return JSON.stringify({ accepted, note: accepted ? 'Looks good' : 'Date not checked' })
          default:
            throw new Error('unexpected role')
        }
      },
      readers: {
        notes: async (q) => {
          assert.equal(q, 'Ochre')
          return [{ title: 'Notes', text: 'secret-first Monday' }]
        },
      },
      approve: async () => true,
    }
    await assert.rejects(
      tasks.plan(request(), { ...options, vault: undefined }),
      (e) => e.code === 'input',
    )
    assert.equal(models.length, 0)
    const natural = {
      id: randomUUID(),
      instruction: 'Please update the launch scheduler.',
      models: { defaultModel: 'default' },
      price: 0,
      canAskFor: ['repository'],
    }
    const question = {
      summary: 'Choose a project folder.',
      output: 'change',
      reads: [],
      assignments: [],
      question: { text: 'Which project should I change?', source: 'repository' },
    }
    const info = await tasks.plan(natural, {
      vault: session(),
      invoke: async (c) => {
        assert.equal(JSON.parse(c.input).output, 'auto')
        assert.deepEqual(JSON.parse(c.input).sources, [])
        return JSON.stringify(question)
      },
    })
    assert.deepEqual(taskEstimate(info), { calls: 0, budget: 0, agents: [] })
    assert.equal(simpleTask(info), false)
    await assert.rejects(tasks.run(info, options), (e) => e.code === 'input')
    assert.throws(() =>
      parseTaskStrategy(info.request, {
        ...question,
        question: { text: 'Read more?', source: 'graph' },
      }),
    )
    assert.throws(() =>
      parseTaskStrategy(info.request, {
        ...question,
        reads: [{ source: 'repository', query: 'file' }],
      }),
    )
    const direct = {
      ...info,
      strategy: { output: 'email', summary: 'Write a message.', reads: [], assignments: [] },
    }
    assert.equal(simpleTask(direct), true)
    assert.equal(simpleTask({ ...direct, request: { ...direct.request, price: 1 } }), false)
    assert.equal(
      simpleTask({
        ...direct,
        request: { ...direct.request, sources: [{ id: 'files', description: 'Files' }] },
      }),
      false,
    )
    const p = await tasks.plan(request(), options)
    assert.equal(taskEstimate(p).budget, 21)
    await assert.rejects(
      tasks.run({ ...p, strategy: { ...p.strategy, summary: 'changed' } }, options),
      (e) => e.code === 'expired',
    )
    await assert.rejects(tasks.run(p, { ...options, readers: {} }), (e) => e.code === 'source')
    await assert.rejects(
      tasks.run(p, { ...options, approve: async () => false }),
      (e) => e.code === 'denied',
    )
    assert.equal(models.length, 1)
    const d = await tasks.run(p, options)
    assert.deepEqual(models, [
      ['Coordinator', 'normal-model'],
      ['Researcher', 'normal-model'],
      ['Lead', 'normal-model'],
      ['Independent-reviewer', 'review-model'],
    ])
    assert.equal(d.draft.subject, 'Ochre')
    assert.deepEqual(
      await (await Ensemble.connect(runtime.connection)).tasks.result(p, d.workflow, { vault }),
      d,
    )
    let calls = 0
    const effect = {
      ...options,
      id: randomUUID(),
      action: 'email.send',
      payload: { to: 'test@example.com' },
      execute: async ({ to }) => {
        calls++
        assert.equal(to, 'test@example.com')
        return 'mail receipt'
      },
    }
    await assert.rejects(
      tasks.perform(d, { ...effect, id: randomUUID(), approve: async () => false }),
      (e) => e.code === 'denied',
    )
    await assert.rejects(tasks.perform(d, { ...effect, id: randomUUID(), action: 'code.pull' }))
    assert.equal(calls, 0)
    assert.equal(
      await tasks.perform(d, {
        ...effect,
        approve: async (payload) => {
          payload.to = 'bad'
          return true
        },
      }),
      'mail receipt',
    )
    assert.equal(await tasks.perform(d, effect), 'mail receipt')
    await assert.rejects(
      tasks.perform(d, { ...effect, payload: { to: 'another@example.test' } }),
      (e) => e.code === 'expired',
    )
    await assert.rejects(tasks.perform(d, { ...effect, id: randomUUID() }))
    assert.equal(calls, 1)
    for (const w of history)
      assert.doesNotMatch(
        JSON.stringify(w),
        /secret-first|Ochre|normal-model|test@example|specialist-only|mail receipt/,
      )
    assert.equal((await tasks.get(d.workflow).detail()).spent, 21)
    const inventory = await Array.fromAsync(tasks.all())
    assert.ok(inventory.some((r) => r.id === p.workflow))
    const phases = await Array.fromAsync(tasks.history(p.request.id))
    assert.ok(phases.length >= 4)
    assert.ok(phases.every((row) => row.taskId === p.request.id))
    assert.deepEqual(
      new Set(phases.map((row) => row.kind)),
      new Set(['task.plan', 'task.run', 'task.action']),
    )
    const shared = await tasks.run(await tasks.plan(request(), options), options)
    let release,
      approvals = 0,
      dispatched = 0
    const barrier = new Promise((resolve) => {
      release = resolve
    })
    const competing = {
      ...effect,
      signal: AbortSignal.timeout(10000),
      approve: async () => {
        if (++approvals === 2) release()
        await barrier
        return true
      },
      execute: async () => {
        dispatched++
        return 'only once'
      },
    }
    const other = (await Ensemble.connect(runtime.connection)).tasks
    const attempts = await Promise.allSettled(
      [tasks, other].map((client) => client.perform(shared, { ...competing, id: randomUUID() })),
    )
    assert.equal(approvals, 2)
    assert.equal(dispatched, 1)
    assert.equal(attempts.find((a) => a.status === 'fulfilled')?.value, 'only once')
    assert.equal(attempts.find((a) => a.status === 'rejected')?.reason.code, 'task_dispatched')
    const d2 = await tasks.run(await tasks.plan(request(), options), options)
    await assert.rejects(
      tasks.perform(d2, {
        ...effect,
        id: randomUUID(),
        execute: async () => {
          calls++
          throw new Error('lost receipt')
        },
      }),
      /lost receipt/,
    )
    await assert.rejects(tasks.perform(d2, { ...effect, id: randomUUID() }))
    assert.equal(calls, 2)
    accepted = false
    const rejected = await tasks.plan(request(), options)
    await assert.rejects(
      tasks.run(rejected, options),
      (e) => e instanceof TaskReviewError && e.note === 'Date not checked',
    )
    const cancel = new AbortController()
    await assert.rejects(
      tasks.plan(request(), {
        ...options,
        signal: cancel.signal,
        invoke: async () => {
          cancel.abort()
          return 'late'
        },
      }),
    )
    assert.equal((await tasks.get(history.at(-1).id).detail()).state, 'cancelled')
  },
)
