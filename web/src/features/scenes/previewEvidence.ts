import type { Failure } from '../../api/client'
import type { SceneChange, SceneInstance } from '../../api/generated'

type Attempt = {
  phase: 'initial' | 'recheck'
  sequence: number
  width: number
  height: number
  sentAt: number
}

const number = (n?: number) => Number.isSafeInteger(n) ? n : null
const codes = ['invalid_input', 'invalid_request', 'conflict', 'permission_denied', 'authentication_required',
  'not_found', 'storage_busy', 'unavailable', 'module_unavailable', 'internal_error']

// Only fixed fields, counts and revisions. Never serialize the draft, a
// response body, arbitrary error text or the identity proof from review.
export function previewEvidence(change: SceneChange, target: SceneInstance | undefined, sent: Attempt, failure: Failure) {
  const { action, instance, operation } = change
  const rebind = action === 'bind' && !!instance?.id
  const flow = action === 'publish' && operation?.kind === 'flow' ? operation : undefined
  if (!rebind && !flow) return ''
  const current = rebind ? instance : target
  const bindings = current?.bindings ?? []
  const id = failure.issue.requestId
  return JSON.stringify({
    path: 'scenes/preview', action: rebind ? 'bind' : 'publish',
    phase: sent.phase === 'initial' ? 'initial' : 'recheck', sequence: number(sent.sequence),
    sentAt: new Date(sent.sentAt).toISOString(), width: number(sent.width), height: number(sent.height),
    status: number(failure.status), code: codes.includes(failure.code) ? failure.code : 'other',
    requestId: typeof id === 'string' && /^[A-Z2-7]{26}$/.test(id) ? id : null,
    templateVersion: number(current?.templateVersion), instanceRevision: number(current?.revision),
    bindingCount: bindings.length, distinctTargets: new Set(bindings.map(b => b.target)).size,
    targetRevisions: bindings.slice(0, 64).map(b => number(b.targetRevision)),
    ...(flow && {
      bindingRevision: number(flow.bindingRevision), operationVersion: number(flow.ref.version),
      inputCount: Array.isArray(flow.inputs) ? flow.inputs.length : 0,
      outputCount: Array.isArray(flow.outputs) ? flow.outputs.length : 0,
      graphVersion: number(flow.graphVersion), hasGraph: !!flow.graphId, hasEntry: !!flow.entry,
      source: ['API', 'APP', 'RESOURCE_EVENT', 'FLOW_CALL'].includes(flow.source) ? flow.source : 'other',
    }),
  }, null, 2)
}
