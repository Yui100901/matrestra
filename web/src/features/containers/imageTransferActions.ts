import { type Client, reason } from '../../api/client'
import type { ContainerOperation, ImageTransferPlan } from '../../api/generated'
import { active } from './Common'

export type Receipt = { label: string; op?: ContainerOperation; error?: string }
export type Attempt = ImageTransferPlan | ContainerOperation
const ref = (v: ContainerOperation) => ({ projectId: v.projectId, id: v.id, revision: v.revision })
export const executable = (v: ContainerOperation) => !!v.transfer && v.state === 'preview' && v.expiresAt > Date.now() && v.actions.includes('execute')

export async function prepare(client: Client, attempt: Attempt, signal: AbortSignal): Promise<Receipt> {
  const plan = 'requestId' in attempt
  const label = plan ? attempt.tag + ' → ' + (attempt.target.targetId || '项目仓库') + ' · ' + attempt.targetTag : attempt.name
  try {
    const v = plan ? await client.call('imageTransferPreview', attempt, undefined, signal) :
      await client.call('imageTransferRetry', ref(attempt), undefined, signal)
    const t = v.transfer
    if (!t || (plan ? v.projectId !== attempt.source.projectId || t.source.targetId !== attempt.source.targetId ||
      v.host.targetId !== attempt.target.targetId || v.host.revision !== attempt.target.revision || t.replace !== attempt.replace ||
      v.registryTag !== attempt.tag || t.targetTag !== attempt.targetTag || v.kind !== (attempt.toRegistry ? 'registry_copy' : 'image_distribution') :
      t.retryOf !== attempt.id || v.batchId !== attempt.batchId || v.projectId !== attempt.projectId ||
      v.name !== attempt.name || !!attempt.manifest && attempt.manifest !== v.manifest)) {
      return { label, error: '预检结果与选中项不一致，请查看传输记录。' }
    }
    return { label, op: v }
  } catch (error) { return { label, error: reason(error) } }
}

// Only the caller's selected, frozen previews are submitted. Wait for the
// preceding write on the same engine before queuing another one. Independent
// machines should not have to wait for the slowest machine to finish.
export async function submit(client: Client, items: ContainerOperation[], signal: AbortSignal, update: (op: ContainerOperation, error?: string) => void) {
  const locks = new Map<string, ContainerOperation>()
  const blocked = new Set<string>()
  for (const v of items) {
    signal.throwIfAborted()
    if (!executable(v)) { update(v, '预检已过期，请重新核验。'); continue }
    const key = v.kind === 'registry_copy' ? 'registry/' + v.name : v.host.engine
    try {
      let prior = locks.get(key)
      for (let n = 0; prior && active(prior) && n < 60; n++) {
        await new Promise(resolve => window.setTimeout(resolve, 1000))
        signal.throwIfAborted()
        const page = await client.call('imageTransferHistory', { projectId: prior.projectId, id: prior.id, offset: 0 }, undefined, signal)
        const op = page.items[0]
        if (!op || op.id !== prior.id) throw new Error('missing receipt')
        prior = op
        update(op)
      }
      if (blocked.has(key) || prior && (active(prior) || prior.state === 'review')) {
        blocked.add(key)
        update(v, '目标仍有待核对的操作，本项尚未提交。')
        continue
      }
      const change = { ...ref(v), action: 'execute', comment: '' }
      const impact = await client.call('containerDecisionPreview', change, undefined, signal)
      if (impact.requiresProof) { update(v, '请打开详情完成身份核验。'); continue }
      const { token } = await client.call('containerReview', { change }, undefined, signal)
      const result = await client.call('containerApply', { change, token }, undefined, signal)
      if (result.id !== v.id || result.projectId !== v.projectId || result.batchId !== v.batchId) throw new Error('mismatched receipt')
      locks.set(key, result)
      update(result)
    } catch (error) {
      blocked.add(key)
      update(v, reason(error) + '。请刷新传输记录，核对实际状态。')
    }
  }
}
