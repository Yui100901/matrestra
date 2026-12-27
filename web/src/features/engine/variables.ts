import type { GraphPort, GraphValue, Setting } from '../../api/generated'
import { safePort, valid } from './model.ts'

export function compatibleVariables(values: Setting[], ports: GraphPort[], editing: boolean) {
  return values.filter(v => {
    if (!/^[A-Za-z_][A-Za-z0-9_-]{0,63}$/.test(v.name) || !['text', 'number', 'boolean'].includes(v.kind)) return false
    const p = ports.find(p => p.name === v.name)
    if (p && p.kind !== v.kind) return false
    if (editing) return safePort({ name: v.name, label: v.name, kind: v.kind, required: true })
    return !!p && !p.setting && (!p.overrides?.length || p.overrides.includes('MANUAL')) && valid(p, v.value)
  })
}

export function pinVariables(ports: GraphPort[], selected: Setting[]): GraphPort[] {
  const next = ports.slice()
  for (const { id, name, version, kind } of selected) {
    const i = next.findIndex(p => p.name === name)
    const setting = { id, version }
    if (i < 0) next.push({ name, label: name, kind, required: true, setting })
    else next[i] = { ...next[i]!, setting, default: undefined, overrides: undefined }
  }
  return next
}

export function runVariables(inputs: GraphValue[], selected: Setting[]): GraphValue[] {
  const retained = inputs.filter(i => !selected.some(v => v.name === i.name))
  return retained.concat(selected.map(({ name, value }) => ({ name, value })))
}
