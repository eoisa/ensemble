// The survey is a local review aid. The server independently validates
// the selected source and checks the changes. No other areas go over HTTP.
const rule =
  'Require at least one recorded non-completion and a failing protected check. Prefer the largest non-completion count, then the lower completion rate, then ascending group name.'
const hex = /^[a-f0-9]{64}$/
const encoder = new TextEncoder()
export async function sha256(data: ArrayBuffer | string) {
  const result = await crypto.subtle.digest(
    'SHA-256',
    typeof data === 'string' ? encoder.encode(data) : data,
  )
  return Array.from(new Uint8Array(result), (b) => b.toString(16).padStart(2, '0')).join('')
}
function requireMatch(ok: unknown, what: string): asserts ok {
  if (!ok)
    throw new Error(
      'Review stopped. Check the ' + what + ' against the original survey and snapshot.',
    )
}

type Entry = { path: string; bytes: number; sha256: string }
type Area = {
  group: string
  files: Entry[]
  checks: {
    objectInput?: boolean
    pairStatements?: boolean
    path: string
    function: string
    count: number
    digest: string
  }
  passed: number
  nonCompletions: number
  trials: number
  decision: 'selected' | 'lower_priority' | 'already_passing' | 'no_recorded_gap'
}
type Rate = { group: string; trials: number; successes: number }
type Survey = {
  action: string
  bytes: number
  sha256: string
  base: string
  objectInput?: boolean
  pairStatements?: boolean
  checks: number
  files: Entry[]
  measurements: number
  selection: {
    rule: string
    selected: string
    checker: string
    portfolioSHA256: string
    areas: Area[]
    rationale: string
    outcome: { name: string; rates: Rate[] }
  }
}

const label = (v: unknown) =>
  typeof v === 'string' &&
  !/[\u0000-\u001f\u007f\u202a-\u202e\u2066-\u2069]/u.test(v) &&
  v.trim() === v &&
  v.length > 0 &&
  v.length <= 48
const count = (n: number) => Number.isSafeInteger(n) && n >= 0
const hash = (v: string) => typeof v === 'string' && hex.test(v)

function ahead(a: Area, b: Area) {
  if (a.nonCompletions !== b.nonCompletions) return a.nonCompletions > b.nonCompletions
  if (a.trials !== b.trials) return a.trials < b.trials
  // Go orders UTF-8 bytes, not localized labels or UTF-16 code units.
  const left = encoder.encode(a.group),
    right = encoder.encode(b.group)
  for (let i = 0; i < Math.min(left.length, right.length); i++)
    if (left[i] !== right[i]) return left[i] < right[i]
  return left.length < right.length
}

export type Choice = {
  label: string
  areas: Area[]
  selected: string
  brief: string
  checker: string
}
export async function inspectSurvey(
  file: File,
  source: {
    digest: string
    bytes: ArrayBuffer
    base?: string
    paths: string[]
    checks: number
    measurements: number
  },
  binding: string,
): Promise<Choice> {
  requireMatch(file.size > 0 && file.size <= 4194304, 'survey size')
  const decode = (b: ArrayBuffer) => JSON.parse(new TextDecoder('utf-8', { fatal: true }).decode(b))
  const r: Survey = decode(await file.arrayBuffer())
  const s = r?.selection
  requireMatch(
    s &&
      (r.action === 'created' || r.action === 'matched') &&
      r.base === source.base &&
      source.base &&
      r.bytes === source.bytes.byteLength &&
      r.sha256 === source.digest,
    'selected snapshot digest and commit',
  )
  requireMatch(
    hash(s.checker) && (await sha256('ensemble-qwen3-4b\n' + s.checker)) === binding,
    'local checker profile',
  )
  requireMatch(
    s.rule === rule &&
      label(s.selected) &&
      label(s.outcome?.name) &&
      hash(s.portfolioSHA256) &&
      Array.isArray(s.areas) &&
      s.areas.length >= 2 &&
      s.areas.length <= 12 &&
      Array.isArray(s.outcome.rates) &&
      s.outcome.rates.length === s.areas.length,
    'comparison format',
  )
  let best: Area | undefined
  const groups = new Set<string>()
  const paths = new Set<string>()
  for (const a of s.areas) {
    const rate = s.outcome.rates.find((v) => v?.group === a?.group)
    requireMatch(
      a &&
        label(a.group) &&
        !groups.has(a.group) &&
        rate &&
        count(rate.trials) &&
        rate.trials > 0 &&
        count(rate.successes) &&
        rate.successes <= rate.trials &&
        a.trials === rate.trials &&
        a.nonCompletions === a.trials - rate.successes,
      'measured groups',
    )
    groups.add(a.group)
    requireMatch(
      count(a.passed) &&
        count(a.checks?.count) &&
        a.checks.count > 0 &&
        a.passed <= a.checks.count &&
        hash(a.checks.digest) &&
        Array.isArray(a.files) &&
        a.files.length >= 1 &&
        a.files.some((f) => f?.path === a.checks.path),
      'baseline checks',
    )
    for (const f of a.files) {
      requireMatch(
        f &&
          typeof f.path === 'string' &&
          f.path.length > 0 &&
          !paths.has(f.path) &&
          hash(f.sha256) &&
          count(f.bytes),
        'disjoint file lists',
      )
      paths.add(f.path)
    }
    if (a.passed < a.checks.count && a.nonCompletions > 0 && (!best || ahead(a, best))) best = a
  }
  requireMatch(
    best &&
      best.group === s.selected &&
      s.areas.every(
        (a) =>
          a.decision ===
          (a === best
            ? 'selected'
            : a.passed === a.checks.count
              ? 'already_passing'
              : a.nonCompletions === 0
                ? 'no_recorded_gap'
                : 'lower_priority'),
      ),
    'priority order',
  )
  const raw = decode(source.bytes)
  requireMatch(
    !source.measurements &&
      r.measurements === 0 &&
      source.checks === r.checks &&
      r.checks === best.checks.count &&
      raw.checks?.path === best.checks.path &&
      raw.checks.function === best.checks.function &&
      (Array.isArray(raw.checks.objectFields) ? true : undefined) === best.checks.objectInput &&
      r.objectInput === best.checks.objectInput &&
      (raw.checks.pairStatements === true ? true : undefined) === best.checks.pairStatements &&
      r.pairStatements === best.checks.pairStatements &&
      typeof raw.brief === 'string' &&
      typeof s.rationale === 'string' &&
      s.rationale.length > 0 &&
      raw.brief.endsWith('\n\n' + s.rationale),
    'selected check suite and brief',
  )
  requireMatch(
    best.files.length === source.paths.length &&
      Array.isArray(r.files) &&
      r.files.length === source.paths.length,
    'selected files',
  )
  for (const path of source.paths) {
    const f = best.files.find((v) => v.path === path)
    const contents = raw.files[path]
    requireMatch(
      f &&
        typeof contents === 'string' &&
        f.bytes === encoder.encode(contents).length &&
        f.sha256 === (await sha256(contents)) &&
        r.files.some((v) => v?.path === path && v.bytes === f.bytes && v.sha256 === f.sha256),
      'selected file digests',
    )
  }
  return {
    label: s.outcome.name,
    areas: s.areas,
    selected: s.selected,
    brief: raw.brief,
    checker: s.checker,
  }
}

export function asBase64(bytes: ArrayBuffer) {
  const data = new Uint8Array(bytes)
  let binary = ''
  for (let i = 0; i < data.length; i += 16384)
    binary += String.fromCharCode(...data.subarray(i, i + 16384))
  return btoa(binary)
}
