import type { ContainerHost, GraphDraft, GraphInput, ImageProductVersion } from '../../api/generated'
import { validDigest } from './composePlan.ts'
import { dockerBinding, hostPin } from './dockerSteps.ts'
import { arrange, freeId, nodeOf } from './model.ts'

export const imageProductPin = (name: string, revision: number) => name + '@' + revision
export function versionSource(item: ImageProductVersion, host: ContainerHost, allowRegistry = true) {
  if (!validDigest(item.image) || !host.projectId || item.host.projectId !== host.projectId ||
      item.host.platform !== host.platform || host.disabledImages) return
  if (host.engine && item.host.engine === host.engine && item.host.fingerprint === host.fingerprint)
    return { source: 'local' as const, digest: item.image }
  if (allowRegistry && host.stage === 'test' && host.registry && item.host.registry === host.registry &&
      item.registration.pushedBy && item.manifest && validDigest(item.manifest))
    return { source: 'pull' as const, digest: item.manifest }
}

// The optional record consumes the exact build node. A matching push in the
// preset is part of the same run and adds a separately verified registry copy.
export function recordImage(draft: GraphDraft, project: string, host: ContainerHost, pin: string) {
  const build = draft.nodes.find(n => n.type === 'containers.build' || n.type === 'containers.dockerfile')
  const same = (n: typeof build) => n && n.inputs?.some(i => i.name === 'project' && i.value === project) &&
    n.inputs.some(i => i.name === 'target' && i.value === hostPin(host)) &&
    n.inputs.some(i => i.name === 'platform' && i.value === host.platform)
  if (!build || !same(build) || !/^[a-z][a-z0-9_]{0,39}@[1-9][0-9]*$/.test(pin) || host.projectId !== project || host.stage !== 'test' || host.disabledImages) return
  const push = draft.nodes.find(v => v.type === 'containers.push' && same(v) &&
    v.inputs?.some(i => i.name === 'image' && i.from === build.id && i.port === 'image'))
  const tail = push || build
  const links = draft.edges.filter(e => e.from === tail.id)
  if (links.length !== 1 || draft.nodes.length >= 256) return
  const edge = links[0]!
  const inputs: GraphInput[] = [...dockerBinding(project, host), { name: 'product', value: pin },
    { name: 'image', from: build.id, port: 'image' }]
  if (push) inputs.push({ name: 'manifest', from: push.id, port: 'manifest' })
  const id = freeId(draft, 'record')
  const node = { ...nodeOf(id, 'containers.record', 0, 0), label: '登记镜像 · ' + pin.split('@')[0], inputs }
  const nodes = draft.nodes.slice()
  nodes.splice(nodes.indexOf(tail) + 1, 0, node)
  return arrange({ nodes, edges: draft.edges.flatMap(e => e === edge ? [{ ...e, to: id }, { from: id, to: e.to }] : [e]) })
}
