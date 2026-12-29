import type { FieldSpec, GraphNode, GraphPort, SceneOperation, SceneTemplate } from '../../api/generated'

// Match scenes/domain.Subset and fields.Contains for already published specs.
// A narrower projection stays valid when its template is widened.
export function fitsTemplate(field: FieldSpec, all: FieldSpec[]) {
  const base = all.find(f => f.key === field.key)
  return !!base && fitsArgument(field, base)
}

// A mapping may rename its source. Every possible value must still fit
// the destination, including the absence of an optional field.
export function fitsArgument(field: FieldSpec, base: FieldSpec) {
  if (base.type !== field.type || base.unit !== field.unit || base.required && !field.required) return false
  if (base.minimum != null && (field.minimum == null || field.minimum < base.minimum)) return false
  if (base.maximum != null && (field.maximum == null || field.maximum > base.maximum)) return false
  if (field.maxLength > base.maxLength) return false
  const choices = base.choices
  return !choices?.length || !!field.choices?.length && field.choices.every(v => choices.includes(v))
}

export function projectionIssue(t: SceneTemplate, o: SceneOperation) {
  if (o.inputs?.some(f => !fitsTemplate(f, t.inputs ?? [])) || o.outputs?.some(f => !fitsTemplate(f, t.outputs ?? []))) {
    return '模板字段已变化，请核对并移除失效的开放字段，再按需重新选择。'
  }
  // Leave argument mappings intact so the editor can show the old source.
  const from = o.kind === 'flow' ? o.outputs : o.inputs
  const missing = [...o.effects ?? [], ...o.children ?? []].some(item =>
    item.inputs?.some(a => a.from && !from?.some(f => f.key === a.from)))
  if (missing) return '有参数仍引用已移除的开放字段，请重新选择取值方式。'
}

// A field reselected from the new template can have the old name but no
// longer match the pinned graph. Keep the same port rules as domain.Graph.
export function matchesPort(port: GraphPort, field: FieldSpec) {
  if (port.name !== field.key) return false
  if (port.kind === 'text') return field.type === 'string'
  if (port.kind === 'select') return field.type === 'string' && !!field.choices?.length &&
    field.choices.every(v => port.options?.includes(v))
  return port.kind === field.type
}

export function graphProjectionIssue(o: SceneOperation, entry: GraphNode, ends: GraphNode[]) {
  const parameters = entry.parameters ?? []
  const required = parameters.find(p => p.required && p.default == null && !p.setting &&
    !o.inputs?.some(f => f.key === p.name && f.required))
  if (required) return '固定入口需要必填输入 ' + required.name + '，请核对开放输入或重新选择流程。'
  const input = o.inputs?.find(f => !parameters.some(p =>
    !p.setting && matchesPort(p, f) && (!p.overrides?.length || p.overrides.includes(o.source))))
  if (input) return '开放输入 ' + input.key + ' 与固定入口不匹配，请移除该字段或重新选择流程。'
  const output = o.outputs?.find(f => !ends.some(n => n.outputs?.some(p => matchesPort(p, f))))
  if (output) return '开放输出 ' + output.key + ' 与流程出口不匹配，请移除该字段或重新选择流程。'
  return ''
}
