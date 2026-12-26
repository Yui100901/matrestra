import type { JobInventory, MigrationRef } from '../../api/generated'
import { fragment } from './templates.ts'

export const areas: Record<string, string> = {
  source: '仓库与引用', tools: '工具与版本', identity: '执行身份', workspace: '工作路径',
  credentials: '凭据用途', locks: '锁与互斥范围', products: '产物与路径', effects: '外部副作用',
  plugins: '插件', dependencies: '其他依赖', triggers: '触发入口', checks: '测试与业务检查',
}
export const mappings: Record<string, string> = { reuse: '可复用', rebind: '重新绑定', rewrite: '人工改写', unsupported: '未支持' }
export const purposes: Record<string, string> = {
  none: '不用凭据', repository: '仓库读取', connection: '连接服务器', delivery: '作业授权', repository_connection: '仓库与服务器',
}
export const recipes: Record<string, string> = { BUILD_ONLY: '仅构建', BUILD_DISTRIBUTE: '构建并跨机分发' }
export const labels: Record<string, string> = {
  inventory: '待对照', blocked: '存在差异', ready: '可演练交接', isolated: '双方已冻结', active: '新入口已放行',
  withdrawing: '新入口已冻结', restored: '已允许恢复旧入口', finished: '演练已结束',
  save: '保存盘点', compare: '登记对照', freeze_old: '确认旧入口已停用', enable_new: '放行验证过的新版本',
  freeze_new: '立即冻结新入口', restore_old: '允许恢复旧入口', finish: '结束隔离演练',
  capacity: '交付容量或作业秘密约束未满足', comparison: '等待同提交双跑记录', parameters: '入口参数不同', content: '产物摘要不同', tests: '测试结果未通过',
  business: '业务检查未通过', commit: '仓库或提交不一致', deployment: '目标回执未通过', upstream: '上游运行不同',
}
export const next: Record<string, string[]> = {
  ready: ['freeze_old'], isolated: ['enable_new', 'restore_old'], active: ['freeze_new'],
  withdrawing: ['restore_old'], restored: ['finish'],
}
export const options = (v: Record<string, string>) => Object.entries(v).map(([value, label]) => ({ value, label }))
export const refOf = ({ projectId, id, revision }: MigrationRef) => ({ projectId, id, revision })
export const blocker = (v: string) => v.startsWith('fact.') ? (areas[v.slice(5)] ?? v) + '尚未解决' : labels[v] ?? v

export function emptyInventory(): JobInventory {
  return {
    name: '', owner: '', recipe: 'BUILD_ONLY', parameters: [],
    facts: Object.keys(areas).map(area => ({
      area, note: area === 'credentials' ? 'none' : '', resolved: false,
      mapping: ['source', 'credentials', 'identity', 'triggers'].includes(area) ? 'rebind' : 'rewrite',
    })),
  }
}

// Never populate scripts, trigger sources, credentials or deploy destinations
// from free text. Target and profile bindings require a separate edit.
export function jobDraft(v: JobInventory) {
  const recipe = v.recipe === 'BUILD_DISTRIBUTE' ? 'BUILD_DISTRIBUTE' : 'BUILD_ONLY'
  const draft = fragment({ recipe, target: '', profile: '', repository: true, product: 'artifact' })
  const entry = draft.nodes[0]!
  entry.parameters = [...(entry.parameters ?? []), ...v.parameters.map(p => ({ name: p.name, kind: p.kind, label: p.name, required: true }))]
  return draft
}
