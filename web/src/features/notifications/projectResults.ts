import type { NotificationItem, NotificationProjectStage } from '../../api/generated'

export const stageNames: Record<string, string> = {
  build: '构建', deploy: '部署', rollback: '回滚', protection: '数据保护',
}

export function projectTitle(v: NotificationItem) {
  const result: Record<string, string> = { success: '成功', failed: '失败', review: '待核对', restored: '已恢复原实例', version_restored: '已恢复上一版本' }
  return (stageNames[v.stage ?? ''] ?? '项目任务') + ' · ' + (result[v.kind] ?? '查看结果')
}

export function toggleStage(items: NotificationProjectStage[], projectId: string, stage: string, enabled: boolean) {
  const rest = items.filter(v => v.projectId !== projectId || v.stage !== stage)
  return enabled ? [...rest, { projectId, stage }] : rest
}

// Only use the freshly authorized receipt, never a URL from a source record.
export function projectResultHref(v: NotificationItem) {
  const id = /^[A-Z2-7]{26}$/
  if (v.source !== 'projects' || !v.projectId || !id.test(v.projectId) || !id.test(v.target)) return
  const params = new URLSearchParams({ project: v.projectId, tab: 'delivery' })
  if (v.stage === 'protection') {
    if (!v.service || !/^[a-z][a-z0-9_]{0,39}$/.test(v.service)) return
    params.set('panel', 'protection')
    params.set('service', v.service)
    params.set('protectionJob', v.target)
  } else {
    if (!['build', 'deploy', 'rollback'].includes(v.stage ?? '') || !v.graphId || !id.test(v.graphId) ||
      !v.runId || !id.test(v.runId) || !v.version || v.version < 1 || !Number.isSafeInteger(v.version)) return
    params.set('panel', 'chains')
    params.set('chain', v.graphId)
    params.set('run', v.runId)
    params.set('version', String(v.version))
    if (v.attemptId) {
      if (v.attemptId !== v.target) return
      params.set('attempt', v.attemptId)
    }
  }
  return '/console/projects?' + params
}
