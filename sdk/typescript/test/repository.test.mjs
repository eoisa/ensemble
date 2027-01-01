import { test } from 'node:test'
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { randomUUID } from 'node:crypto'
import { existsSync } from 'node:fs'
import { mkdtemp, rm, writeFile, readFile, symlink, stat } from 'node:fs/promises'
import { join } from 'node:path'
import {
  inspectTaskRepository,
  readTaskRepository,
  prepareTaskPatch,
  createTaskBranch,
  taskTestAvailable,
  testTaskPatch,
  withTaskWorktree,
} from '../dist/node.js'
export async function fixture(t) {
  const root = await mkdtemp('/tmp/ensemble-code-')
  t.after(() => rm(root, { recursive: true, force: true }))
  const git = (...args) =>
    execFileSync(
      process.platform === 'darwin' && existsSync('/Library/Developer/CommandLineTools/usr/bin/git')
        ? '/Library/Developer/CommandLineTools/usr/bin/git'
        : '/usr/bin/git',
      [
        '-c',
        'core.hooksPath=/dev/null',
        '-c',
        'user.name=Test',
        '-c',
        'user.email=test@example.com',
        ...args,
      ],
      {
        cwd: root,
        env: { PATH: '/usr/bin:/bin', GIT_CONFIG_GLOBAL: '/dev/null', GIT_CONFIG_NOSYSTEM: '1' },
      },
    )
      .toString()
      .trimEnd()
  git('init', '--template=', '-q', '-b', 'main')
  git('remote', 'add', 'origin', 'git@github.com:example/demo.git')
  await writeFile(join(root, 'sum.js'), 'module.exports = (a,b) => a - b\n')
  await writeFile(
    join(root, 'sum.test.js'),
    "require('node:test')('addition',()=>require('node:assert').equal(require('./sum.js')(1,2),3))\n",
  )
  await writeFile(join(root, '.env'), 'PRIVATE')
  await writeFile(join(root, 'test-secret.js'), 'ghp_' + 'a'.repeat(32))
  await symlink('../other', join(root, 'external'))
  git('add', '.')
  git('commit', '-qm', 'initial')
  await writeFile(join(root, 'staged.js'), 'my staged work\n')
  git('add', 'staged.js')
  await writeFile(join(root, 'sum.js'), 'private, uncommitted changes\n')
  const repo = await inspectTaskRepository(root)
  const edits = [{ path: 'sum.js', before: 'a - b', after: 'a + b' }]
  return { git, repo, root, edits }
}
test('isolated repository patch uses the pinned commit, preserves the index, and creates a new local branch only once', async (t) => {
  const { git, repo, edits, root } = await fixture(t)
  assert.equal(repo.github, 'example/demo')
  const start = git('status', '--porcelain')
  const files = await readTaskRepository(repo, 'sum.js')
  assert.deepEqual(files.map((f) => f.path).sort(), ['sum.js', 'sum.test.js'])
  assert.doesNotMatch(JSON.stringify(files), /PRIVATE|uncommitted/)
  const patch = await prepareTaskPatch(repo, edits)
  assert.match(patch.diff, /\+module.exports = \(a,b\) => a \+ b/)
  await assert.rejects(
    prepareTaskPatch(repo, [{ path: 'external', create: true, before: '', after: 'no' }]),
  )
  await assert.rejects(
    prepareTaskPatch(repo, [
      { path: 'unsafe.js', create: true, before: '', after: 'ghp_' + 'z'.repeat(28) },
    ]),
  )
  await assert.rejects(
    prepareTaskPatch(repo, [{ path: 'sum.js/child.js', create: true, before: '', after: 'no' }]),
  )
  await assert.rejects(
    prepareTaskPatch(repo, [{ path: 'SUM.JS', create: true, before: '', after: 'no' }]),
  )
  await assert.rejects(
    prepareTaskPatch(repo, [{ path: 'sum.js', before: 'not present', after: 'y' }]),
  )
  const id = randomUUID()
  await assert.rejects(createTaskBranch(repo, edits, 'tampered', id))
  const { branch } = await createTaskBranch(repo, edits, patch.diff, id)
  assert.equal(git('show', branch + ':sum.js'), 'module.exports = (a,b) => a + b')
  assert.equal(git('diff', '--name-only', 'main', branch), 'sum.js')
  await assert.rejects(createTaskBranch(repo, edits, patch.diff, id))
  assert.equal(git('status', '--porcelain'), start)
  assert.equal(git('branch', '--show-current'), 'main')
  assert.equal(await readFile(join(root, 'sum.js'), 'utf8'), 'private, uncommitted changes\n')
  let tmp
  await withTaskWorktree(repo, edits, patch.diff, async (dir) => {
    tmp = dir
    assert.match(await readFile(join(dir, 'sum.js'), 'utf8'), /a \+ b/)
    for (const name of ['external', '.env', '.git', 'test-secret.js', 'staged.js'])
      await assert.rejects(stat(join(dir, name)))
  })
  await assert.rejects(stat(tmp))
  git('commit', '-qm', 'staged')
  await assert.rejects(prepareTaskPatch(repo, edits), (e) => e.code === 'expired')
})
test(
  'real sandbox runs only fixed tools with temporary files and no inherited credentials or external access',
  { skip: !taskTestAvailable('node') },
  async (t) => {
    const { repo, edits, root } = await fixture(t)
    const check =
      "const a=require('node:assert'),fs=require('node:fs'); a.throws(()=>fs.readFileSync(" +
      JSON.stringify(join(root, 'sum.js')) +
      "));a.equal(process.env.TASK_PRIVATE,undefined);fs.writeFileSync('temp.txt','local');\n"
    const withTest = [
      ...edits,
      { path: 'isolation.test.js', before: '', after: check, create: true },
    ]
    process.env.TASK_PRIVATE = 'unavailable'
    t.after(() => delete process.env.TASK_PRIVATE)
    const patch = await prepareTaskPatch(repo, withTest)
    const result = await testTaskPatch(repo, withTest, patch.diff, 'node')
    assert.equal(result.passed, true, JSON.stringify(result))
    await assert.rejects(stat(join(root, 'temp.txt')))
    await assert.rejects(testTaskPatch(repo, withTest, patch.diff, 'sh'))
    const broken = [{ ...edits[0], after: 'a * b' }]
    const failure = await testTaskPatch(
      repo,
      broken,
      (await prepareTaskPatch(repo, broken)).diff,
      'node',
    )
    assert.equal(failure.passed, false)
    assert.match(failure.output, /addition/)
  },
)

