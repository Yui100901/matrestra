import type { BuildProductSet, GraphInput, GraphNode, GraphPort, StepSpec } from '../../api/generated'
import { productOptions } from '../../api/productPorts.ts'
import { specFor } from './model.ts'

export const shell = (v: GraphNode) => v.type === 'delivery.shell' && v.version === 1
export const profilePin = (v: GraphNode) => shell(v) ? v.inputs?.find(i => i.name === 'profile')?.value ?? '' : ''
export function referencedProfiles(nodes: GraphNode[], catalog: StepSpec[]) {
  return [...new Set(nodes.filter(v => specFor(v, catalog)).map(profilePin).filter(v => /^[A-Z2-7]{26}@[1-9]\d*$/.test(v)))].sort()
}

export type OutputChoice = { value: string; label: string; from: string; port: string }

export function outputChoices(nodes: GraphNode[], catalog: StepSpec[], target: GraphPort, binding?: GraphInput, groups?: BuildProductSet[]) {
  const list: OutputChoice[] = []
  for (const v of nodes) {
    const produced = v.type === 'engine.start' ? v.parameters : specFor(v, catalog)?.outputs
    if (!produced) continue
    const add = (port: string, label: string) => list.push({ value: v.id + '.' + port, label: v.id + ' → ' + label, from: v.id, port })
    if (target.kind === 'artifact' && shell(v) && profilePin(v)) {
      const set = groups?.find(row => row.profile === profilePin(v))
      if (set) {
        for (const option of productOptions(set.products)) add(option.value, option.label)
        // Display an existing alias only if that very name is still present.
        if (binding?.from === v.id && (binding.port === 'artifact' || binding.port === 'secondary')) {
          const name = set.aliases[binding.port]
          if (name && set.products.some(item => item.name === name)) add(binding.port, name + '（原绑定 ' + binding.port + '）')
        }
      }
      continue
    }
    for (const q of produced) {
      if (q.kind === target.kind && q.limit === target.limit &&
        (!['select', 'multi'].includes(q.kind) || JSON.stringify(target.options) === JSON.stringify(q.options))) add(q.name, q.name)
    }
  }
  return list
}
