import type { ServicePolicy } from '../../api/generated'

// A target might contain a URL, query string or a fixed external identifier.
// Never save it. A validated, unchanged address may be read back from the
// currently authorized live record by its server-assigned ID.
export function policyDraft(p: ServicePolicy): ServicePolicy {
  const { id, revision, name, owner, enabled, intervalSeconds, failures, windowStart, windowEnd } = p
  return { id, revision, name, owner, enabled, intervalSeconds, failures, windowStart, windowEnd,
    addresses: p.addresses.map(({ id, label, source, sourceRevision, timeoutMs, expectedStatus, latencyMs, warnDays }) =>
      ({ id, label, source, sourceRevision, timeoutMs, expectedStatus, latencyMs, warnDays, target: '' })),
  }
}

export function policyChanges(saved: ServicePolicy, latest: ServicePolicy) {
  const changes = ['暂存基于修订 ' + saved.revision + '，当前为修订 ' + latest.revision]
  const labels = { name: '名称', owner: '负责人', enabled: '定时探测', intervalSeconds: '探测周期（秒）',
    failures: '连续异常次数', windowStart: '静默开始', windowEnd: '静默结束' }
  function show(value: string | number | boolean, time: boolean) {
    if (typeof value === 'boolean') return value ? '开启' : '关闭'
    if (time && typeof value === 'number') return value ? new Date(value).toLocaleString() : '未设置'
    return String(value)
  }
  for (const key of Object.keys(labels) as Array<keyof typeof labels>) {
    if (saved[key] === latest[key]) continue
    const time = key.startsWith('window')
    changes.push(labels[key] + '「' + show(saved[key], time) + '」→「' + show(latest[key], time) + '」')
  }
  if (JSON.stringify(saved.addresses) !== JSON.stringify(policyDraft(latest).addresses)) {
    changes.push('地址或探测条件有变化，请重新核对目标。')
  }
  return changes
}
