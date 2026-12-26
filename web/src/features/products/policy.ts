import type { ProductChange, ProductDetail, ProductFeature, Release } from '../../api/generated'

export const states: Record<string, string> = {
  active: '启用中', paused: '已暂停', draft: '草稿', scheduled: '待发布', published: '已发布',
  disabled: '已停用', deprecated: '已废弃',
}
export const actions: Record<string, string> = {
  create: '新建产品', rename: '修改名称', policy: '设置功能权益', minimum: '设置最低版本',
  pause: '暂停产品', resume: '恢复产品', draft: '新建版本', schedule: '定时发布', cancel: '取消定时',
  publish: '立即发布', disable: '停用版本', restore: '恢复版本', deprecate: '废弃版本',
  install: '登记安装', upgrade: '设置安装版本', uninstall: '卸载实例',
}
export const date = (v?: number) => v ? new Date(v).toLocaleString('zh-CN', { hour12: false }) : '未设置'
export const label = (d: ProductDetail | undefined, id?: string) => d?.releases.find(v => v.id === id)?.label ?? (id || '不限制')
export const feature = (f: ProductFeature) => [
  f.label + ' · ' + f.key + ' v' + f.capability,
  f.access === 'free' ? '免许可' : f.entitlement + ' · ' + (f.seatMode === 'seat' ? '需要席位' : '仅需绑定'),
  f.highRisk ? '高风险，在线复核' : f.local ? '本地功能' : '在线功能',
].join(' / ')

export function available(d: ProductDetail, v: Release) {
  const floor = d.releases.find(r => r.id === d.product.minimum)
  return v.state === 'published' && d.product.state === 'active' &&
    (!floor || v.publishedAt > floor.publishedAt || v.publishedAt === floor.publishedAt && v.order >= floor.order)
}

export const directSave = (action: string) => ['create', 'rename', 'draft'].includes(action)

const key = /^[a-z][a-z0-9_.-]{0,63}$/
export function problem(c: ProductChange, data?: ProductDetail) {
  if (['rename', 'create'].includes(c.action) && !c.name?.trim()) return '请填写产品名称'
  if (c.action === 'rename' && c.name?.trim() === data?.product.name) return '请填写新的产品名称'
  if (c.action === 'draft' && !c.label?.trim()) return '请填写版本名称'
  if (c.action === 'draft' && data?.releases.some(r => r.label === c.label?.trim())) return '此产品已有同名版本'
  if (c.action === 'install' && !c.deviceId) return '请选择设备'
  if (['install', 'upgrade'].includes(c.action) && !c.releaseId) return '请选择支持的版本'
  if (c.action === 'schedule' && (!c.scheduledAt || c.scheduledAt <= Date.now())) return '发布时间必须晚于当前时间'
  if (c.action === 'policy') {
    const seen = new Set()
    for (const f of c.features) {
      if (!f.label.trim() || !key.test(f.key) || f.capability < 1) return '请检查功能名称、标识和能力版本'
      if (seen.has(f.key)) return '同一产品的功能标识不能重复'
      if (f.access === 'licensed' && !key.test(f.entitlement)) return '受限功能必须声明有效的权益标识'
      seen.add(f.key)
    }
  }
  return ''
}
