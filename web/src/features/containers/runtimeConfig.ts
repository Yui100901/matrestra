import { stringify } from 'yaml'
import type { ContainerInventory, ContainerItem } from '../../api/generated'

export const maxExport = 16
export type ConfigFormat = 'compose' | 'run'
type Issue = { id: string; reason: string }
type Entry = { id: string; name: string; image: string; service: string; notes: string[] }
type Service = Record<string, unknown>
const identifier = /^[a-f0-9]{64}$/
const imageID = /^sha256:[a-f0-9]{64}$/
const safeName = /^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,254}$/
const envKey = /^[a-zA-Z_][a-zA-Z0-9_]{0,127}$/
const user = /^[a-zA-Z0-9_][a-zA-Z0-9_.-]*(?::[a-zA-Z0-9_][a-zA-Z0-9_.-]*)?$/
const variable = '<填写实际值>'
const unique = (items: string[]) => [...new Set(items)].sort()
const safePath = (path: string) => /^\/[a-zA-Z0-9_+@. /-]*$/.test(path) && path.trim() === path &&
  !path.split('/').some(part => part === '.' || part === '..')
const quote = (s: string) => "'" + s.replaceAll("'", "'\\''") + "'"

function port(value: string) {
  const m = /^(?:(\d{1,3}(?:\.\d{1,3}){3})|\[[a-fA-F0-9:.]+\]):([1-9]\d{0,4}):([1-9]\d{0,4})\/(tcp|udp|sctp)$/.exec(value)
  return !!m && (!m[1] || m[1].split('.').every(x => Number(x) < 256)) && Number(m[2]) <= 65535 && Number(m[3]) <= 65535
}

function networkMode(v: ContainerItem) {
  const names = unique(v.config?.networks ?? [])
  const mode = v.network
  if (mode === 'none' && names.every(n => n === 'none')) return { mode: 'none' }
  if (['bridge', 'default', ''].includes(mode) && names.every(n => n === 'bridge')) return { mode: 'bridge' }
  if (!names.includes(mode) || names.some(n => !safeName.test(n) || ['none', 'host', 'bridge'].includes(n))) return {}
  return { names }
}

// Render the positive list of already projected fields. The raw inspect
// response, host paths, labels, entry point and arguments are never inputs.
function render(v: ContainerItem, volumes: Set<string>, networks: Set<string>) {
  const c = v.config!
  const notes: string[] = []
  const service: Service = { image: v.image, container_name: v.name, read_only: v.readOnly }
  const args = ['docker run', '--detach', '--name', quote(v.name)]
  function add(flag: string, value: string) { args.push(flag, quote(value)) }
  if (v.readOnly) args.push('--read-only')
  if (Number.isSafeInteger(v.arguments) && v.arguments > 0) notes.push('已省略入口与命令参数 ' + v.arguments + ' 项')
  if (v.privileged) notes.push('已省略特权设置')
  if (v.autoRemove) notes.push('已省略退出后自动删除')
  if (c.healthcheck) notes.push('需另行设置健康检查')
  if (v.user) {
    if (user.test(v.user)) { service.user = v.user; add('--user', v.user) }
    else notes.push('请手动补充运行用户')
  }
  if (v.workingDir) {
    if (safePath(v.workingDir)) { service.working_dir = v.workingDir; add('--workdir', v.workingDir) }
    else notes.push('请手动补充工作目录')
  }
  if (v.restart) {
    const count = c.restartMaxRetry ?? 0
    if (['always', 'unless-stopped', 'no'].includes(v.restart) ||
      (v.restart === 'on-failure' && Number.isSafeInteger(count) && count >= 0)) {
      const policy = v.restart === 'on-failure' && count > 0 ? v.restart + ':' + count : v.restart
      service.restart = policy
      add('--restart', policy)
    } else notes.push('请手动核对重启策略')
  }
  if (c.tty) { service.tty = true; args.push('--tty') }
  if (c.openStdin) { service.stdin_open = true; args.push('--interactive') }
  if (c.memory > 0 && Number.isSafeInteger(c.memory)) {
    service.mem_limit = c.memory + 'b'
    add('--memory', String(c.memory))
  }
  if (c.nanoCpus > 0 && Number.isSafeInteger(c.nanoCpus)) {
    const cpus = (c.nanoCpus / 1e9).toFixed(9).replace(/0+$/, '').replace(/\.$/, '')
    service.cpus = cpus
    add('--cpus', cpus)
  }
  const keys = unique(c.environment.filter(k => envKey.test(k)))
  if (keys.length) service.environment = Object.fromEntries(keys.map(k => [k, variable]))
  for (const key of keys) add('--env', key + '=' + variable)
  if (keys.length < Math.max(v.environment, c.environment.length)) notes.push('部分变量名重复或不可用')
  const ports = unique(c.portBindings.filter(port))
  if (ports.length) service.ports = ports
  for (const value of ports) add('--publish', value)
  if (ports.length < c.portBindings.length) notes.push('已省略重复或无法识别的端口')
  const net = networkMode(v)
  if (net.mode) {
    service.network_mode = net.mode
    add('--network', net.mode)
  } else if (net.names) {
    service.networks = net.names
    for (const name of net.names) { networks.add(name); add('--network', name) }
  } else notes.push('当前网络模式需手动核对，未写入草稿')
  const attachments = []
  for (const m of v.mounts) {
    if (m.type !== 'volume' || !safeName.test(m.name) || !['ro', 'rw'].includes(m.access) || !safePath(m.destination)) continue
    const ro = m.access === 'ro'
    volumes.add(m.name)
    attachments.push({ type: 'volume', source: m.name, target: m.destination, read_only: ro })
    add('--mount', 'type=volume,source=' + m.name + ',target=' + m.destination + (ro ? ',readonly' : ''))
  }
  if (attachments.length) service.volumes = attachments
  if (attachments.length < v.mounts.length) notes.push('已省略 ' + (v.mounts.length - attachments.length) + ' 项非命名卷或信息不完整的挂载')
  args.push(quote(v.image))
  return { service, notes, command: args.join(' ') }
}

