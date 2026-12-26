import assert from 'node:assert/strict'
import { api, secret } from './live.mjs'

export const adminPoints = [
  'products.read', 'products.create', 'products.publish', 'products.policy', 'products.install',
  'licenses.read', 'licenses.issue', 'licenses.renew', 'licenses.shorten', 'licenses.transfer',
  'licenses.ban', 'licenses.revoke', 'licenses.limits', 'licenses.archive', 'licenses.cleanup',
]

export const scope = id => ({ project: 'software', environment: 'product', node: id, object: id })

export function commands(page, url, password) {
  return async function save(path, change) {
    if (path === 'clients' && change.action === 'register' ||
        path === 'products' && ['create', 'rename', 'draft'].includes(change.action)) {
      return api(page, url, path + '/apply', { change })
    }
    if (path === 'projects') {
      const { stamp } = await api(page, url, 'projects/preview', change)
      const { token } = await api(page, url, 'projects/review', { change, stamp })
      return api(page, url, 'projects/apply', { change, token })
    }
    const impact = path === 'licenses' && change.action !== 'issue' ||
      path === 'clients' && ['enable', 'disable', 'revoke'].includes(change.action) ||
      path === 'products' && !(await api(page, url, 'products/preview', change)).requiresProof
    const { token } = await api(page, url, path + '/review', impact ? { change } : { change, proof: { password } })
    return api(page, url, path + '/apply', { change, token })
  }
}

export async function product(save, name, features = [
  { key: 'edit', label: '绘制', capability: 1, access: 'licensed', entitlement: 'pro',
    seatMode: 'seat', highRisk: false, local: true },
]) {
  const p = await save('products', { action: 'create', name })
  return save('products', { action: 'policy', id: p.id, revision: p.revision, features })
}

export async function grantRenewal(admin, url, actor, productId) {
  const registry = await api(admin, url, 'iam/authorization')
  const role = registry.roles.find(r => r.builtin === 'license_operator')
  assert.ok(role && role.permissions.includes('licenses.renew'))
  assert.ok(!role.permissions.includes('licenses.shorten') && !role.permissions.includes('licenses.revoke'))
  return api(admin, url, 'iam/bindings', { memberId: actor.id, roleId: role.id, roleRevision: role.revision,
    scopes: [scope(productId)] })
}

export function licenseCommand(v, action, values = {}) {
  return { id: v.id, productId: v.productId, revision: v.revision, requestId: secret(), action, ...values }
}
