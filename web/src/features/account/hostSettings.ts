import type { ModuleCheck } from '../../api/generated'

type Setting = {
  module: string | string[]
  name: string
  variables: string
  yes: string
  no: string
  optional?: boolean
}
function setting(module: Setting['module'], name: string, variables: string, yes: string, no: string, optional = false): Setting {
  return { module, name, variables: variables.split(' ').map(v => 'MATRESTRA_' + v).join(' · '), yes, no, optional }
}
function applies(v: Setting, id: string) {
  return typeof v.module === 'string' ? v.module === id : v.module.includes(id)
}

// Only public names and fixed explanations live in the web bundle.
// The host supplies boolean status and counts for installed modules.
export const settings: Record<string, Setting> = {
  device_listener: setting(['https', 'wss'], '设备 TLS 监听', 'DEVICE_LISTEN DEVICE_CERT DEVICE_KEY',
    '设备 TLS 监听已启动，终端是否在线请到设备接入核对。', '设备入口未就绪。请安装超级管理员在「设备接入」中检查 HTTPS/WSS 监听和证书。'),
  broker_config: setting('mqtt', 'MQTT 消息代理', 'MQTT_URL MQTT_USER MQTT_PASSWORD_FILE MQTT_CA',
    '已加载消息代理配置。连接和试连结果请到设备接入查看。', '未配置 MQTT 消息代理、已停用或宿主预置不可用。'),
  git_sources: setting('delivery', '可信 Git 来源', 'GIT_SOURCES', '已加载仓库来源。', '未登记可信仓库来源。'),
  build_hosts: setting('delivery', '构建主机', 'BUILD_HOSTS', '已加载构建主机策略。', '未登记构建主机。'),
  deploy_hosts: setting('delivery', '部署主机', 'DEPLOY_HOSTS', '已加载部署目标策略。', '未登记部署主机。'),
  container_hosts: setting('containers', '容器主机', 'CONTAINER_HOSTS', '已加载容器主机策略。', '未登记容器引擎目标。'),
  node_runtime: setting('ai', 'Node.js 运行环境', 'AGENT_NODE', '已找到本地 Node.js，版本需另行核对。', '未找到本地 Node.js，请核对运行环境。'),
  agent_file: setting('ai', '适配器文件', 'AGENT_PATH', '已找到适配器文件，尚未验证协议兼容性。', '适配器文件缺失或不可用。'),
  model_catalog: setting('ai', 'AI 模型目录', 'AI_MODELS', '已加载模型目录，尚未验证凭据及模型响应。', '没有可用的模型目录，仍可使用离线模板。'),
  model_configuration: setting('ai', '模型目录格式', 'AI_MODELS', '目录格式有效。', '模型配置解析失败，请核对格式和条目。'),
  ops_server_policies: { module: 'ops', name: '服务器独立策略', variables: '', optional: true,
    yes: '按已保存独立运维策略的服务器计数。', no: '尚未单独设置服务器策略，使用默认配置。' },
  ops_commands: setting('ops', '默认运维命令', 'OPS_COMMANDS', '已加载允许的命令，数量包含内置命令。', '没有已登记命令。'),
  ops_root: setting('ops', '默认文件根目录', 'OPS_ROOT', '已设置自定义根目录，未访问远程文件。', '使用默认根目录，未访问远程文件。', true),
  ops_lifecycle: setting('ops', '默认重启与下线策略', 'OPS_LIFECYCLE', '默认允许，仍受目标权限、服务器策略和生产保护限制。', '默认关闭。可逐台配置是否允许整机启停。', true),
  ops_host_policies: setting('ops', '运维部署保护', 'DEPLOY_HOSTS', '按已加载的部署策略检查生产保护。', '未加载部署主机策略。', true),
  extra_networks: setting('services', '服务监控内网放行网段', 'MONITOR_CIDRS', '已配置额外的允许网段，未验证具体目标。', '当前使用默认网络策略。访问内网服务前请核对允许网段。', true),
  gateways: setting('actions', '设备网关', 'GATEWAYS', '按地址和端口统计当前空间已启用的网关。', '当前空间没有已启用的主动下发网关。', true),
  gateway_mtls: setting('actions', '网关双向 TLS', 'GATEWAY_CA GATEWAY_CERT GATEWAY_KEY',
    '已启用网关的已登记证书均在有效期内。', '未启用网关，或存在证书缺失、过期的网关。', true),
}

export const hostTerms = (id: string) => id === 'platform' ?
  ['宿主环境', '备份', '校验', '恢复', '归档', '对账', 'CLI', 'backup', 'reconcile', 'archive-module', 'adopt-permission'] :
  Object.values(settings).filter(v => applies(v, id)).flatMap(v => [v.variables, v.name])

