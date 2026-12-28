import type { BuildProduct, GraphDraft } from '../../api/generated'
import { arrange, nodeOf } from '../engine/model.ts'
import { productPort } from '../../api/productPorts.ts'

export type ExtraProduct = { target: string; product?: BuildProduct }

// Extend only the historical template. Later services wait for the
// preceding deployment receipt. Existing batch boundaries are preserved.
export function withBundle(template: GraphDraft, first: BuildProduct | undefined, extras: ExtraProduct[]) {
  const draft = structuredClone(template)
  const start = draft.nodes.find(n => n.type === 'engine.start')!
  const end = draft.nodes.find(n => n.type === 'engine.end')!
  const link = draft.edges.find(e => e.to === end.id)!
  const main = start.parameters!.find(p => p.name === 'artifact')!
  if (first) main.product = first
  for (const [i, row] of extras.entries()) {
    const port = 'artifact_' + (i + 2)
    const id = 'product_deploy_' + (i + 2)
    start.parameters!.push({ name: port, label: '部署产物 ' + (i + 2), kind: 'artifact', required: true, product: row.product })
    draft.nodes.splice(draft.nodes.indexOf(end), 0, { ...nodeOf(id, 'delivery.deploy', 0, 0),
      label: '部署 ' + (row.product?.name ?? i + 2), inputs: [
        { name: 'artifact', from: start.id, port }, { name: 'target', value: row.target },
      ] })
    draft.edges.push({ from: link.from, to: id })
    link.from = id
  }
  return extras.length ? arrange(draft) : draft
}

export function exposeProducts(draft: GraphDraft, products: BuildProduct[]) {
  const end = draft.nodes.find(n => n.type === 'engine.end')!
  for (const product of products) {
    const name = productPort(product.name)
    end.outputs!.push({ name, label: product.name, kind: 'artifact', required: true })
    end.inputs!.push({ name, from: 'build', port: name })
  }
}
