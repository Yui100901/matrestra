import type { Account } from '../../api/generated'
import { endpoints } from '../../api/routes'

export const sources = [
  { id: 'batches', query: 'batchTasks', label: '群组控制', needs: ['batches.read', 'actions.read', 'nodes.read'] },
  { id: 'engine', query: 'graphTasks', label: '执行图', needs: ['engine.read'] },
  { id: 'delivery', query: 'deliveryTasks', label: '项目构建', needs: ['delivery.read', 'delivery.build', 'projects.read'] },
  { id: 'actions', query: 'actionTasks', label: '单台动作核对', needs: ['actions.read'] },
] as const

const release = ['projects.read', 'delivery.read', 'delivery.artifacts', 'delivery.approve']
export const reviews = [
  { id: 'release', query: 'releaseReviews', label: '生产发布', to: 'delivery', needs: release },
  { id: 'freeze', query: 'freezeReviews', label: '分组冻结', to: 'node-groups', needs: ['nodes.approve', 'nodes.read'] },
  { id: 'control', query: 'controlReviews', label: 'AI 受限提案', to: 'ai', needs: ['ai.use', 'ai.review'] },
  { id: 'proposal', query: 'proposalReviews', label: 'AI 草稿', to: 'ai', needs: ['ai.use', 'ai.approve', 'engine.read'] },
  { id: 'container', query: 'containerReviews', label: '容器打包与恢复', to: 'containers', needs: [...release, 'containers.read', 'containers.approve'] },
] as const
export type ReviewSource = (typeof reviews)[number]

export function available(account: Account, source: ReviewSource | (typeof sources)[number]) {
  const has = (point: string) => account.permissions.includes(point) || account.scoped.includes(point)
  if (!endpoints[source.query] || !source.needs.every(has)) return false
  return source.id !== 'control' || has('engine.read') || has('ops.read') && has('nodes.read')
}

export const canReview = (account: Account) => reviews.some(v => available(account, v))
export const canExecute = (account: Account) => sources.some(v => available(account, v))
