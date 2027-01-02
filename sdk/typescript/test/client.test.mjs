import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { createAPI, Ensemble, EnsembleError, changes, operations } from '../dist/index.js'
const endpoint = 'http://127.0.0.1:7310'
const json = (body, status = 200) => Response.json(body, { status })
const sse = (...parts) =>
  new Response(
    new ReadableStream({
      start(c) {
        for (const p of parts) c.enqueue(new TextEncoder().encode(p))
        c.close()
      },
    }),
    { headers: { 'Content-Type': 'text/event-stream' } },
  )

test('each OpenAPI operation has a callable method and the exact HTTP method and path', async () => {
  const doc = JSON.parse(await readFile(new URL('../../../api/openapi.json', import.meta.url)))
  const expected = Object.entries(doc.paths).flatMap(([path, methods]) =>
    Object.entries(methods).map(([method, op]) => [op.operationId, method.toUpperCase(), path]),
  )
  assert.equal(Object.keys(operations).length, expected.length)
  for (const [name, verb, path] of expected) {
    let called = false
    const api = createAPI({
      endpoint,
      token: 'secret',
      fetch: async (url, init) => {
        called = true
        assert.equal(init.redirect, 'error')
        assert.equal(init.credentials, 'omit')
        assert.equal(init.headers.get('Authorization'), 'Bearer secret')
        assert.equal(url, endpoint + path.replace(/\{\w+\}/g, 'test'))
        assert.equal(init.method, verb)
        if (verb === 'POST') {
          assert.ok(init.headers.has('Idempotency-Key'))
          const ndjson = ['importCorpus', 'deliveryChecks'].includes(name)
          assert.equal(init.headers.get('Content-Type'), ndjson ? 'application/x-ndjson' : 'application/json')
          assert.equal(init.body, ndjson ? 'data' : '"data"')
        }
        return name === 'events'
          ? sse()
          : name === 'endVoice'
            ? new Response(null, { status: 204 })
            : json({})
      },
    })
    const result = await api[name]({
      id: 'test',
      space: 'test',
      revision: 'test',
      mission: 'test',
      artifact: 'test',
      body: 'data',
    })
    if (name === 'callback') assert.equal(result, endpoint + path)
    else assert.ok(called, name)
  }
})
test('pins identity and preserves the caller retry key and current mission generation', async () => {
  const calls = []
  const client = await Ensemble.connect({
    endpoint,
    fetch: async (url, req) => {
      calls.push({ url, req })
      if (url.endsWith('/capabilities'))
        return json({ version: '1.0', tenant: 't', user: 'u', role: 'member', space: 'w' })
      if (url.endsWith('/missions')) return json({ id: 'abc' })
      if (url.endsWith('/abc')) return json({ mission: { revision: 7, generation: 5 } })
      return json({ code: 'view_changed', error: 'Account changed' }, 409)
    },
  })
  const m = await client.missions.create({ goal: 'Hello' })
  await assert.rejects(
    m.pause({ idempotencyKey: 'fixed' }),
    (e) =>
      e instanceof EnsembleError &&
      e.status === 409 &&
      e.code === 'view_changed' &&
      e.idempotencyKey === 'fixed',
  )
  const { req } = calls.at(-1)
  assert.equal(req.headers.get('X-Ensemble-View'), 't/w/u/member')
  assert.equal(JSON.parse(req.body).generation, 5)
  assert.equal(JSON.parse(req.body).revision, 7)
})
test('refuses insecure endpoints and ambiguous segments before sending credentials', async () => {
  for (const url of [
    'http://example.org',
    'https://user@example.org',
    'https://host/path',
    'http://127.0.0.1?x',
  ]) {
    assert.throws(() => createAPI({ endpoint: url }), TypeError)
  }
  for (const id of ['', '..', 'abc/def', '../foo', 'a?b', '%2e']) {
    await assert.rejects(createAPI({ endpoint, fetch: () => assert.fail() }).mission({ id }), TypeError)
  }
})
test('invalidation stream handles fragmented CRLF, duplicate hints, reconnect and large cursor', async () => {
  let count = 0
  const api = createAPI({
    endpoint,
    fetch: async (_, init) => {
      count++
      if (count === 1)
        return sse(': live\r\n\r\nid: 9007199254740993\r\nev', 'ent: change\r\ndata: 1\r\n\r', '\n')
      assert.equal(init.headers.get('Last-Event-ID'), '9007199254740993')
      return sse('id: 9007199254740993\nevent: change\n\nid: 9007199254740994\nevent: change\n\n')
    },
  })
  const seen = []
  for await (const id of changes(api)) {
    seen.push(id)
    if (seen.length === 2) break
  }
  assert.deepEqual(seen, ['9007199254740993', '9007199254740994'])
  assert.equal(count, 2)
})

