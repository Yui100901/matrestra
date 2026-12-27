import { PageLink } from './Navigation'

// The destination re-resolves the ID under both source and resource grants.
// Avoid importing the optional logs feature into the producer's assembly.
export default function RelatedLogs({ kind, id, label }: {
  kind: 'service' | 'run' | 'node' | 'operation' | 'build'; id: string; label: string
}) {
  return id ? <PageLink to="logs" params={{ [kind]: id }} label={label} /> : null
}
