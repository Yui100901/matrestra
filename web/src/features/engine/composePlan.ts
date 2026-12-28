import type { ComposeManifest, ComposeService, ContainerHost } from '../../api/generated'

export const composeLimit = 32 * 1024
export const imageToken = '${IMAGE}'
export const composeExample = [
  'name: demo', 'services:', '  api:', '    image: ' + imageToken,
  '    network_mode: none', '    read_only: true',
].join('\n')
export const validDigest = (v: string) => /^sha256:[a-f0-9]{64}$/.test(v)
export const validContainer = (v: string) => /^[a-zA-Z0-9][a-zA-Z0-9_.-]{1,119}$/.test(v) && !/^[a-f0-9]{64}$/.test(v)

type Target = Pick<ContainerHost, 'registry' | 'platform'>
export const pinnedImage = (image: string, target?: Target) => validDigest(image) ||
  !!target?.registry && image.startsWith(target.registry + '@') && validDigest(image.slice(target.registry.length + 1))

// Only whole, explicit image placeholders have meaning. No substitution
// within a repository name, expression evaluation, or default expansion.
function variable(value: string) {
  const match = /^\$(?:([A-Z][A-Z_0-9]*)|\{([A-Z][A-Z_0-9]*)(?::?\?[^{}$]*)?\})$/.exec(value)
  const key = match?.[1] || match?.[2] || ''
  if (key === 'IMAGE' || key === 'VEYOPS_IMAGE') return imageToken
  return /^VEYOPS_IMAGE_[A-Z0-9_]{1,48}$/.test(key) ? '$' + key : undefined
}
type Service = { key: string; name: string; image: string; after: string[] }
type Mapping = Map<string, unknown>
class Invalid extends Error {}
function check(ok: unknown, message: string): asserts ok {
  if (!ok) throw new Invalid(message)
}

function mapping(value: unknown, context: string, allowed?: string[]): Mapping {
  check(value instanceof Map && value.size, context + ' 应为非空映射。')
  for (const key of value.keys()) {
    check(typeof key === 'string' && /^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$/.test(key), context + ' 有无效的字段或服务名。')
    check(!allowed || allowed.includes(key), context + ' 不支持字段 ' + key + '。请移除后再导入。')
  }
  return value
}

function dependencies(value: unknown, context: string): string[] {
  if (value === undefined) return []
  if (Array.isArray(value)) {
    check(value.every(v => typeof v === 'string') && new Set(value).size === value.length, context + ' 依赖列表无效。')
    return value
  }
  const map = mapping(value, context + ' 的 depends_on')
  for (const settings of map.values()) {
    const v = mapping(settings, '依赖', ['condition']).get('condition')
    check(v === 'service_started' || v === 'service_healthy', '仅支持启动或健康后继续的依赖。')
  }
  return [...map.keys()]
}

function service(key: string, spec: unknown, prefix: string, target?: Target, managed = false): Service {
  const opts = mapping(spec, '服务 ' + key, [
    'image', 'container_name', 'depends_on', 'platform', 'network_mode', 'read_only', 'restart', 'cap_drop', 'security_opt',
    ...(managed ? ['ports', 'volumes', 'environment'] : []),
  ])
  const name = opts.has('container_name') ? opts.get('container_name') : prefix ? prefix + '-' + key + '-1' : key
  check(typeof name === 'string' && validContainer(name), key + ' 需要合法的容器名称（2 至 120 个字符）。')
  const image = opts.get('image')
  check(typeof image === 'string' && (variable(image) || pinnedImage(image, target)),
    key + ' 需要 ' + imageToken + '、服务器上的镜像 ID，或目标已绑定的私库路径@sha256:摘要。')
  if (opts.has('platform')) check(opts.get('platform') === target?.platform, key + ' 的镜像平台与服务器不符。')
  for (const [field, expected] of [['network_mode', 'none'], ['read_only', 'true'], ['restart', 'no']] as const) {
    if (managed && field !== 'restart') continue
    check(!opts.has(field) || opts.get(field) === expected, key + ' 仅支持 ' + field + ': ' + expected + '。')
  }
  for (const [field, expected] of [['cap_drop', 'ALL'], ['security_opt', 'no-new-privileges:true']] as const) {
    const values = opts.get(field)
    check(!opts.has(field) || Array.isArray(values) && values.length === 1 && values[0] === expected,
      key + ' 仅支持 ' + field + ': [' + expected + ']。')
  }
  return { key, name, image: variable(image) ?? image, after: dependencies(opts.get('depends_on'), key) }
}


