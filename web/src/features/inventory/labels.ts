import type { Account, NodeSchema, NodeType } from '../../api/generated'

export const kinds: Record<string, string> = { server: '服务器', software: '软件实例', device: '设备', custom: '自定义' }
export const typeTitle = (t: NodeType) => t.builtin ? t.name + '（内置）' : t.name === '服务器' ? '服务器（自定义）' : t.name
export const options = (map: Record<string, string>) => Object.entries(map).map(([value, label]) => ({ value, label }))
export const has = (a: Account, key: string) => a.permissions.includes(key) || a.scoped.includes(key)
export const summary = (v: NodeSchema) => v.properties.length + ' 项属性 · ' + v.events.length + ' 个事件 · ' + v.actions.length + ' 个动作'
export const capabilities = (s?: NodeSchema) => s ? [
  ...s.properties.map(f => ({ value: 'property.' + f.key, label: '属性 · ' + f.key })),
  ...s.events.map(e => ({ value: 'event.' + e.key, label: '事件 · ' + e.key })),
  ...s.actions.map(a => ({ value: 'action.' + a.key, label: '动作 · ' + a.key + (a.risk === 'high' ? ' · 高风险' : '') + (a.access === 'licensed' ? ' · 需许可' : '') })),
] : []
