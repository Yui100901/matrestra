import type { GraphRun, RunDetail } from '../../api/generated'

export function matchingRuns(history: GraphRun[], search: string, status?: string, version?: number) {
  const text = search.trim().toLowerCase()
  return history.filter(r => (!status || status === r.status) && (!version || version === r.version) &&
    [r.id, r.entry, r.source, r.cause, r.parent].some(v => v?.toLowerCase().includes(text)))
}

// Evidence is portable, so never copy raw outputs, parameters, operator data,
// scripts or logs, even if a future API version adds fields to a step.
export function runEvidence({ run, steps, attempts, retryOf }: RunDetail) {
  const { id, graphId, version, entry, source, parent, cause, status, inputDigest, startedAt, finishedAt } = run
  return {
    run: { id, graphId, version, entry, source, parent, cause, status, inputDigest, startedAt, finishedAt },
    ...(retryOf ? { retryOf: { runId: retryOf.runId, operation: retryOf.operation } } : {}),
    steps: steps.map(({ node, status, iteration, dueAt, reason }) => ({ node, status, iteration, dueAt, reason })),
    attempts: attempts.map(({ operation, node, iteration, generation, status, inputDigest, startedAt, finishedAt, retryRunId }) =>
      ({ operation, node, iteration, generation, status, inputDigest, startedAt, finishedAt,
        ...(retryRunId ? { retryRunId } : {}) })),
  }
}

export function downloadEvidence(detail: RunDetail) {
  const file = new Blob([JSON.stringify(runEvidence(detail), null, 2)], { type: 'application/json' })
  const link = document.createElement('a')
  link.href = URL.createObjectURL(file)
  link.download = 'run-' + detail.run.id + '.json'
  link.click()
  window.setTimeout(() => URL.revokeObjectURL(link.href), 1000)
}

const reasons: Record<string, string> = {
  window_incomplete: '日志窗口过大，请缩短回看时间',
  event_unavailable: '未找到对应修订的事件，未发送通知',
  call_rejected: '子流未启动，请核对父图版本、子流调用入口、调用规则和执行人权限。',
  unconfirmed: '执行结果尚未确认，请先核对外部操作记录，避免重复执行。',
  deadline: '执行超时，请检查执行节点的日志和超时设置。',
  provider_failed: '步骤执行失败，请检查对应模块的操作记录。',
  invalid_input: '输入不符合步骤要求，请核对上游输出、参数类型和必填项。',
  invalid_output: '步骤输出不符合定义，请核对返回值和下游引用。',
  invalid_wait: '等待时长无效，请检查节点参数。',
  invalid_result: '结束节点未能生成结果，请核对输出映射。',
  stale_or_denied: '配置已变更或权限不足，请重新选择配置并核对执行人权限。',
  health_failed: '服务健康检查未通过，请检查部署详情和服务日志。',
  lost_receipt: '未收到部署回执，请先在部署详情核对目标状态。',
  postcheck_failed: '操作后核对失败，请查看部署详情。',
}
export function stepReason(reason: string, iteration: number) {
  return reason === 'retry_exit_75' ? '退出码 75，等待第 ' + iteration + ' 次构建' : reasons[reason] ?? reason
}