type VolumeUse = { volumes: Set<string>; sockets: Set<string> }
function lines(v: unknown, key: string, max: number): string[] {
  if (v === undefined) return []
  check(Array.isArray(v) && v.length <= max && v.every(x => typeof x === 'string'), key + ' 仅接受短格式列表。')
  return v
}
function stackVariables(raw: unknown, key: string) {
  const refs: ComposeService['environment'] = []
  if (raw === undefined) return refs
  const seen = new Set<string>()
  function add(name: unknown, value?: unknown) {
    const message = key + ' 的环境变量仅支持名称或 ' + '$' + '{变量名} 引用。请先在项目变量中导入值。'
    check(typeof name === 'string' && /^[A-Za-z_][A-Za-z0-9_]{0,127}$/.test(name) && !seen.has(name), message)
    const match = typeof value === 'string' && /^\$\{([A-Za-z_][A-Za-z0-9_]{0,127})\}$/.exec(value)
    check(value === undefined || match, message)
    refs.push({ name, variable: match ? match[1]! : name })
    seen.add(name)
  }
  if (raw instanceof Map) for (const [name, val] of raw) add(name, val)
  else for (const item of lines(raw, key + ' 的环境变量', 512)) {
    const idx = item.indexOf('=')
    if (idx < 0) add(item)
    else add(item.slice(0, idx), item.slice(idx + 1))
  }
  check(refs.length <= 512, key + ' 的环境变量过多。')
  return refs
}
function stackService(service: Service, spec: Mapping, use: VolumeUse): ComposeService {
  const { key: name, name: container, after } = service
  const networkMode = spec.get('network_mode') ?? 'bridge'
  check(networkMode === 'none' || networkMode === 'bridge', name + ' 只支持独立桥接网络或 none。')
  const readOnly = spec.get('read_only') ?? 'false'
  check(readOnly === 'true' || readOnly === 'false', name + ' 的 read_only 需要 true 或 false。')
  const raw = spec.get('depends_on')
  const depends = after.map(dep => ({ name: dep, healthy: raw instanceof Map && raw.get(dep)?.get('condition') === 'service_healthy' }))
  const ports = lines(spec.get('ports'), name + ' 的端口', 128).map(line => {
    check(networkMode !== 'none', name + ' 已禁用网络，无法发布端口。')
    const m = /^(?:(127\.0\.0\.1|0\.0\.0\.0):)?([1-9][0-9]{0,4}):([1-9][0-9]{0,4})(?:\/(tcp|udp))?$/.exec(line)
    check(m && Number(m[2]) <= 65535 && Number(m[3]) <= 65535, name + ' 请使用 8080:80 或 127.0.0.1:8080:80/tcp 这样的端口映射。')
    const socket = m[2] + '/' + (m[4] || 'tcp')
    check(!use.sockets.has(socket), '主机端口 ' + socket + ' 重复。')
    use.sockets.add(socket)
    return (m[1] || '127.0.0.1') + ':' + m[2] + ':' + m[3] + '/' + (m[4] || 'tcp')
  })
  const mounts = new Set<string>()
  const paths = ['/proc', '/sys', '/dev', '/etc/hosts', '/etc/hostname', '/etc/resolv.conf']
  const volumes = lines(spec.get('volumes'), name + ' 的卷', 8).map(line => {
    const m = /^([a-zA-Z0-9][a-zA-Z0-9_.-]{1,119}):(\/[^:\s\\]+)(?::(ro|rw))?$/.exec(line)
    check(m, name + ' 仅支持命名卷，如 data:/data:rw。不能绑定主机目录。')
    const dest = m[2]!
    check(!mounts.has(m[1]!) && !dest.slice(1).split('/').some(p => !p || p === '.' || p === '..') &&
      !paths.some(p => p === dest || p.startsWith(dest + '/') || dest.startsWith(p + '/')), name + ' 的挂载点受保护、无效或与其他卷重叠。')
    paths.push(dest)
    mounts.add(m[1]!)
    use.volumes.add(m[1]!)
    return m[1] + ':' + dest + ':' + (m[3] || 'rw')
  })
  return { name, container, depends, ports, volumes, networkMode, readOnly: readOnly === 'true', environment: stackVariables(spec.get('environment'), name) }
}
function stackDefinition(root: Mapping, name: string, specs: Mapping, services: Service[]) {
  check(name, '托管发布需要在清单顶层指定 name，用于识别同一服务栈的后续版本。')
  const use: VolumeUse = { volumes: new Set(), sockets: new Set() }
  const definition = { name, services: services.map(s => stackService(s, specs.get(s.key) as Mapping, use)) }
  if (root.has('volumes')) {
    const declared = root.get('volumes')
    check(declared instanceof Map, '顶层 volumes 应为命名卷映射。')
    for (const [key, v] of declared) check(use.volumes.has(key) && (v === '' || v == null || v instanceof Map && !v.size),
      '仅支持当前服务使用的本地命名卷，不能引用外部卷或自定义驱动。')
    check(declared.size === use.volumes.size, '请在顶层 volumes 中声明所有用到的卷。')
  }
  return definition
}

