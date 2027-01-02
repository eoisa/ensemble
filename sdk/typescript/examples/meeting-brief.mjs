// Run with the directory produced by 'make desktop'. This disposable
// integration needs no provider account, network or existing workspace.
import { randomBytes, randomUUID } from 'node:crypto'
import { mkdtemp, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { Ensemble } from '@eoisa/ensemble'
import { startDesktop } from '@eoisa/ensemble/node'

if (!process.argv[2]) throw new Error('Provide the path to the Ensemble runtime')
const dir = resolve(process.argv[2])
const root = await mkdtemp(join(tmpdir(), 'ensemble-example-'))
let runtime
try {
  runtime = await startDesktop({
    root,
    binary: join(dir, 'ensemble'),
    postgresBin: join(dir, 'pgsql', 'bin'),
    applications: [{ id: 'briefs', token: randomBytes(32).toString('base64url') }],
  })
  const client = await Ensemble.connect(runtime.connection)
  const ref = randomUUID()
  const notes = 'The team will review accessibility on Monday.'
  const steps = []
  // In a real app each tool can call a database, a model or another
  // service. The host chooses each permission and its argument parser.
  function add(id, role, depends, execute) {
    const name = 'briefs.' + id
    const permission = id === 'notes' ? 'meetings.read' : 'evidence.read'
    client.tools.register({
      name,
      permission,
      parse: (value) => {
        if (value !== ref) throw new Error('Unexpected request')
        return value
      },
      execute,
    })
    steps.push({ id, role, tool: name, permission, input: ref, depends, maximum: 0, timeout: 30 })
  }
  add('notes', 'researcher', [], async () => ({ output: notes }))
  add('draft', 'lead', ['notes'], async (_, ctx) => ({
    output: 'Upcoming review\n' + ctx.dependencies.notes,
  }))
  add('check', 'reviewer', ['draft', 'notes'], async (_, ctx) => ({
    output: 'Checked against the meeting',
    accepted: ctx.dependencies.draft === 'Upcoming review\n' + ctx.dependencies.notes,
  }))
  const plan = {
    kind: 'meeting.brief',
    goal: ref,
    deliverable: 'brief',
    result: 'draft',
    reviewer: 'check',
    steps,
    budget: 0,
    forum: true,
  }
  const job = await client.workflows.create(plan, { idempotencyKey: ref })
  const records = new Map()
  const vault = {
    async save(step, text) {
      const key = randomUUID()
      records.set(key, { step, text })
      return key
    },
    async load(step, key) {
      const row = records.get(key)
      if (!row || row.step !== step) throw new Error('Missing local evidence')
      return row.text
    },
  }
  const done = await job.run({ plan, vault, signal: AbortSignal.timeout(30000) })
  if (done.state !== 'delivered') throw new Error('Brief did not pass review')
  console.log(await vault.load(plan.result, await job.result()))
} finally {
  await runtime?.stop()
  await rm(root, { recursive: true, force: true })
}
