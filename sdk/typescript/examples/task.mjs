// Run with the directory built by make desktop. A stand-in provider and
// a local approval exercise the real service without sending anything.
import { randomBytes, randomUUID } from 'node:crypto'
import { mkdtemp, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { Ensemble, memoryTaskVault, taskEstimate } from '@eoisa/ensemble'
import { startDesktop } from '@eoisa/ensemble/node'

const dir = resolve(process.argv[2] ?? '.local/desktop')
const root = await mkdtemp(join(tmpdir(), 'task-demo-'))
let runtime
try {
  runtime = await startDesktop({
    root,
    binary: join(dir, 'ensemble'),
    postgresBin: join(dir, 'pgsql', 'bin'),
    applications: [{ id: 'planner', token: randomBytes(32).toString('base64url') }],
  })
  const { tasks } = await Ensemble.connect(runtime.connection)
  const session = { vault: memoryTaskVault(), signal: AbortSignal.timeout(60000) }
  async function invoke({ role, model, input }) {
    if (role === 'Coordinator')
      return JSON.stringify({
        summary: 'Check the timetable and write an invitation.',
        output: 'email',
        reads: [{ source: 'calendar', query: 'demo' }],
        assignments: [{ role: 'Analyst', assignment: 'Find the scheduled time.' }],
      })
    if (!input.includes('10 UTC')) throw new Error('Missing evidence')
    if (role === 'Analyst') return 'The event starts at 10 UTC.'
    if (role === 'Lead')
      return JSON.stringify({
        subject: 'Demo invitation',
        text: 'Join us at 10 UTC.',
        citations: [1],
      })
    if (role === 'Independent-reviewer' && model === 'review') {
      return JSON.stringify({ accepted: true, note: 'Time matches the calendar.' })
    }
    throw new Error('Unexpected role')
  }
  const plan = await tasks.plan(
    {
      id: randomUUID(),
      instruction: 'Draft an invitation to the demo.',
      output: 'auto',
      price: 0,
      models: { defaultModel: 'base', overrides: { 'Independent-reviewer': 'review' } },
      sources: [{ id: 'calendar', description: 'Synthetic calendar' }],
    },
    { ...session, invoke },
  )
  console.log(plan.strategy.summary, taskEstimate(plan).calls, 'calls after planning')
  const done = await tasks.run(plan, {
    ...session,
    invoke,
    approve: async (p) =>
      p.strategy.output === 'email' && p.strategy.reads[0]?.source === 'calendar',
    readers: { calendar: async () => [{ title: 'Calendar', text: 'Demo at 10 UTC' }] },
  })
  console.log(done.draft.text, done.review.note)
  // Verify a denied action cannot reach the external connector.
  await tasks
    .perform(done, {
      ...session,
      action: 'email.send',
      id: randomUUID(),
      payload: done.draft,
      approve: async () => false,
      execute: async () => {
        throw new Error('Unexpected send')
      },
    })
    .then(
      () => {
        throw new Error('Missing approval')
      },
      (error) => {
        if (error.code !== 'denied') throw error
        console.log('Draft only. No email was sent.')
      },
    )
} finally {
  await runtime?.stop()
  await rm(root, { force: true, recursive: true })
}
