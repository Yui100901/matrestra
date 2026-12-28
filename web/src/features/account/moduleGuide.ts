import { checksByModule } from './readiness'
import { features } from '@features'
import { hostTerms } from './hostSettings'
import { matchesSearch } from '../../patterns/search'

type Guide = { title: string; purpose: string; entries: string[] }

const guide = (title: string, purpose: string, ...entries: string[]): Guide => ({ title, purpose, entries })

// Descriptions are public product vocabulary. Installation, runtime state,
// dependency edges and the user's destinations all come from the host.
const guides = new Map<string, Guide>([
  ['platform', guide('平台内核', '空间管理、空间审计、模块管理和运行队列', 'spaces', 'audit', 'modules')],
  ['iam', guide('身份与访问', '成员登录、角色、权限授予和安全验证', 'members', 'roles', 'grants', 'grant-groups', 'delegation', 'capabilities', 'security')],
  ['catalog', guide('资源目录', '统一查找资源、属性与标签、文档与附件和筛选视图', 'catalog')],
  ['nodes', guide('节点管理', '登记主机和设备，表格导入、批量改名和清单导出，定义类型、属性、动作及分组', 'nodes', 'node-types', 'node-groups')],
  ['identity', guide('设备身份', '注册码、设备接入认证、连接状态和离线处理', 'devices')],
  ['https', guide('HTTPS 设备通道', '设备通过独立 TLS 监听地址发起短连接请求', 'devices')],
  ['wss', guide('WSS 设备通道', '设备使用 WebSocket 长连接接入，共享设备 TLS 监听', 'devices')],
  ['mqtt', guide('MQTT 设备通道', '通过消息代理与主题收发设备消息', 'devices')],
  ['telemetry', guide('遥测与读数', '属性上报、采样历史、期望值、设备事件和多设备对比', 'telemetry')],
  ['actions', guide('单台设备动作', '预检、下发控制、回执与状态确认', 'actions')],
  ['batches', guide('批量设备动作', '群组控制（群控）、分批下发、暂停、重试和跟踪进度', 'batches', 'tasks')],
  ['events', guide('事件与告警', '设备告警阈值、持续时间和订阅', 'telemetry', 'inbox')],
  ['notifications', guide('通知中心', '服务器和运维任务的站内提醒、邮件通知偏好、SMTP 配置和投递对账', 'notifications')],
  ['notices', guide('通知收件箱', '接收并标记本人订阅的设备消息', 'inbox', 'telemetry')],
  ['projects', guide('项目与环境', '项目工作区、环境变量与范围授权', 'projects', 'settings')],
  ['scenes', guide('场景模板', '把多个设备和操作组合成可复用的场景实例', 'scenes')],
  ['clients', guide('控制端授权', '管理外部应用、授权范围、调用与撤销', 'clients')],
  ['vault', guide('凭据库', '保存秘密并通过引用使用，避免在参数中复制密码', 'vault', 'references')],
  ['ssh', guide('服务器管理', '接入服务器、核验指纹并授权远程操作', 'servers', 'nodes')],
  ['engine', guide('流程引擎', '编辑和发布执行图，手动启动、定时触发并查看任务', 'engine', 'tasks', 'calendar')],
  ['delivery', guide('代码交付', '在项目中管理仓库、执行链、产物和部署', 'projects', 'tasks')],
  ['containers', guide('容器与镜像', '管理容器、镜像仓库、离线镜像和应用迁移', 'containers', 'images')],
  ['services', guide('服务监控', 'HTTP 探测、采集来源、健康记录和维护时段', 'services', 'calendar')],
  ['logs', guide('集中日志', '查询和跟随可读的主机或服务日志', 'logs')],
  ['ops', guide('批量运维', '按批执行主机操作，安排定时计划和维护窗口', 'ops', 'calendar')],
  ['ai', guide('AI 助手', '本地适配器、模型对话、只读查询和执行图草稿', 'ai')],
  ['products', guide('产品版本', '维护设备产品、能力版本和发布范围', 'products')],
  ['licenses', guide('许可管理', '设备安装、许可绑定、使用席位和回收', 'licenses')],
  ['notes', guide('示例笔记', '本地示例模块，供验证能力装配使用')],
  ['reports', guide('示例报告', '演示对笔记的依赖和启停检查')],
])

export const knownModules = Array.from(guides.keys()).filter(id => id !== 'notes' && id !== 'reports')
export const describe = (id: string) => guides.get(id) ?? guide(id, '已由当前安装包提供')
export const moduleName = (id: string) => describe(id).title + ' · ' + id
// Use names from the installed assembly. A match never creates a destination.
const menus = new Map(features.filter(v => !v.standalone).map(v => [v.id, v]))
export function relatedMenus(id: string) {
  return describe(id).entries.flatMap(key => {
    const page = menus.get(key)
    return page ? [page] : []
  })
}
// Attribute each word to the most direct match. A query may span a
// feature and a permission or menu. Rank by the least direct word it needs.
export function searchModules<T extends { id: string }>(items: T[], query: string) {
  const words = query.trim().split(/\s+/).filter(Boolean)
  return items.flatMap(item => {
    const { id } = item
    const guide = describe(id)
    const checks = checksByModule.get(id) ?? []
    const sources = [
      { text: id, reason: '命中标识 · ' + id, rank: 0 },
      { text: guide.title, reason: '命中模块 · ' + guide.title, rank: 0 },
      ...checks.map(v => ({ text: v.name, reason: '命中功能 · ' + v.name, rank: 0 })),
      ...hostTerms(id).map(text => ({ text, reason: '宿主自检 · ' + text, rank: 1 })),
      ...checks.flatMap(v => [...v.points, ...v.objects].map(key => ({ text: key, reason: '命中权限 · ' + key, rank: 1 }))),
      { text: guide.purpose, reason: '命中说明', rank: 2 },
      ...relatedMenus(id).flatMap(page => [page.label, ...(page.keywords ?? [])].map(key => ({
        text: key, reason: '关联菜单 · ' + page.label + (key === page.label ? '' : '（' + key + '）'), rank: 3,
      }))),
    ]
    const reasons = new Set<string>()
    let rank = 0
    for (const word of words) {
      const hit = sources.find(source => matchesSearch(word, source.text))
      if (!hit) return []
      reasons.add(hit.reason)
      rank = Math.max(rank, hit.rank)
    }
    return [{ item, reason: [...reasons].join('、'), rank }]
  }).sort((a, b) => a.rank - b.rank)
}