// A link can select only these public checks, never an arbitrary setting,
// module, search term or return address supplied by a caller.
const linkedChecks = new Map([
  ['device_listener', '请安装超级管理员进入设备接入 → HTTPS / WSS 接入，核对当前配置来源、监听和证书。两个通道共用一个监听'],
  ['broker_config', '进入设备接入 → MQTT 接入，核对当前配置来源和连接状态。试连和切换由安装超级管理员执行'],
  ['extra_networks', '进入服务监控设置内网放行范围'],
  ['container_hosts', '进入服务器管理，选择一台服务器，检测并接入 Docker 引擎'],
  ['git_sources', '登记本空间允许使用的 Git 仓库来源'],
  ['build_hosts', '登记允许执行构建的隔离主机及策略'],
  ['deploy_hosts', '登记允许部署的目标主机及环境策略'],
  ['model_catalog', '进入 AI 助手 → 模型设置，登记模型、绑定凭据并测试连接'],
  ['ops_commands', '进入服务器管理，选择服务器 → 运维设置，配置允许的命令和参数'],
  ['ops_root', '进入服务器管理，选择服务器 → 运维设置，指定文件根目录'],
  ['ops_lifecycle', '进入服务器管理，选择服务器 → 运维设置，核对重启与下线权限'],
  ['ops_host_policies', '进入服务器管理，选择服务器，在交付用途中核对部署阶段和生产保护'],
  ['ops_server_policies', '进入服务器管理，选择服务器 → 运维设置，查看或修改当前策略'],
  ['gateways', '进入设备接入 → 设备网关，登记地址并验证连接'],
  ['gateway_mtls', '进入设备接入 → 设备网关，核对信任证书和客户端证书并试连'],
  ['model_configuration', '核对模型清单格式并修正无效条目'],
  ['node_runtime', '核对 Node.js 环境及宿主进程的执行权限'],
  ['agent_file', '核对适配器文件及宿主进程的读取权限'],
])
export type CheckTarget = { module: string; check: string; instruction: string }

export function requestedCheck(params: URLSearchParams): CheckTarget | null | undefined {
  if (!params.has('module') && !params.has('check')) return undefined
  const module = params.get('module')
  const check = params.get('check')
  if (params.size !== 2 || !module || !check) return null
  const instruction = linkedChecks.get(check)
  const value = settings[check]
  return instruction && value && applies(value, module) ? { module, check, instruction } : null
}

export function status(check: ModuleCheck) {
  if (check.code === 'device_listener') return check.ready ? '正在监听' : '监听未就绪'
  if (check.code === 'broker_config') return check.ready ? '配置已加载' : '无生效配置'
  if (check.ready) return check.count == null ? '已就绪' : check.count + ' 项'
  if (check.code === 'ops_root' || check.code === 'extra_networks') return '默认'
  if (check.code === 'ops_lifecycle') return '已关闭'
  return check.count == null ? '未就绪' : '0 项'
}

// The host response may acquire other fields over time. Only these public
// labels, boolean readiness and optional non-negative counts enter a handoff.
export function hostSetting(module: string, check: ModuleCheck) {
  if (!Object.hasOwn(settings, check.code) || typeof check.ready !== 'boolean' ||
    (check.count != null && (!Number.isSafeInteger(check.count) || check.count < 0))) return
  const setting = settings[check.code]
  return setting && applies(setting, module) ? setting : undefined
}

export function settingScope(check: ModuleCheck) {
  if (['ops_commands', 'ops_root', 'ops_lifecycle'].includes(check.code)) return '安装默认值'
  if (check.code === 'ops_server_policies') return '当前空间'
  if (check.code === 'device_listener' || check.code === 'broker_config') return '整套安装'
  return '当前空间与系统预设'
}

export function deploymentChecklist(module: string, check: ModuleCheck) {
  const setting = hostSetting(module, check)
  if (!setting) return
  if (check.code === 'device_listener' || check.code === 'broker_config') return [
    '接入自检 · ' + setting.name,
    '整套安装 · ' + status(check) + '。' + (check.ready ? setting.yes : setting.no),
    linkedChecks.get(check.code) + '。',
    '控制台配置和主动停用优先于启动预置。变更后在此重新检查，自检不会试连。',
  ].join('\n')
  if (module === 'delivery') return [
    '交付配置 · ' + setting.name,
    '当前空间 · ' + status(check) + '。' + (check.ready ? setting.yes : setting.no),
    check.code === 'git_sources' ? '进入项目管理 → 选择项目 → 仓库，添加 Git 仓库并保存。' :
      '进入服务器管理，选择服务器，核验 SSH 后设置' + (check.code === 'build_hosts' ? '构建' : '部署') + '用途。',
    '保存后直接生效。请回到项目管理，核对仓库、执行图及服务器使用权限。',
  ].join('\n')
  if (['services', 'containers', 'ops', 'actions'].includes(module) || check.code === 'model_catalog') return [
    '在线配置 · ' + setting.name,
    settingScope(check) + ' · ' + status(check) + '。' + (check.ready ? setting.yes : setting.no),
    linkedChecks.get(check.code) + '。保存后在此重新检查。',
  ].join('\n')
  const step = linkedChecks.get(check.code)
  return [
    '宿主配置自检 · ' + setting.name,
    '加载状态 · ' + status(check) + '。' + (check.ready ? setting.yes : setting.no),
    '请部署管理员在宿主进程环境中' + (step ?? '核对配置') + '（' + setting.variables + '）。',
    '如有修改，重启服务后在此项点击「重新检查」。这里只读取加载状态，不测试外部连接。请回到业务页核对可用范围。',
  ].join('\n')
}
