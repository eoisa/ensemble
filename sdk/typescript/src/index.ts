import type {
  Decision,
  NewThread,
  NewPost,
  Control,
  Detail,
  HistoryQuery,
  NewMission,
  HttpapiCapabilities,
} from './generated.js'
import { createAPI, type Connection, type RequestOptions, type API } from './transport.js'
import { Tools, Workflows } from './workflows.js'
import { Tasks } from './tasks.js'
export * from './tasks.js'
import { runApplicationModels, type ApplicationModelOptions } from './application-models.js'
export * from './application-models.js'
import { resource, paginate, type ResourceAPI } from './resources.js'
import { transcribe, type VoiceOptions } from './voice.js'
export * from './voice.js'
export * from './resources.js'
export * from './workflows.js'
import { changes, type WatchOptions } from './events.js'

export * from './generated.js'
export * from './transport.js'
export * from './events.js'

export type MissionDraft = Pick<NewMission, 'goal'> & Partial<NewMission>
const terminal = new Set(['delivered', 'failed', 'cancelled', 'archived'])
export class MissionHandle {
  readonly api: ResourceAPI<'mission'>
  constructor(
    readonly client: Ensemble,
    readonly id: string,
  ) {
    this.api = resource(client.api, 'mission', id)
  }
  detail = (options?: RequestOptions) => this.client.api.mission({ ...options, id: this.id })
  /** Respond only to this desktop mission's approved revision and generation. */
  runModels = (options: ApplicationModelOptions) => runApplicationModels(this, options)
  async *watch(options: WatchOptions = {}) {
    // Capture a cursor BEFORE reading. A change during the read can only
    // cause a duplicate refresh, never a missed final state.
    const { signal } = options
    const after = options.after ?? String((await this.client.api.overview({ signal })).cursor)
    let detail = await this.detail({ signal })
    yield detail
    if (terminal.has(detail.mission.state)) return
    for await (const _ of this.client.changes({ ...options, after })) {
      detail = await this.detail({ signal })
      yield detail
      if (terminal.has(detail.mission.state)) return
    }
  }
  async result(options?: WatchOptions): Promise<Detail> {
    for await (const detail of this.watch(options)) {
      if (terminal.has(detail.mission.state)) return detail
    }
    throw new Error('Mission is still open')
  }
  async control(command: Pick<Control, 'action'> & Partial<Control>, options?: RequestOptions) {
    const { mission } = await this.detail({ signal: options?.signal })
    const body = {
      text: '',
      optIn: false,
      proposed: 0,
      revision: mission.revision,
      generation: mission.generation,
      ...command,
    }
    return this.client.api.command({ ...options, id: this.id, body })
  }
  pause = (options?: RequestOptions) => this.control({ action: 'pause' }, options)
  stop = (options?: RequestOptions) => this.control({ action: 'stop' }, options)
  resume = (options?: RequestOptions) => this.control({ action: 'resume' }, options)
  steer = (text: string, options?: RequestOptions) => this.control({ action: 'steer', text }, options)
  async ask(text: string, options?: RequestOptions) {
    const { mission } = await this.detail({ signal: options?.signal })
    return this.client.api.ask({ ...options, id: this.id, body: { text, revision: mission.revision } })
  }
  clarify = (text: string, options?: RequestOptions) => this.control({ action: 'clarify', text }, options)
  budget = (proposed: number, text: string, options?: RequestOptions) =>
    this.control({ action: 'budget', text, proposed }, options)
  scale = (proposed: number, text: string, optIn = false, options?: RequestOptions) =>
    this.control({ action: 'scale', text, proposed, optIn }, options)
  messages = (after?: string, options?: RequestOptions) => this.api.messages({ ...options, query: { after } })
  agents = {
    all: (options?: RequestOptions) => paginate((after) => this.api.tasks({ ...options, query: { after } })),
    list: (after?: string, options?: RequestOptions) =>
      this.client.api.tasks({ ...options, id: this.id, query: { after } }),
  }
  artifacts = {
    all: (options?: RequestOptions) =>
      paginate((after) => this.api.artifacts({ ...options, query: { after } })),
    list: (after?: string, options?: RequestOptions) =>
      this.client.api.artifacts({ ...options, id: this.id, query: { after } }),
    get: (artifact: string, options?: RequestOptions) =>
      this.client.api.artifact({ ...options, id: this.id, artifact }),
  }
  forum = {
    /** This mission's own discussion plus the public topics it follows. */
    threads: async (options?: RequestOptions) => {
      const { mission, topicNames } = await this.detail(options)
      const followed = (mission.follow ?? []).map((id) => ({ id, title: topicNames?.[id], primary: false }))
      return mission.topic
        ? [{ id: mission.topic, title: mission.goal, primary: true }, ...followed]
        : followed
    },
    discussion: async (before?: string, options?: RequestOptions) => {
      const {
        mission: { topic },
      } = await this.detail({ signal: options?.signal })
      if (!topic) throw new Error('This mission has no discussion')
      return this.client.workspace.forum({ ...options, body: { thread: topic, before } })
    },
    post: async (body: NewPost, options?: RequestOptions) => {
      const {
        mission: { topic },
      } = await this.detail({ signal: options?.signal })
      if (!topic) throw new Error('This mission has no discussion')
      return this.client.forum.post(topic, body, options)
    },
    traffic: (options?: RequestOptions) => this.api.forumTraffic(options),
  }
  decisions = {
    respond: (
      decision: Pick<Decision, 'mission' | 'id' | 'digest'>,
      accept: boolean,
      options?: RequestOptions,
    ) => {
      if (decision.mission !== this.id) throw new Error('Decision belongs to a different mission')
      return this.client.api.respond({
        ...options,
        id: decision.id,
        body: { accept, digest: decision.digest },
      })
    },
    list: async (options?: RequestOptions) => (await this.detail(options)).decisions ?? [],
  }
  expenses = { all: (options?: RequestOptions) => paginate((after) => this.costs(after, options)) }
  conversation = { all: (options?: RequestOptions) => paginate((after) => this.messages(after, options)) }
  costs = (after?: string, options?: RequestOptions) =>
    this.client.api.expenses({ ...options, id: this.id, query: { after } })
  audit = (after?: string, options?: RequestOptions) =>
    this.client.api.audit({ ...options, query: { mission: this.id, after } })
}

