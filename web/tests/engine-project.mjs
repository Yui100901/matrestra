import assert from 'node:assert/strict'
import { test } from 'node:test'
import { fragment } from '../src/features/delivery/templates.ts'
import { fromEntry, projectPlan } from '../src/features/engine/projectPlan.ts'
import { append } from '../src/features/engine/model.ts'

const chain = fragment({ recipe: 'BUILD_DISTRIBUTE', profile: 'compile@3', target: 'service@5', repository: true, product: 'product_web_id' })
const target = { id: 'service', revision: 5, stage: 'production', machine: { target: 'server-b' } }
const profile = { id: 'compile', revision: 3, machine: { target: 'server-a' }, products: [{ name: 'web' }] }
const resources = { profiles: [profile], targets: [target], canBuild: true, canDeploy: false, canExecute: true }

test('project execution reviews only the selected entry and every reachable branch', () => {
  const both = append(chain, chain)
  const selected = fromEntry(both, 'start')
  assert.deepEqual(selected, chain.nodes)
  assert.equal(projectPlan(selected, resources).length, 2)
  const branched = { ...both, edges: [...both.edges, { from: 'start', to: both.nodes[5].id, when: 'false' }] }
  assert.equal(projectPlan(fromEntry(branched, 'start'), resources).length, 4)
})

test('build and deploy use a named output on the same or different servers', () => {
  const [build, deploy] = projectPlan(chain.nodes, resources)
  assert.equal(build.profile, profile)
  assert.equal(build.issue, '')
  assert.equal(deploy.target, target)
  assert.equal(deploy.issue, '')
  assert.equal(deploy.product, 'web')
  assert.equal(deploy.transfer, '跨机部署')
  assert.equal(projectPlan(chain.nodes, { ...resources, targets: [{ ...target, machine: profile.machine }] })[1].transfer, '同机部署')
})

test('a changed revision or missing project permission is never silently accepted', () => {
  const issue = extra => projectPlan(chain.nodes, { ...resources, ...extra }).map(v => v.issue)
  assert.match(issue({ profiles: [{ ...profile, revision: 4 }] })[0], /修订/)
  assert.match(issue({ targets: [{ ...target, revision: 6 }] })[1], /修订/)
  assert.match(issue({ profiles: [{ ...profile, products: [] }] })[1], /产物/)
  assert.match(issue({ canBuild: false })[0], /构建权限/)
  assert.match(issue({ canExecute: false, canDeploy: true })[1], /生产执行权限/)
  assert.match(issue({ targets: [{ ...target, stage: 'test' }] })[1], /测试部署权限/)
})
