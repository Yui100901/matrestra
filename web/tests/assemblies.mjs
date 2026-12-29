import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { checkedAssets } from './asset-files.mjs'
import { endpoints } from '../src/api/generated.ts'

// Extensionless imports must resolve to the same source on Windows and Linux.
// A helper named example.ts can otherwise shadow the lazy page Example.tsx.
const sources = new Map()
for (const file of readdirSync('src', { recursive: true })) {
  if (!/\.tsx?$/.test(file) || file.endsWith('.d.ts')) continue
  const key = file.replace(/\.tsx?$/, '').toLowerCase()
  assert.ok(!sources.has(key), `Ambiguous module paths: ${sources.get(key)} and ${file}`)
  sources.set(key, file)
}

// Verify deployable chunks, including lazy pages. The independent backend
// checks inspect the binary, registered routes, schema and migration history.
const builds = new Map([
  ['dist', 'core'], ['dist-rooms', 'rooms'], ['dist-flows', 'flows'], ['dist-iot', 'iot'], ['dist-mqtt', 'mqtt'], ['dist-wss', 'wss'], ['dist-sensors', 'sensors'], ['dist-directory', 'directory'], ['dist-inventory', 'inventory'],
  ['dist-license', 'license'], ['dist-projects', 'projects'], ['dist-ssh', 'ssh'], ['dist-services', 'services'], ['dist-engine', 'engine'], ['dist-logs', 'logs'], ['dist-ops', 'ops'], ['dist-delivery', 'delivery'], ['dist-containers', 'containers'], ['dist-notifications', 'notifications'], ['dist-ai', 'ai'], ['dist-complete', 'complete'], ['dist-resources', 'resources'],
  ['dist-lab-core', 'core'], ['dist-lab-full', 'full'],
])
const paths = new Set(Object.values(endpoints).map(e => e.path))
// Independent of the bundler's route selection. Only match complete quoted
// strings so that e.g. /modules/entries cannot hide a missing /modules.
const optional = new Map([
  ['notifications', 'notifications'], ['ai', 'ai'],
  ['containers', 'containers'],
  ['projects', 'projects'], ['ssh', 'ssh'], ['services', 'services'], ['logs', 'logs'], ['ops', 'ops'], ['delivery', 'delivery'], ['engine', 'engine'], ['catalog', 'catalog'], ['nodes', 'nodes'], ['devices', 'identity'], ['mqtt', 'mqtt'], ['telemetry', 'telemetry'], ['events', 'events'], ['notices', 'notices'], ['actions', 'actions'], ['batches', 'batches'], ['scenes', 'scenes'], ['clients', 'clients'], ['vault', 'vault'],
  ['products', 'products'], ['licenses', 'licenses'], ['objects', 'notes'],
])
const markers = {
  clients: ['授予实例范围', '登记控制端应用', '确认应用授权', '同意并返回应用'],
  scenes: ['查询调用进度', '新建模板', '场景与操作'],
  batches: ['预检群组动作','查询群控进度'],
  mqtt: ['/api/v1/mqtt/test'],
  actions: ['预检单台动作','投递与回执详情'],
  notifications: ['邮件通道设置', '发送验证码'],
  ai: ['检查适配器', '等待检查', '/api/v1/ai/status', '展开 AI 助手', '侧栏问答'],
  telemetry: ['设备观测','记录期望值'], events: ['告警窗口','我的订阅','event_windows','event_subscriptions'], notices: ['本节点通知'],
  containers: ['管理启停和应用迁移', '停写并打包'],
  delivery: ['锁定提交','产物登记'],
  ops: ['分批运维','暂停阈值'],
  logs: ['日志来源','跟随日志'],
  engine: ['执行图画布','追加模板'],
  // “登记服务” also occurs in the SSH action “登记服务器”.
  services: ['登记服务和查看服务需要分别授权', '服务探测策略', '按当前成员权限定时探测'],
  ssh: ['核验主机指纹','只读连通测试'],
  projects: ['筛选项目','新增环境','导入 .env'],
  catalog: ['/api/v1/catalog/search'], nodes: ['/api/v1/nodes/detail'],
  identity: ['/api/v1/devices/review'], vault: ['/api/v1/vault', '我的引用', '新建凭据'],
  products: ['/api/v1/products/detail', '设置最低版本'],
  licenses: ['/api/v1/licenses/review', '实际占位'],
  notes: ['/api/v1/objects/list'],
}
for (const [folder, name] of builds) {
  const installed = new Set(JSON.parse(readFileSync('assemblies/' + name + '.json')).map(m => m.id))
  const chunks = checkedAssets(folder).filter(f => f.endsWith('.js'))
    .map(file => readFileSync(folder + '/assets/' + file, 'utf8'))
  const entry = readFileSync(folder + '/index.html', 'utf8')
  for (const sample of ['本机灯光练习室', '练习室照明', '下次回执迟到', 'lamp-lab', '/practice.js']) {
    assert.ok(![entry, ...chunks].some(code => code.includes(sample)), folder + ' must not contain the local practice room')
  }
  assert.equal(chunks.some(code => code.includes('查看或切换配置')), installed.has('projects') && installed.has('engine'),
    folder + ' project setting picker')
  for (const path of paths) {
    const owner = optional.get(path.split('/')[3])
    const shipped = chunks.some(code => ['"', "'", '`'].some(q => code.includes(q + path + q)))
    const expected = path.startsWith('/api/v1/device-tls') ? installed.has('https') || installed.has('wss') : !owner || installed.has(owner)
    assert.equal(shipped, expected, folder + ' path ' + path)
  }
  assert.equal(chunks.some(code => code.includes('怎样给多台服务器发送命令？')),
    installed.has('ai') && installed.has('ops'), folder + ' unexpected assistant guide set')
  for (const [owner, values] of Object.entries(markers)) {
    for (const value of values) {
      assert.equal(chunks.some(code => code.includes(value)), installed.has(owner), folder + ' includes ' + value)
    }
  }
  console.log(folder, 'browser API and feature inventory matches', name, 'checked', paths.size, 'paths')
}