export type Capabilities = Readonly<HttpapiCapabilities>
export interface ConnectOptions extends Connection {
  /** Expected identity. Reject a misrouted socket or wrong delegated grant before any command. */
  application?: string
  access?: 'workflows' | 'full'
  tenant?: string
  space?: string
  user?: string
}

export class Ensemble {
  readonly api: API
  readonly space: string
  readonly workspace: ResourceAPI<'workspace'>
  readonly tools = new Tools()
  readonly workflows: Workflows
  readonly tasks: Tasks
  private constructor(
    connection: Connection,
    readonly identity: Capabilities,
  ) {
    this.space = identity.space
    this.api = createAPI({
      ...connection,
      view: [identity.tenant, this.space, identity.user, identity.role].join('/'),
    })
    this.workspace = resource(this.api, 'workspace', this.space)
    this.workflows = new Workflows(this.api, this.tools)
    this.tasks = new Tasks(this.api, identity.tasks === true)
  }
  static async connect(connection: ConnectOptions, signal?: AbortSignal) {
    const identity = await createAPI(connection).capabilities({ signal })
    if (typeof identity.version !== 'string' || !identity.version.startsWith('1.'))
      throw new Error('Unsupported Ensemble API version')
    for (const field of ['application', 'access', 'tenant', 'space', 'user'] as const) {
      if (connection[field] !== undefined && connection[field] !== identity[field]) {
        throw new Error('Unexpected Ensemble ' + field)
      }
    }
    return new Ensemble(connection, Object.freeze(identity))
  }
  voice = {
    transcribe: (frames: AsyncIterable<Int16Array>, options?: VoiceOptions) =>
      transcribe(this.api, frames, options),
  }
  incidents = {
    get: (id: string) => resource(this.api, 'incident', id),
    list: (state?: string, after?: string, options?: RequestOptions) =>
      this.api.incidents({ ...options, query: { state, after } }),
  }
  changes = (options?: WatchOptions) => changes(this.api, options)
  missions = {
    all: (body: HistoryQuery = {}, options?: RequestOptions) =>
      paginate((after) => this.workspace.history({ ...options, body: { ...body, after } }), body.after),
    preview: (draft: MissionDraft, options?: RequestOptions) =>
      this.workspace.previewMission({
        ...options,
        body: { mode: 'connected', snapshot: '', budget: 0, forum: false, publish: false, ...draft },
      }),
    get: (id: string) => new MissionHandle(this, id),
    list: (body: HistoryQuery = {}, options?: RequestOptions) =>
      this.api.history({ ...options, space: this.space, body }),
    create: async (draft: MissionDraft, options?: RequestOptions) => {
      const body = { mode: 'local', snapshot: '', budget: 0, forum: false, publish: false, ...draft }
      const { id } = await this.api.createMission({ ...options, space: this.space, body })
      return new MissionHandle(this, id)
    },
  }
  forum = {
    thread: (id: string) => resource(this.api, 'thread', id),
    entry: (id: string) => resource(this.api, 'post', id),
    create: (body: NewThread, options?: RequestOptions) => this.workspace.createThread({ ...options, body }),
    post: (thread: string, body: NewPost, options?: RequestOptions) =>
      this.api.post({ ...options, id: thread, body }),
    threads: (options?: RequestOptions) => this.api.forum({ ...options, space: this.space, body: {} }),
    discussion: (thread: string, options?: RequestOptions) =>
      this.api.forum({ ...options, space: this.space, body: { thread } }),
  }
}