export function configDraft(inventory: ContainerInventory, ids: string[]) {
  if (ids.length < 1 || ids.length > maxExport || new Set(ids).size !== ids.length || ids.some(id => !identifier.test(id))) {
    throw new Error('请在同一服务器选择 1 至 16 个不同的容器。')
  }
  const volumes = new Set<string>(), networks = new Set<string>(), names = new Set<string>()
  const services = new Map<string, Service>()
  const commands: string[] = [], entries: Entry[] = [], issues: Issue[] = []
  for (const id of ids) {
    const found = inventory.containers.filter(v => v.id === id)
    const v = found[0]
    if (found.length !== 1 || !v?.config || !imageID.test(v.image) || !safeName.test(v.name) || names.has(v.name)) {
      issues.push({ id, reason: !found.length ? '已移除或当前不可见' : '容器标识、镜像或配置无法核对' })
      continue
    }
    names.add(v.name)
    const data = render(v, volumes, networks)
    const preferred = safeName.test(v.config.service) ? v.config.service : v.name
    let service = preferred
    for (let i = 2; services.has(service); i++) service = preferred + '-' + i
    if (preferred !== service) data.notes.push('服务名重复，已改为 ' + service)
    services.set(service, data.service)
    entries.push({ id, name: v.name, image: v.image, service, notes: data.notes })
    commands.push(data.command)
  }
  const external = (names: Set<string>) => names.size ? Object.fromEntries([...names].sort().map(n => [n, { external: true }])) : undefined
  const guidance = ['# 脱敏草稿。请先核对本机镜像、网络、卷、启动命令和权限，并补填环境变量。']
  if (issues.length) guidance.push('# 未纳入草稿的容器数量为 ' + issues.length)
  for (const v of entries) if (v.notes.length) guidance.push('# ' + v.name + ' · ' + v.notes.join('。'))
  const header = guidance.join('\n') + '\n\n'
  const compose = stringify({ services: Object.fromEntries(services), volumes: external(volumes), networks: external(networks) },
    { lineWidth: 0, compat: 'yaml-1.1' })
  return { entries, issues, compose: entries.length ? header + compose : '', run: entries.length ? header + commands.join('\n\n') + '\n' : '' }
}

export type ConfigDraft = ReturnType<typeof configDraft>
