import type { Failure } from '../../api/client'
import type { SceneChange, SceneInstance } from '../../api/generated'
import { requestNumber } from '../../api/sceneResponse.ts'

export type Attempt = {
  phase: 'initial' | 'recheck' | 'review'
  previewRequestId: string | null
  sequence: number
  width: number
  height: number
  sentAt: number
}

const number = (n?: number) => Number.isSafeInteger(n) ? n : null
const codes = ['invalid_input', 'invalid_request', 'conflict', 'permission_denied', 'authentication_required',
  'not_found', 'storage_busy', 'unavailable', 'module_unavailable', 'internal_error']

const hints = {
  binding: '请核对实例信息、模板角色和所选设备，确保同一设备只绑定一次。',
  template_inputs: '请按当前模板核对开放输入的类型、必填项和取值范围。',
  template_outputs: '请按当前模板核对开放输出的类型、必填项和取值范围。',
  flow_target: '请重新选择流程、版本和固定入口。',
  graph_contract: '请核对固定版本的入口、调用来源、输入和输出是否匹配。',
}

function validation(change: SceneChange, sent: Attempt, failure: Failure) {
  const check = failure.scene?.validation
  if (sent.phase === 'review' || failure.status !== 400 || failure.code !== 'invalid_input' ||
    failure.scene?.requestIdSource !== 'matched' || !requestNumber(failure.scene.requestId) ||
    failure.scene.requestId !== failure.issue.requestId || typeof check !== 'string' || !Object.hasOwn(hints, check)) return null
  return (check === 'binding') === (change.action === 'bind') ? check : null
}

export function previewHint(change: SceneChange, sent: Attempt, failure: Failure) {
  if (failure.scene?.requestIdSource === 'mismatch') return '响应头和正文中的请求编号不一致，未采用任何编号。'
  const check = validation(change, sent, failure)
  return check ? hints[check] : ''
}

// Only fixed fields, counts and revisions. Never serialize the draft, a
// response body, arbitrary error text or the identity proof from review.
export function previewEvidence(change: SceneChange, target: SceneInstance | undefined, sent: Attempt, failure: Failure) {
  const { action, instance, operation } = change
  const rebind = action === 'bind' && !!instance?.id
  const flow = action === 'publish' && operation?.kind === 'flow' ? operation : undefined
  if (!rebind && !flow) return ''
  const current = rebind ? instance : target
  const bindings = current?.bindings ?? []
  const id = requestNumber(failure.issue.requestId)
  const source = failure.scene?.requestIdSource
  const mismatch = source === 'mismatch'
  const review = sent.phase === 'review'
  return JSON.stringify({
    path: review ? 'scenes/review' : 'scenes/preview', action: rebind ? 'bind' : 'publish',
    phase: review ? 'review' : sent.phase === 'initial' ? 'initial' : 'recheck', sequence: number(sent.sequence),
    sentAt: new Date(sent.sentAt).toISOString(), width: number(sent.width), height: number(sent.height),
    status: number(failure.status), code: codes.includes(failure.code) ? failure.code : 'other',
    requestId: mismatch ? null : id,
    requestIdSource: mismatch ? 'mismatch' : !id ? 'missing' : source === 'matched' || source === 'header' ? source : 'body',
    previewRequestId: sent.phase === 'initial' ? null : requestNumber(sent.previewRequestId),
    validation: validation(change, sent, failure),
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
