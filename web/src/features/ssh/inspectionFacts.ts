import type { SSHInspectionSnapshot, SSHServerSample } from '../../api/generated'

export const fieldNames: Record<string, string> = { system: '系统', kernel: '内核', arch: '架构', cpuModel: '处理器', cpus: '核数', memoryBytes: '内存',
  swapBytes: '交换空间', cgroup: 'cgroup', docker: 'Docker 软件包', compose: 'Compose 软件包', disks: '挂载容量' }
const approved = (key: string, fields?: string[]) => !fields?.length || fields.some(v => v === 'disks' ? key.startsWith('挂载 ') : key === fieldNames[v])

export function facts(sample?: SSHServerSample | null): Record<string, string | undefined> {
  return {
    系统: sample?.system, 内核: sample?.kernel, 架构: sample?.arch, 处理器: sample?.cpuModel,
    核数: sample?.cpus?.toString(), 内存: sample?.memoryBytes?.toString(),
    交换空间: sample?.swapBytes?.toString(), cgroup: sample?.cgroup, 'Docker 软件包': sample?.docker, 'Compose 软件包': sample?.compose,
    ...Object.fromEntries((sample?.disks ?? []).map(d => ['挂载 ' + d.mount, d.totalBytes.toString()])),
  }
}

export function compareFacts(current: SSHInspectionSnapshot, earlier: SSHInspectionSnapshot[], reference?: SSHInspectionSnapshot) {
  const value = facts(current.sample), prior = facts(), expected = current.baseline ?? reference?.sample
  const baseline = facts(expected)
  const driftSince: Record<string, number> = {}
  const known = new Set<string>()
  const history = earlier.map(row => ({ row, fields: facts(row.sample) }))
  for (const { row, fields } of history) {
    if (!row.sample) continue
    // A partial reading for one fact cannot erase an earlier valid value.
    for (const [key, text] of Object.entries(fields)) {
      if (text && !prior[key]) prior[key] = text
    }
  }
  if (current.baselineId) for (const { row, fields } of history) {
    if (row.baselineId !== current.baselineId) break
    if (!row.sample) continue
    const priorBaseline = facts(row.baseline)
    for (const [key, text] of Object.entries(fields)) {
      if (!text || known.has(key)) continue
      if (!approved(key, row.baselineFields) || priorBaseline[key] !== baseline[key] || text === baseline[key]) known.add(key)
      else driftSince[key] = row.collection.sampledAt ?? row.createdAt
    }
  }
  return [...new Set([...Object.keys(value), ...Object.keys(prior), ...Object.keys(baseline)])].map(key => {
    const included = approved(key, current.baselineFields)
    const drift = included && !!value[key] && !!baseline[key] && value[key] !== baseline[key]
    return {
      key, included, drift, actual: value[key], previous: prior[key], expected: included ? baseline[key] : undefined,
      unknown: included && (!value[key] || !!expected && !baseline[key]),
      since: current.baselineId && drift ? driftSince[key] ?? current.collection.sampledAt ?? current.createdAt : undefined,
      changed: !!value[key] && !!prior[key] && value[key] !== prior[key],
    }
  })
}

export function displayFact(key: string, value: string | null | undefined, bytes: (n: number) => string) {
  if (value == null || !value) return '未知'
  return key === '内存' || key === '交换空间' || key.startsWith('挂载 ') ? bytes(Number(value)) : value
}
