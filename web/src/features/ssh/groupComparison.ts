import type { NodeGroup, SSHGroupInspection, SSHGroupReport, SSHInspectionSnapshot } from '../../api/generated'
import { compareFacts, facts, fieldNames } from './inspectionFacts.ts'

type Name = { id: string; name: string }
export const outcomes = { MATCH: '符合', DRIFT: '偏离', UNKNOWN: '未知' }
export const fieldOutcomes = { EQUAL: '符合', DIFFERENT: '偏离', UNKNOWN: '未知', EXCLUDED: '未纳入' }
export const filterNames = { ALL: '全部服务器', ...outcomes, CHANGED: '较上次变更', MISSING: '采集失败或缺失' }
export type ComparisonFilter = keyof typeof filterNames
type Status = keyof typeof outcomes
type FieldStatus = keyof typeof fieldOutcomes

function snapshot(report: SSHGroupReport, state: SSHGroupInspection, id: string): SSHInspectionSnapshot | undefined {
  const item = report.items.find(v => v.serverId === id)
  if (!item) return
  const baseline = state.baselines.find(v => v.version === report.version)
  const measured = item.sample && ['ready', 'partial'].includes(item.collection.status) && Object.values(facts(item.sample)).some(Boolean)
  return {
    id: report.id, scheduled: report.scheduled, createdAt: report.createdAt, collection: item.collection,
    sample: measured ? item.sample : undefined,
    baselineId: baseline?.reportId, baseline: baseline?.sample, baselineFields: baseline?.fields,
  }
}

function observationTime(v?: SSHInspectionSnapshot) {
  return v?.collection.sampledAt || v?.collection.attemptedAt || null
}

const keys = new Map(Object.entries(fieldNames).map(([key, label]) => [label, key]))

// Use only projected configuration fields. Credentials, connection details,
// addresses, resource history and live process data never enter a report.
export function groupReport(
  group: Pick<NodeGroup, 'id' | 'revision' | 'name' | 'members'>, names: Name[], state: SSHGroupInspection, reportId: string,
) {
  const index = state.reports.findIndex(v => v.id === reportId)
  const report = state.reports[index]
  if (!report || state.groupId !== group.id || state.groupRevision !== group.revision || !report.items.length) return
  const members = new Set(group.members.map(m => m.id))
  const servers = new Map(names.map(v => [v.id, v.name]))
  if (members.size !== group.members.length || report.items.length !== members.size ||
    new Set(report.items.map(v => v.serverId)).size !== members.size ||
    report.items.some(v => !members.has(v.serverId) || !servers.has(v.serverId))) return
  const baseline = state.baselines.find(b => b.version === report.version)
  if (baseline && !members.has(baseline.referenceId)) return
  const hosts = report.items.map(item => {
    const id = item.serverId
    const history = state.reports.slice(index).map(r => snapshot(r, state, id))
      .filter((v): v is SSHInspectionSnapshot => !!v)
    const current = history[0]!
    const fields = compareFacts(current, history.slice(1)).map(v => {
      const status: FieldStatus = !v.included ? 'EXCLUDED' : v.drift ? 'DIFFERENT' : !baseline || v.unknown ? 'UNKNOWN' : 'EQUAL'
      return {
        key: keys.get(v.key) ?? 'disks', label: v.key, status, changed: v.changed,
        actual: v.actual || null, previous: v.previous || null, expected: v.expected || null, firstDifferentAt: v.since ?? null,
      }
    })
    const differences = fields.filter(f => f.status === 'DIFFERENT').length
    const changes = fields.filter(f => f.changed).length
    const unknown = !current.sample || !baseline || fields.some(v => v.status === 'UNKNOWN')
    const status: Status = differences ? 'DRIFT' : unknown ? 'UNKNOWN' : 'MATCH'
    return {
      serverId: id, name: servers.get(id)!, status, changes, differences,
      attemptedAt: current.collection.attemptedAt || null, sampledAt: current.sample ? observationTime(current) : null,
      lastSuccessfulAt: observationTime(history.find(v => !!v.sample)), sampleStatus: current.collection.status, fields,
    }
  })
  return {
    id: report.id, groupId: group.id, groupName: group.name, groupRevision: group.revision, createdAt: report.createdAt,
    source: report.scheduled ? 'SCHEDULED' : 'MANUAL', groupVersionAtSampling: report.version, baselineVersion: baseline?.version ?? null,
    baseline: baseline ? {
      reportId: baseline.reportId, referenceId: baseline.referenceId, fields: baseline.fields, confirmedAt: baseline.confirmedAt,
    } : null,
    counts: counts(hosts), hosts,
  }
}

function counts(hosts: { status: Status }[]) {
  const totals = { MATCH: 0, DRIFT: 0, UNKNOWN: 0 }
  for (const h of hosts) totals[h.status]++
  return totals
}

export type GroupReport = NonNullable<ReturnType<typeof groupReport>>
export type Selection = { status: ComparisonFilter; search: string; changesOnly: boolean }

export function filteredReport(report: GroupReport, { status, search, changesOnly }: Selection) {
  const term = search.trim().toLowerCase()
  const hosts = report.hosts.filter(v => (status === 'ALL' || status === v.status ||
    (status === 'CHANGED' && v.changes > 0) || (status === 'MISSING' && (v.sampleStatus !== 'ready' || !v.sampledAt))) &&
    (v.name + ' ' + v.serverId).toLowerCase().includes(term)).map(v => changesOnly ? {
      ...v, fields: v.fields.filter(f => f.changed || f.status === 'UNKNOWN' || f.status === 'DIFFERENT'),
    } : v)
  return { ...report, counts: counts(hosts), hosts }
}
