import type { FieldSpec, GraphNode, GraphPort, SceneOperation, SceneRole, SceneTemplate } from '../../api/generated'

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
  if (o.kind === 'flow') {
    const devices = o.effects?.reduce((count, e) => count + (t.roles?.find(r => r.key === e.role)?.count ?? 0), 0) ?? 0
    const total = devices + (o.children?.length ?? 0)
    if (total > o.maxExpanded) return '角色设备和子操作合计 ' + total + ' 项，超过累计展开上限，请核对数量或调整上限。'
  }
  // Leave argument mappings intact so the editor can show the old source.
  const from = o.kind === 'flow' ? o.outputs : o.inputs
  const missing = [...o.effects ?? [], ...o.children ?? []].some(item =>
    item.inputs?.some(a => a.from && !from?.some(f => f.key === a.from)))
  if (missing) return '有参数仍引用已移除的开放字段，请重新选择取值方式。'
}

export function actionRoles(roles: SceneRole[], flow: boolean) {
  return roles.filter(r => (flow || r.count === 1) && r.fields.some(f => f.startsWith('action.')))
}

// Editing an old operation retains its effects. A new template can remove
// their role or action even when every public input and output still fits.
export function roleIssue(t: SceneTemplate, o: SceneOperation) {
  const roles = t.roles ?? []
  const direct = o.kind === 'action'
  const eligible = actionRoles(roles, !direct)
  if (direct && !eligible.length) return '当前模板没有可用的单台动作，请改绑支持单台动作的模板。'
  if ((direct && !o.effects?.length) || o.effects?.some(e => !e.role || !e.action)) return '请先选择动作角色与设备动作。'
  const used = new Set<string>()
  for (const effect of o.effects ?? []) {
    const role = eligible.find(r => r.key === effect.role)
    if (!role) return direct ? '原设备角色已失效，请重新选择设备角色和动作。' : '原设备角色已失效，请重新选择或移除该动作。'
    if (!role.fields.includes('action.' + effect.action)) return '当前角色不再允许原设备动作，请重新选择设备动作。'
    if (used.has(effect.role)) return '同一设备角色只能配置一个动作，请改选其他角色或移除重复动作。'
    used.add(effect.role)
  }
  const trigger = o.trigger
  if (o.source === 'RESOURCE_EVENT' && (!trigger || !roles.some(r => r.count === 1 && r.key === trigger.role && r.fields.includes(trigger.field)))) {
    return '请从当前模板中选择单台设备的事件来源。'
  }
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
  // A pinned reference can belong to another project. Check its shape
  // independently of the current project's list and retain server verification.
  if ((o.children?.length ?? 0) > 16) return '固定流程最多允许 16 个子操作，请移除多余项。'
  if (o.children?.some(c => !c.operation.instanceId || !c.operation.key || !(c.operation.version > 0))) {
    return '请选择已授权的子操作版本，或移除未配置的子操作。'
  }
  if (o.children?.some(c => c.operation.instanceId === o.ref.instanceId && c.operation.key === o.ref.key)) {
    return '子操作不能引用同一实例下当前操作的任何版本，请重新选择或移除。'
  }
  if ([...o.effects ?? [], ...o.children ?? []].some(v => !v.end || !ends.some(n => n.id === v.end))) {
    return '动作或子操作的成功出口已不可用，请重新选择。'
  }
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
