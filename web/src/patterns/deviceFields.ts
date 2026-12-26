import type { BatchProgress, FieldSpec } from '../api/generated'

// These names are for display and exact searches only. Values crossing the
// wire, including keys we have no name for, always keep their protocol form.
const fields = new Map([
  ['brightness', '亮度'], ['temperature', '温度'], ['humidity', '湿度'],
  ['voltage', '电压'], ['current', '电流'], ['battery', '电量'], ['alert', '告警'],
  ['speed', '速度'], ['pressure', '压力'], ['volume', '音量'], ['color', '颜色'],
])
const actions = new Map([
  ['dim', '调光'], ['reset', '重置'], ['restart', '重启'], ['switch', '开关'],
  ['turn_on', '开启'], ['turn_off', '关闭'], ['set_temperature', '设置温度'],
])

function label(names: Map<string, string>, key: string) {
  const name = names.get(key)
  return name ? name + ' · ' + key : key
}
export const fieldName = (key: string) => label(fields, key)
export const actionName = (key: string) => label(actions, key)
export function fieldKey(search: string) {
  const term = search.trim()
  for (const [key, name] of fields) if (term === name || term === fieldName(key)) return key
  return term
}

export function problem(f: FieldSpec, value = '') {
  const name = fields.get(f.key) ?? f.key
  if (value === '') return f.required ? '请填写' + name : ''
  if (f.type === 'string') {
    if ([...value].length > f.maxLength) return name + '最多允许 ' + f.maxLength + ' 个字符'
    if (f.choices?.length && !f.choices.includes(value)) return '请从选项中选择' + name
  } else if (f.type === 'boolean') {
    if (!['true', 'false'].includes(value)) return '请为' + name + '选择是或否'
  } else {
    const n = Number(value)
    if (!/^-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?$/.test(value) || !Number.isFinite(n)) return name + '应为有效数字'
    if (f.type === 'integer' && !Number.isSafeInteger(n)) return name + '应为有效整数'
    if (f.minimum != null && n < f.minimum) return name + '不能低于 ' + f.minimum + f.unit
    if (f.maximum != null && n > f.maximum) return name + '不能超过 ' + f.maximum + f.unit
  }
  return ''
}

export function pendingChecks(v: BatchProgress) {
  return Math.max(0, v.counts.unknown - (v.reconciled ?? 0))
}

export function batchLabel(v: BatchProgress) {
  const params = v.parameters?.map(p => {
    const value = p.value === 'true' ? '是' : p.value === 'false' ? '否' : p.value || '见详情'
    return (fields.get(p.key) ?? p.key) + ' ' + value + (p.mixed ? '（规格不同）' : p.unit)
  })
  return [actionName(v.action), ...(params ?? []), '第 ' + v.currentWave + '/' + v.waves + ' 批',
    '成功 ' + v.counts.succeeded + '/' + v.counts.total + ' 台'].join(' · ')
}

export function describeInputs(json: string, fieldsForAction: Pick<FieldSpec, 'key' | 'unit'>[] = []) {
  const pairs = Object.entries(JSON.parse(json) as Record<string, unknown>)
  return pairs.map(([key, value]) => {
    const field = fieldsForAction.find(f => f.key === key)
    const unit = typeof value === 'number' ? field?.unit ?? '' : ''
    const display = typeof value === 'boolean' ? value ? '是' : '否' : JSON.stringify(value)
    return (fields.get(key) ?? key) + ' ' + display + unit
  }).join('，') || '无需输入参数'
}

export const actionStates: Record<string, string> = {
  queued: '等待投递', sent: '等待回执', received: '等待结果', failed: '执行失败', succeeded: '执行成功',
  blocked: '未发出', cancelled: '已取消', unknown: '结果不明', overdue: '已过截止时间，待核对',
}
