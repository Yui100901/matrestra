import type { GraphDraft, GraphTemplateEntry, GraphTemplateField, GraphTemplatePlan, GraphTemplatePreview, GraphTemplateQuery } from '../../api/generated'

export type Choices = Record<string, string | undefined>

export function selectBinding(entry: GraphTemplateEntry, values: Choices, key: string, value?: string) {
  const next = { ...values, [key]: value }
  if (values[key] !== value) for (const child of entry.fields) {
    if (child.parent === key) delete next[child.key]
  }
  return next
}

// The editor and preview request must agree about which inputs remain open.
export function bindingValue(field: GraphTemplateField, values: Choices) {
  const value = values[field.key]
  if (!value || field.parent && !values[field.parent]) return
  switch (field.kind) {
    case 'settings': case 'variables':
      return field.options?.some(v => v.value === value) ? value : undefined
    case 'seconds':
      return /^[1-9]\d{0,4}$/.test(value) && Number(value) <= 86400 ? value : undefined
    case 'profile': case 'target': case 'repository': case 'artifact': case 'workspace': case 'product':
      return value
  }
}

// The only editable input is a target choice for each server-issued key.
// Never return a projected draft to the server or apply a partially bound preview.
export function templatePlan(query: GraphTemplateQuery, entry: GraphTemplateEntry | undefined,
  values: Choices): GraphTemplatePlan | undefined {
  if (!entry || entry.issues.length || !query.target.id || !query.source.id ||
    query.source.projectId === query.target.projectId || query.source.id === query.target.id) return
  const bindings = []
  for (const field of entry.fields) {
    const value = bindingValue(field, values)
    if (!value) return
    bindings.push({ key: field.key, value })
  }
  return { query, entry: entry.index, bindings }
}

export function templateReady(base: GraphDraft, preview: GraphTemplatePreview) {
  const d = preview.fragment
  if (!d || !Array.isArray(d.nodes) || !Array.isArray(d.edges) || !d.edges.length ||
    !/^[a-f0-9]{64}$/.test(preview.digest) || preview.issues.length ||
    d.nodes[0]?.type !== 'engine.start' || !d.nodes.some(n => n.type === 'engine.end')) return false
  const ids = new Set(d.nodes.map(n => n.id))
  return ids.size === d.nodes.length && !base.nodes.some(n => ids.has(n.id)) &&
    d.nodes.every((n, i) => !!n.id && !n.sources?.length && (i === 0 || n.type !== 'engine.start') &&
      !n.parameters?.some(p => p.kind === 'credential') &&
      !n.inputs?.some(v => v.name === 'credential' || v.from && !ids.has(v.from))) &&
    d.edges.every(e => ids.has(e.from) && ids.has(e.to))
}
