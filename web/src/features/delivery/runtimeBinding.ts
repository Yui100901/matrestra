import type { DeployTarget, LogSummary, RuntimeLocation } from '../../api/generated'

// Only an authorized, current, named deployment source can locate a runtime.
// A standalone feed or a pinned historical container ID is not a service link.
export function serviceLocation(t: DeployTarget, source: LogSummary): RuntimeLocation | undefined {
  if (!source.available || !source.enabled || !source.id || source.revision<=0 ||
    source.deploymentId!==t.id || source.projectId!==t.projectId || source.deploymentRevision!==t.revision) return
  const { kind, selector, target } = source
  if (kind==='journal') {
    if (target!==t.machine.target || !/^[A-Za-z0-9][A-Za-z0-9_.@-]{0,100}\.service$/.test(selector)) return
  } else if (kind==='container') {
    if (target!==t.id || !/^name:[A-Za-z0-9][A-Za-z0-9_.-]{1,119}$/.test(selector)) return
  } else return
  return {
    sourceId:source.id,sourceRevision:source.revision,projectId:t.projectId,
    deploymentId:t.id,deploymentRevision:t.revision,name:selector.replace(/^name:/,''),
  }
}