test('desktop streams reconnect after a reset and preserve cancellation while reading', async () => {
  const reset = Object.assign(new Error('aborted'), { code: 'ECONNRESET' })
  const controller = new AbortController()
  let requests = 0
  const api = {
    async events({ signal, lastEventId }) {
      assert.equal(lastEventId, '51')
      if (++requests === 1) throw reset
      return new Response(
        new ReadableStream({
          start(stream) {
            stream.enqueue(new TextEncoder().encode('id: 52\nevent: change\n\n'))
            signal.addEventListener('abort', () => stream.error(reset), { once: true })
          },
        }),
      )
    },
  }
  const reader = changes(api, { after: '51', signal: controller.signal })
  assert.equal((await reader.next()).value, '52')
  const pending = reader.next()
  const reason = new Error('Owner closed the view')
  controller.abort(reason)
  await assert.rejects(pending, (e) => e === reason)
  assert.equal(requests, 2)
})

test('resource APIs bind every generated operation and never take an override from input', async () => {
  const { resource, paginate } = await import('../dist/index.js')
  const seen = []
  const api = createAPI({
    endpoint,
    fetch: async (url) => {
      seen.push(url)
      return json({})
    },
  })
  for (const name of ['mission', 'workspace', 'incident', 'thread', 'post']) {
    const bound = resource(api, name, 'pinned')
    const prefix = '/v1/' + name + 's/'
    for (const [operation, [, path]] of Object.entries(operations)) {
      if (!path.startsWith(prefix + '{')) continue
      assert.ok(bound[operation], operation)
      await bound[operation]({
        id: 'ignored',
        space: 'ignored',
        revision: 1,
        artifact: 'piece',
        mission: 'third',
      })
      assert.ok(seen.at(-1).startsWith(endpoint + prefix + 'pinned'))
    }
  }
  const pages = (after) => (after ? { items: [2] } : { items: [1], next: 'second' })
  assert.deepEqual(await Array.fromAsync(paginate(pages)), [1, 2])
  await assert.rejects(Array.fromAsync(paginate(() => ({ items: null, next: 'repeated' }))), /Repeated/)
})

test('voice links one ordered channel, returns a draft and closes the matching session', async () => {
  const { transcribe } = await import('../dist/index.js')
  const channel = {
    bufferedAmount: 0,
    send(frame) {
      if (frame === 'finish')
        this.onmessage({ data: JSON.stringify({ type: 'final', text: 'pause the mission' }) })
      else this.onmessage({ data: JSON.stringify({ type: 'partial', text: 'pause' }) })
    },
  }
  let closed = false,
    session,
    ended
  const peer = () => ({
    createDataChannel(name, options) {
      assert.equal(name, 'ensemble-voice-v1')
      assert.equal(options.ordered, true)
      return channel
    },
    async createOffer() {
      return { sdp: 'offer' }
    },
    async setLocalDescription() {},
    async setRemoteDescription({ sdp }) {
      assert.equal(sdp, 'answer')
      void channel.onopen()
    },
    close() {
      closed = true
    },
  })
  const api = {
    async voice({ body }) {
      session = body.id
      return { sdp: 'answer' }
    },
    async endVoice({ body }) {
      ended = body.id
    },
  }
  const parts = []
  const text = await transcribe(api, [new Int16Array(1600)], { peer, partial: (p) => parts.push(p) })
  assert.equal(ended, session)
  assert.ok(closed)
  assert.equal(text, 'pause the mission')
  assert.deepEqual(parts, ['pause'])
  await assert.rejects(transcribe(api, [new Int16Array(2)], { peer }), /Invalid voice/)
})

test('MCP imports pin remote name, validate arguments and honor revocation and cancellation', async () => {
  const { Tools } = await import('../dist/index.js')
  const tools = new Tools()
  const controller = new AbortController()
  const step = { tool: 'notes', permission: 'notes.read', input: '123' }
  let calls = 0
  const revoke = tools.registerMCP(
    {
      async callTool(body, schema, opts) {
        assert.deepEqual(body, { name: 'read_note', arguments: { id: '123' } })
        assert.equal(opts.signal, controller.signal)
        calls++
        return { content: [{ type: 'text', text: 'evidence' }] }
      },
    },
    {
      name: 'notes',
      remoteName: 'read_note',
      permission: 'notes.read',
      parse(raw) {
        if (!/^\d+$/.test(raw)) throw new Error('Invalid note')
        return { id: raw }
      },
    },
  )
  assert.throws(() => tools.resolve({ ...step, input: '../../' }), /Invalid note/)
  assert.throws(() => tools.resolve({ ...step, write: true }), /local grant/)
  assert.throws(() => tools.resolve({ ...step, permission: 'notes.write' }), /local grant/)
  assert.throws(() => tools.resolve({ ...step, tool: 'unknown' }), /local grant/)
  const run = tools.resolve(step)
  const { output } = await run({ signal: controller.signal })
  assert.equal(JSON.parse(output)[0].text, 'evidence')
  controller.abort()
  assert.throws(() => run({ signal: controller.signal }), /aborted/i)
  revoke()
  assert.throws(() => run({ signal: new AbortController().signal }), /revoked/)
  assert.equal(calls, 1)
})