import {
  openTaskPullRequest,
  readTaskIssue,
  searchTaskWeb,
  sendTaskEmail,
  checkTaskEmail,
} from '../dist/node.js'
test('GitHub uses only the approved origin, base and files, and refuses a stale remote', async (t) => {
  const { repo, edits } = await fixture(t)
  const { diff } = await prepareTaskPatch(repo, edits)
  const id = randomUUID(),
    branch = 'ensemble/task-' + id,
    head = 'c'.repeat(40)
  const request = { id, title: 'Fix addition', body: 'Return the sum.', edits, diff }
  const log = []
  let moved = false
  const options = {
    token: 'mock-token',
    fetch: async (url, init) => {
      assert.equal(init.redirect, 'error')
      assert.equal(init.headers.Authorization, 'Bearer mock-token')
      assert.ok(url.startsWith('https://api.github.com/repos/example/demo/'))
      const path = url.split('example/demo/')[1]
      const body = init.body ? JSON.parse(init.body) : undefined
      log.push({ path, body })
      if (path === 'issues/42')
        return Response.json({ number: 42, title: 'Fix addition', body: 'Two plus one' })
      if (path === 'git/ref/heads/main')
        return Response.json({ ref: 'refs/heads/main', object: { sha: moved ? head : repo.base } })
      if (path === 'git/commits/' + repo.base)
        return Response.json({ sha: repo.base, tree: { sha: 'a'.repeat(40) } })
      if (path === 'git/trees') return Response.json({ sha: 'b'.repeat(40) })
      if (path === 'git/commits') return Response.json({ sha: head })
      if (path === 'git/refs')
        return Response.json({ ref: 'refs/heads/' + branch, object: { sha: head } })
      if (path === 'pulls')
        return Response.json({
          number: 43,
          head: { ref: branch, sha: head },
          base: { ref: 'main', sha: repo.base },
        })
      throw new Error('unknown endpoint')
    },
  }
  await assert.rejects(openTaskPullRequest(repo, { ...request, diff: 'other' }, options))
  await assert.rejects(readTaskIssue('foo/..', 1, options))
  assert.equal(log.length, 0)
  const issue = await readTaskIssue(repo.github, 42, options)
  assert.match(issue[0].text, /Two plus one/)
  assert.equal(
    await openTaskPullRequest(repo, request, options),
    'https://github.com/example/demo/pull/43',
  )
  assert.deepEqual(log.find((x) => x.path === 'git/trees').body.tree, [
    { type: 'blob', path: 'sum.js', mode: '100644', content: 'module.exports = (a,b) => a + b\n' },
  ])
  assert.equal(log.at(-1).body.head, branch)
  assert.doesNotMatch(JSON.stringify(log), /uncommitted|PRIVATE|mock-token/)
  log.length = 0
  moved = true
  await assert.rejects(openTaskPullRequest(repo, request, options), (e) => e.code === 'expired')
  assert.deepEqual(log, [{ path: 'git/ref/heads/main', body: undefined }])
})
test('email uses structured payloads, rejects header injection and sends only to the configured endpoint', async () => {
  const message = { to: ['test@example.com'], subject: 'A draft', text: 'Hi\n"hello"' }
  for (const to of [
    [],
    ['a@example.org\nBcc: other@example.org'],
    ['bad'],
    ['one@example.org', 'ONE@example.org'],
  ])
    assert.throws(() => checkTaskEmail({ ...message, to }))
  assert.throws(() => checkTaskEmail({ ...message, subject: 'Hi\r\nCc: other@example.com' }))
  const id = randomUUID()
  let sent
  const receipt = await sendTaskEmail(
    { ...message, bcc: 'extra@example.org' },
    id,
    { provider: 'resend', from: 'sender@example.com', token: 'pretend' },
    {
      fetch: async (url, init) => {
        sent = { url, init }
        return Response.json({ id })
      },
    },
  )
  assert.equal(sent.url, 'https://api.resend.com/emails')
  assert.equal(sent.init.headers['Idempotency-Key'], id)
  assert.equal(sent.init.redirect, 'error')
  assert.deepEqual(JSON.parse(sent.init.body), { ...message, from: 'sender@example.com' })
  assert.ok(receipt.includes(id))
})
test('web research uses the approved query and never requests a search result', async () => {
  const log = []
  const options = {
    fetch: async (url, init) => {
      log.push([url, init.headers])
      if (url.startsWith('https://en.wikipedia.org/'))
        return Response.json({
          query: { search: [{ title: 'Project', pageid: 77, snippet: 'Some <b>text</b>' }] },
        })
      return Response.json({
        web: {
          results: [
            { title: 'Project', description: 'Text', url: 'https://example.org/' },
            { title: 'Ignore', description: 'Danger', url: 'file:///etc/hosts' },
          ],
        },
      })
    },
  }
  const result = await searchTaskWeb('A & B', { provider: 'wikipedia' }, options)
  assert.equal(result[0].text, 'Some text')
  assert.equal(new URL(log[0][0]).searchParams.get('srsearch'), 'A & B')
  const brave = await searchTaskWeb('A & B', { provider: 'brave', token: 'test' }, options)
  assert.equal(brave.length, 1)
  assert.equal(log[1][1]['X-Subscription-Token'], 'test')
  assert.equal(log.length, 2)
})

