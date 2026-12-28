import type { Client } from '../../api/client'
import type { DeployTarget, GraphServiceLink } from '../../api/generated'
import { ProjectLink } from './ProjectLink'
import { useBatchMatches } from './useBatchMatches'
import s from '../../patterns/Fields.module.css'

async function load(client: Client, projectId: string, targetIds: string[]) {
  const links = await client.call('graphServiceLinks', { projectId, targetIds })
  const out: Array<[string, GraphServiceLink]> = []
  for (const v of links) {
    if (v.targetId && targetIds.includes(v.targetId) && v.name && (v.published || v.draft))
      out.push([v.targetId, v])
  }
  return out
}

export function useServiceFlows(client: Client, project: string, targets?: DeployTarget[], environment?: string, service?: string) {
  const ids = targets?.filter(t => (!environment || t.machine.environment === environment) &&
    t.projectId === project && (!service || service === t.service)).map(t => t.id)
  return useBatchMatches(client, project, ids ?? [], load)
}

export default function ServiceFlows({ target, links }: { target: DeployTarget; links?: GraphServiceLink[] }) {
  if (!links?.length) return null
  const scope = { project: target.projectId, service: target.service, panel: 'chains' }
  const ordered = [...links].sort((a, b) => Number(b.published) - Number(a.published) || (a.name ?? '').localeCompare(b.name ?? ''))
  const entries = ordered.flatMap(v => (v.entries ?? []).map(e => <ProjectLink key={v.graphId + '/' + e.id} {...scope}
    extra={v.published ? { chain: v.graphId, view: 'history', serviceEntry: e.id, version: String(v.version),
      entryTarget: target.id + '@' + target.revision } : { chain: v.graphId, step: e.id }}
    label={v.name + ' · ' + (e.label || e.id) + (v.published ? ' · v' + v.version : ' · 草稿')} />))
  if (!entries.length) return null
  return <div className={s.actions}>
    <span className={s.muted}>关联执行链</span>
    {entries.slice(0, 3)}
    {entries.length > 3 && <details><summary>另有 {entries.length - 3} 个入口</summary>
      <div className={s.actions}>{entries.slice(3)}</div></details>}
  </div>
}
