import type { FieldSpec } from '../../api/generated'

export type Limits = Record<'above' | 'below' | 'seconds', string>

export function rangeHint({ minimum, maximum, unit }: FieldSpec) {
  return (minimum == null ? '' : minimum + unit + ' < ') + '下界 < 上界' +
    (maximum == null ? '' : ' < ' + maximum + unit)
}

function numeric(input: string) {
  const value = input.trim()
  return /^[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?$/.test(value) ? Number(value) : NaN
}

export function validateWindow(field: FieldSpec, values: Limits) {
  const { minimum, maximum, unit } = field
  const above = numeric(values.above)
  const below = numeric(values.below)
  const seconds = numeric(values.seconds)
  const errors: Partial<Limits> = {}
  if (!Number.isFinite(above)) errors.above = '请填写有效的上界'
  else if (maximum != null && above >= maximum) errors.above = '上界须小于 ' + maximum + unit + '，否则无法触发告警'
  else if (minimum != null && above <= minimum) errors.above = '上界须大于 ' + minimum + unit
  if (!Number.isFinite(below)) errors.below = '请填写有效的下界'
  else if (minimum != null && below <= minimum) errors.below = '下界须大于 ' + minimum + unit + '，否则无法恢复'
  else if (maximum != null && below >= maximum) errors.below = '下界须小于 ' + maximum + unit
  if (!errors.above && !errors.below && above <= below) {
    errors.above = '上界须大于 ' + below + unit
    errors.below = '下界须小于 ' + above + unit
  }
  if (!Number.isInteger(seconds) || seconds < 1 || seconds > 86400) errors.seconds = '请输入 1–86400 之间的整数秒数'
  return { errors, valid: !Object.keys(errors).length, above, below, seconds }
}
