import type { DeployRetryPreview, GraphRun, StepAttempt } from '../../api/generated'

export const retrySource = 'DEPLOY_RETRY'

export function retryFailure(run: GraphRun, attempt: StepAttempt) {
  if (!attempt.retryCandidate || attempt.retryRunId || !['MANUAL', retrySource].includes(run.source)) return false
  return attempt.status === 'failed' && ['failed', 'partial'].includes(run.status) ||
    attempt.status === 'review' && !!attempt.checked && run.status === 'cancelled'
}

export function matchesRetry(p: DeployRetryPreview, project: string, run: GraphRun, attempt: StepAttempt) {
  const d = p.previous
  return retryFailure(run, attempt) && p.graphId === run.graphId && p.version === run.version &&
    p.batch === (run.source === retrySource ? run.parent : run.id) && p.node === attempt.node &&
    d.id === attempt.operation && d.jobId === attempt.operation && d.runId === run.id && d.status === 'failed' &&
    d.input.projectId === project && d.target.projectId === project && d.artifact.projectId === project &&
    d.input.artifactId === d.artifact.id && d.input.targetId === d.target.id && d.input.revision === d.target.revision &&
    (d.phase === 'aborted' && d.reason !== 'source_corrupt' || d.phase === 'confirmed' && d.reason === 'health_failed')
}
