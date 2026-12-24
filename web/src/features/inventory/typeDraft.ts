import type { FieldSpec, NodeType } from '../../api/generated'

// Only descriptors are allowed. Do not retain observed values, credentials,
// action payloads, or review results, even if the wire structs grow later.
function field(f: FieldSpec): FieldSpec {
  const { key, type, required, unit, minimum, maximum, maxLength, choices, freshSeconds, access } = f
  return { key, type, required, unit, minimum, maximum, maxLength, choices: choices?.slice(), freshSeconds, access }
}

export function typeDraft({ id, version, name, kind, schema }: NodeType): NodeType {
  return { id, version, name, kind, schema: {
    properties: schema.properties.map(field),
    events: schema.events.map(({ key, fields, freshSeconds, access }) => ({ key, freshSeconds, access, fields: fields.map(field) })),
    actions: schema.actions.map(({ key, risk, access, inputs, outputs, retrySafe, confirm }) => ({
      key, risk, access, retrySafe, confirm, inputs: inputs.map(field), outputs: outputs.map(field),
    })),
  } }
}

export function typeChanges(saved: NodeType, latest: NodeType) {
  const changes = ['暂存基于版本 ' + saved.version + '，当前为版本 ' + latest.version]
  if (saved.name !== latest.name) changes.push('名称从「' + saved.name + '」变为「' + latest.name + '」')
  const current = typeDraft(latest)
  const names = { properties: '属性', events: '事件', actions: '动作' }
  for (const list of ['properties', 'events', 'actions'] as const) {
    const a = saved.schema[list], b = current.schema[list]
    const keys = new Set([...a, ...b].map(v => v.key))
    for (const key of keys) {
      const left = a.find(v => v.key === key)
      const right = b.find(v => v.key === key)
      if (JSON.stringify(left) !== JSON.stringify(right)) {
        changes.push(names[list] + '「' + key + '」' + (!left ? '仅在当前版本' : !right ? '仅在暂存版本' : '定义不同'))
      }
    }
  }
  return changes
}
