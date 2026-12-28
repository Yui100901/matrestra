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
  return <div className={s.actions}>
    <span className={s.muted}>关联执行链</span>
    {ordered.slice(0, 3).map(v => <ProjectLink key={v.graphId} {...scope}
      extra={{ chain: v.graphId, ...(v.published && { view: 'history' }) }}
      label={v.name + (v.published ? ' · v' + v.version : ' · 草稿')} />)}
    {ordered.length > 3 && <ProjectLink {...scope} extra={{ serviceTarget: target.id }} label={'全部 ' + ordered.length + ' 条'} />}
  </div>
}
