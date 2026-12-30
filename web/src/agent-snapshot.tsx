import type { Overview } from './api'

type Sources = Overview['sources']
type Policy = { agentSnapshot?: string; agentVersion?: string }

export function SnapshotChoice({
  sources,
  value,
  onChange,
}: {
  sources: Sources
  value: string
  onChange: (value: string) => void
}) {
  const available = sources.filter((s) => !s.corpus)
  const selected = available.find((s) => s.id === value)
  return (
    <label className="snapshotChoice">
      <span>Agent access by snapshot</span>
      <select value={value} onChange={(e) => onChange(e.target.value)}>
        <option value="">All product snapshots</option>
        {value && !selected && <option value={value}>Unavailable · {value}</option>}
        {available.map((s) => (
          <option key={s.id} value={s.id}>
            {s.name} · {s.base || 'No base'} · {s.id}
          </option>
        ))}
      </select>
      {value && (
        <small>
          <SnapshotLabel
            sources={sources}
            policy={{ agentSnapshot: value, agentVersion: selected?.agentVersion }}
          />
        </small>
      )}
    </label>
  )
}

export function currentSnapshot(sources: Sources, p: Policy) {
  return (
    !p.agentSnapshot ||
    sources.some((s) => !s.corpus && s.id === p.agentSnapshot && s.agentVersion === p.agentVersion)
  )
}

export function SnapshotLabel({ sources, policy }: { sources: Sources; policy: Policy }) {
  const id = policy.agentSnapshot
  if (!id) return <>All product snapshots</>
  const source = sources.find((s) => s.id === id)
  return (
    <span className="snapshotLabel">
      {currentSnapshot(sources, policy) ? 'Only this snapshot' : 'Unavailable to agents'} ·{' '}
      {source?.name && source.name + ' · '}
      <code>{id}</code>
      {policy.agentVersion && (
        <>
          {' '}
          · <code title={policy.agentVersion}>{policy.agentVersion.slice(0, 12)}</code>
        </>
      )}
    </span>
  )
}