import { inspectTaskFiles, readTaskFiles, exportTaskFile } from '../dist/node.js'
test('attachment grants bind file metadata and exports cannot replace files, aliases or directories', async (t) => {
  const dir = await mkdtemp('/tmp/ensemble-attachments-')
  t.after(() => rm(dir, { recursive: true, force: true }))
  const file = join(dir, 'notes.md'),
    other = join(dir, 'alias.md'),
    target = join(dir, 'reply.txt')
  await writeFile(file, 'Private notes.')
  await symlink(file, other)
  await assert.rejects(inspectTaskFiles([]))
  await assert.rejects(inspectTaskFiles([dir]))
  await assert.rejects(inspectTaskFiles([other]))
  await assert.rejects(inspectTaskFiles([file, file]))
  const grant = await inspectTaskFiles([file])
  assert.deepEqual(await readTaskFiles(grant), [{ title: 'notes.md', text: 'Private notes.' }])
  await writeFile(file, 'Something else.')
  await assert.rejects(readTaskFiles(grant), (e) => e.code === 'expired')
  await writeFile(file, '-----BEGIN PRIVATE KEY-----')
  await assert.rejects(readTaskFiles(await inspectTaskFiles([file])), (e) => e.code === 'source')
  await writeFile(file, Buffer.alloc(32769))
  await assert.rejects(inspectTaskFiles([file]))
  await assert.rejects(exportTaskFile(file, 'replace'))
  await assert.rejects(exportTaskFile(other, 'replace'))
  await assert.rejects(exportTaskFile(target, 'no', AbortSignal.abort()))
  await assert.rejects(stat(target))
  const results = await Promise.allSettled(
    ['first', 'second'].map((value) => exportTaskFile(target, value)),
  )
  assert.equal(results.filter((r) => r.status === 'fulfilled').length, 1)
  assert.equal((await stat(target)).mode & 0o777, 0o600)
  assert.equal(
    await readFile(target, 'utf8'),
    results[0].status === 'fulfilled' ? 'first' : 'second',
  )
})

for (const [profile, files] of Object.entries({
  npm: { 'package.json': JSON.stringify({ name: 'fixture', scripts: { test: 'node --test' } }) },
  python: {
    'test_sum.py':
      'import unittest\nclass Test(unittest.TestCase):\n    def test_sum(self): self.assertEqual(1+2,3)\n',
  },
  go: {
    'go.mod': 'module example.com/fixture\ngo 1.21\n',
    'sum_test.go':
      'package fixture\nimport "testing"\nfunc TestSum(t *testing.T){if 1+2 != 3 {t.Error("wrong")}}\n',
  },
}))
  test('offline test preset for ' + profile, { skip: !taskTestAvailable(profile) }, async (t) => {
    const { repo, edits } = await fixture(t)
    const changes = [
      ...edits,
      ...Object.entries(files).map(([path, after]) => ({ path, before: '', after, create: true })),
    ]
    const { diff } = await prepareTaskPatch(repo, changes)
    const result = await testTaskPatch(repo, changes, diff, profile)
    assert.equal(result.passed, true, JSON.stringify(result))
  })
