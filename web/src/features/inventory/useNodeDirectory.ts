import { useEffect, useLayoutEffect, useState } from 'react'
import type { Device, Node, NodeGroup, NodeType, SSHStatus } from '../../api/generated'
import { endpoints } from '../../api/routes'
import { connected, states } from '../../patterns/deviceSession'
import { useNavigation } from '../../patterns/Navigation'
import { useRead } from '../../patterns/useRead'
import type { Context } from '../account/Workspace'
import { has, kinds, typeTitle } from './labels'

const statuses: Record<string, string> = {
  registered: '已登记', unconfigured: '待配置', pending: '待核验', trusted: '已信任',
  connected: '上次测试通过', issue: '需处理', online: '已联网', offline: '未联网',
}
const sshLabels: Record<string, string> = {
  unconfigured: 'SSH 未配置', unverified: '等待观测指纹', pending: '待核验指纹', trusted: '指纹已信任',
  changed: '指纹变化，已阻断', stale: '接入配置已失效', connected: '上次测试通过',
  unreachable: '连接超时或不可达', authentication_failed: '认证失败', credential_expired: '凭据版本不可用',
}
type Summary = { state: string; label: string; at?: number; collection?: SSHStatus['collection'] }
function summary(n: Node, ssh: SSHStatus | undefined, device: Device | undefined, now: number): Summary {
  if (ssh && ssh.nodeRevision === n.revision) {
    const value = ssh.state === 'trusted' && ssh.probeStatus ? ssh.probeStatus : ssh.state
    const state = value === 'unverified' ? 'pending' : statuses[value] ? value : 'issue'
    return { state, label: sshLabels[value] ?? '请核对接入', at: ssh.probedAt, collection: ssh.collection }
  }
  if (device && device.node.revision === n.revision) {
    const online = connected(device, now)
    return { state: online ? 'online' : 'offline', label: online ? '已联网' :
      device.state === 'active' ? '未联网' : states[device.state] ?? '待核对', at: device.lastSeen }
  }
  return { state: 'registered', label: '已登记' }
}
const size = 12
const identifier = /^[A-Za-z0-9._-]{1,80}$/
function one(params: URLSearchParams, key: string) {
  const value = params.get(key) ?? ''
  return params.getAll(key).length === 1 && identifier.test(value) ? value : ''
}

// Only opaque IDs and enumerated filters travel across reloads. Search text,
// selections, host addresses and results remain in this workspace's memory.
function selection(params: URLSearchParams) {
  const out = new URLSearchParams()
  for (const key of ['group', 'type', 'state', 'page']) {
    const value = one(params, key)
    if (value) out.set(key, value)
  }
  return out
}
export function nodeListHref(params: URLSearchParams, focus?: string) {
  const query = selection(params)
  if (query.size && focus) query.set('focus', focus)
  return '/console/nodes' + (query.size ? '?' + query : '')
}

export function useNodeDirectory({ account, client }: Context, rows: Node[] | undefined, types: NodeType[] | undefined,
  keyword: string, enabled: boolean) {
  const { params, replaceQuery, memory, navigate, node } = useNavigation()
  const canSeeGroups = has(account, 'nodes.read') && (has(account, 'nodes.groups') || has(account, 'nodes.approve'))
  const groups = useRead(client, 'nodeGroups', canSeeGroups && (enabled || !!node))
  const seeSSH = enabled && !!endpoints.sshStatuses && has(account, 'ssh.read')
  const seeDevices = enabled && !!endpoints.deviceList && has(account, 'identity.read')
  const ssh = useRead(client, 'sshStatuses', seeSSH)
  const devices = useRead(client, 'deviceList', seeDevices)
  const [now, tick] = useState(Date.now)
  useEffect(() => {
    if (!devices.data?.length) return
    tick(Date.now())
    const timer = window.setInterval(() => tick(Date.now()), 5000)
    return () => window.clearInterval(timer)
  }, [devices.data])
  const [focus] = useState(() => !node && !memory.filters && one(params, 'focus'))
  useLayoutEffect(() => {
    if (focus && memory.y == null) { memory.row = focus; memory.y = 0 }
  }, [focus, memory])
  const memberships = new Map<string, NodeGroup[]>()
  for (const group of groups.data ?? []) {
    for (const m of group.members) {
      const items = memberships.get(m.id) ?? []
      items.push(group)
      memberships.set(m.id, items)
    }
  }
  const bindings = new Map(ssh.data?.map(b => [b.nodeId, b]))
  const sessions = new Map(devices.data?.map(d => [d.node.id, d]))
  const definitions = new Map(types?.map(t => [t.id, t]))
  const group = canSeeGroups ? one(params, 'group') : ''
  const type = one(params, 'type')
  const state = one(params, 'state')
  const selected = groups.data?.find(g => g.id === group)
  const typesInUse = new Map<string, string>()
  const statusOptions = new Set<string>()
  const details = new Map<string, Summary & { typeName: string }>()
  const term = keyword.trim().toLowerCase()
  const matches = rows?.filter(n => {
    const status = summary(n, bindings.get(n.id), sessions.get(n.id), now)
    const definition = definitions.get(n.typeId)
    const typeName = definition ? typeTitle(definition) : kinds[n.kind] ?? n.kind
    typesInUse.set(definition ? n.typeId : n.kind, typeName)
    statusOptions.add(status.state)
    details.set(n.id, { ...status, typeName })
    const inGroup = !group || (group === 'none' ? !!groups.data && !memberships.has(n.id) :
      memberships.get(n.id)?.some(g => g.id === group))
    return inGroup && (!type || type === n.typeId || type === n.kind) && (!state || state === status.state) &&
      (n.name + ' ' + n.id).toLowerCase().includes(term)
  })
  const pages = Math.max(1, Math.ceil((matches?.length ?? 0) / size))
  const page = Math.min(pages, Math.max(1, Math.trunc(Number(one(params, 'page'))) || 1))
  const items = matches?.slice((page - 1) * size, page * size)
  function choose(key: string, value = '') {
    replaceQuery(q => {
      q.delete('focus')
      q.delete('page')
      if (value) q.set(key, value)
      else q.delete(key)
    })
  }
  function open(n: Node, editing = false) {
    const query = selection(params)
    if (query.size) replaceQuery(q => q.set('focus', n.id))
    query.set('node', n.id)
    if (editing) query.set('edit', '1')
    navigate('/console/nodes?' + query)
  }
  function clear() {
    replaceQuery(q => { for (const key of ['group', 'type', 'state', 'page', 'focus']) q.delete(key) })
  }
  const ready = !!rows && (!canSeeGroups || !!groups.data || !!groups.error) &&
    (!seeSSH || !!ssh.data || !!ssh.error) && (!seeDevices || !!devices.data || !!devices.error)
  return {
    groups, memberships, group, selected, type, state, matches, items, details, pages, page, choose, open, clear, ready,
    types: Array.from(typesInUse, ([value, label]) => ({ value, label })),
    statuses: Array.from(statusOptions, value => ({ value, label: statuses[value] })),
    error: groups.error || ssh.error || devices.error,
    reload: () => Promise.all([groups.reload(), ssh.reload(), devices.reload()]),
  }
}
export type NodeDirectory = ReturnType<typeof useNodeDirectory>