// A Compose file is input to a one-time graph compiler. Never forward it to a
// shell, interpolate an environment or silently skip unsupported directives.
export type Reader = typeof import('yaml') | null | undefined
export function composePlan(text: string, target: Target | undefined, reader: Reader, managed = false): { services: Service[]; definition?: Omit<ComposeManifest, 'projectId'>; error?: string } {
  try {
    check(reader, reader === null ? '清单解析器载入失败，请刷新页面后重试。' : '正在载入清单解析器…')
    const { isAlias, isNode, parseDocument, visit } = reader
    check(text.trim(), '请提供 Compose 清单。')
    check(text.length <= composeLimit && new TextEncoder().encode(text).length <= composeLimit, '清单不能超过 32 KiB。')
    check(!text.includes('[已脱敏]'), '清单含脱敏内容。请在仓库使用 ' + imageToken + '，或直接粘贴完整的安全配置。')
    const doc = parseDocument(text, { schema: 'failsafe', prettyErrors: false, strict: true, uniqueKeys: true })
    check(!doc.errors.length && !doc.warnings.length, '请检查 YAML 语法、重复字段和文档数量。')
    visit(doc, (_, node, path) => {
      check(path.length <= 16 && !isAlias(node) && (!isNode(node) || !node.tag && !('anchor' in node && node.anchor)),
        '不支持 YAML 锚点、别名、自定义标签或过深的嵌套。')
    })
    const root = mapping(doc.toJS({ mapAsMap: true, maxAliasCount: 0 }), '清单', ['name', 'services', 'version', ...(managed ? ['volumes'] : [])])
    const prefix = root.get('name') ?? ''
    check(typeof prefix === 'string' && (!root.has('name') || /^[a-z0-9][a-z0-9_-]{0,47}$/.test(prefix)), 'Compose 项目名称不合法。')
    const version = root.get('version')
    check(!root.has('version') || typeof version === 'string' && /^[23](?:\.[0-9])?$/.test(version), '仅支持 Compose 2、3 或省略 version。')
    const specs = mapping(root.get('services'), 'services')
    check(specs.size <= 16, '每次最多导入 16 个服务。')
    const pending = [...specs].map(([key, value]) => service(key, value, prefix, target, managed))
    check(new Set(pending.map(v => v.name)).size === pending.length, '存在重复的容器名称。')
    const services: Service[] = []
    while (pending.length) {
      const index = pending.findIndex(v => v.after.every(id => services.some(d => d.key === id)))
      check(index >= 0, 'depends_on 引用了不存在的服务或存在循环依赖。')
      services.push(pending.splice(index, 1)[0]!)
    }
    return managed ? { services, definition: stackDefinition(root, prefix, specs, services) } : { services }
  } catch (e) {
    return { services: [], error: e instanceof Invalid ? e.message : '无法解析 Compose 清单，请检查 YAML 格式。' }
  }
}