test('reasoning grants pin exact role models, disallow writes and respect revocation', async () => {
  const { Tools, modelForRole } = await import('../dist/index.js')
  const tools = new Tools()
  const step = { tool: 'reason', permission: 'model', role: 'reader', input: 'ref' }
  const definition = {
    name: step.tool,
    permission: step.permission,
    parse: String,
    execute: async (_, c) => ({ output: c.model }),
  }
  assert.throws(() => tools.registerReasoner({ ...definition, write: true }), /write/)
  const revoke = tools.registerReasoner(definition)
  assert.throws(() => tools.register(definition), /Duplicate/)
  assert.throws(() => tools.resolve(step), /Missing local model/)
  for (const bad of ['', null, 123, 'bad\nmodel', ' ', 'a'.repeat(513)]) {
    assert.throws(() => tools.resolve(step, { defaultModel: bad }), /default model/)
    assert.throws(() => tools.resolve(step, { defaultModel: 'base', overrides: { reader: bad } }), /override/)
  }
  const models = { defaultModel: 'base', overrides: { reader: 'small' } }
  assert.equal(modelForRole(models, 'Reader'), 'base')
  assert.equal(modelForRole(models, 'constructor'), 'base')
  assert.throws(() => tools.resolve({ ...step, write: true }, models), /local grant/)
  const run = tools.resolve(step, models)
  models.overrides.reader = 'swapped'
  const ctx = { signal: new AbortController().signal, model: 'remote' }
  assert.equal((await run(ctx)).output, 'small')
  revoke()
  assert.throws(() => run(ctx), /revoked/)
})

test('workflow preflight checks the entire plan, binds the submitted tool and rejects changed grants', async () => {
  const { Tools, WorkflowHandle } = await import('../dist/index.js')
  const tools = new Tools()
  let calls = 0,
    parses = 0,
    reads = 0,
    changes = 0
  tools.register({
    name: 'lookup',
    permission: 'read',
    parse: (v) => {
      parses++
      return v
    },
    execute: async () => {
      calls++
      return { output: 'result' }
    },
  })
  const step = {
    id: 'a',
    tool: 'lookup',
    input: 'a',
    permission: 'read',
    timeout: 10,
    maximum: 0,
    role: 'reader',
  }
  const plan = {
    kind: 'research',
    goal: 'request',
    deliverable: 'report',
    result: 'a',
    budget: 0,
    steps: [step],
  }
  const flow = new WorkflowHandle(
    {
      workflow: async () => {
        reads++
        return {
          id: 'flow',
          state: 'running',
          plan: { ...plan, goal: 'altered' },
          updated: '1',
          tasks: [{ id: 'a', state: 'ready' }],
        }
      },
      workflowCommand: async () => {
        changes++
      },
    },
    tools,
    'flow',
  )
  await assert.rejects(
    flow.run({ plan: { ...plan, steps: [step, { ...step, id: 'b', tool: 'unknown' }] } }),
    /grant/,
  )
  assert.equal(reads, 0)
  await assert.rejects(flow.run({ plan }), /differs/)
  assert.equal(parses, 2)
  assert.equal(calls, 0)
  assert.equal(changes, 0)
})

test('handshake rejects mismatched application, access or workspace identities before dispatch', async () => {
  const identity = {
    tenant: 'example',
    space: 'demo',
    user: 'alex',
    application: 'owlfred',
    role: 'member',
    version: '1.0',
    access: 'workflows',
  }
  const connection = {
    endpoint,
    fetch: async (url) => {
      assert.equal(new URL(url).pathname, '/v1/capabilities')
      return json(identity)
    },
  }
  for (const key of ['application', 'tenant', 'space', 'user', 'access']) {
    await assert.rejects(
      Ensemble.connect({ ...connection, [key]: 'other' }),
      new RegExp('Unexpected Ensemble ' + key),
    )
  }
  const client = await Ensemble.connect({ ...connection, application: 'owlfred', access: 'workflows' })
  assert.equal(client.identity.application, 'owlfred')
  assert.throws(() => {
    client.identity.role = 'admin'
  }, TypeError)
})
