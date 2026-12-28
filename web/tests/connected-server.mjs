import assert from 'node:assert/strict'
import { api, assign, bootstrap, enable, member } from './live.mjs'
import { withSSHFixture } from './local-ssh.mjs'
import { withHost } from './runtime.mjs'

// Isolated identities with a pinned loopback server and a per-member reference.
// No ssh.use, ops, or collection grants are implicit.
export async function withConnectedServer(browser, tag, test, modules = [], options = {}) {
  await withHost('dist-' + tag, (url, code, runtime) => withSSHFixture(runtime.root, async host => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: options.viewport ?? { width: 320, height: 844 } })
    const guest = await browser.newPage()
    try {
      page.setDefaultTimeout(20000)
      await bootstrap(admin, url, code)
      await enable(admin, url, 'catalog', 'nodes', 'vault', 'ssh', ...modules)
      const user = await member(admin, page, url, 'hostuser', '机房维护')
      const reader = await member(admin, guest, url, 'auditor', '只读核对')
      const serverAccess = await assign(admin, url, user.id, '机房服务器', ['nodes.types', 'nodes.read', 'nodes.create', 'nodes.manage', 'vault.use', 'vault.manage',
        'ssh.read', 'ssh.manage', 'ssh.observe', 'ssh.trust', 'ssh.probe'])
      await assign(admin, url, reader.id, '复核主机', ['nodes.read', 'ssh.read'])
      await assign(admin, url, reader.id, '查看审计', ['platform.audit'])
      const call = (route, input, status) => api(page, url, route, input, status)
      const change = async (module, change, extra = {}) => {
        if ((module === 'vault' && change.action === 'create') ||
          (module === 'ssh' && change.action === 'configure' && change.revision === 0)) {
          return call(module + '/apply', { change, ...extra })
        }
        const proof = module === 'vault' ? { password: user.password } : undefined
        const { token } = await call(module + '/review', { change, proof, ...extra })
        return call(module + '/apply', { change, token, ...extra })
      }
      const node = await call('nodes/save', { change: { action: 'create', typeId: 'builtin.server', version: 1,
        name: '验证机房', endpoints: [{ label: '本地端点', host: '127.0.0.1', port: host.port, transport: 'ssh', capabilities: [] }] } })
      const { endpoints } = await call('nodes/detail', { id: node.id })
      const endpointId = endpoints[0].id
      const credential = await change('vault', { action: 'create', name: '连接凭据', purpose: 'connection' }, { value: host.password })
      await change('vault', { action: 'attach', id: credential.id, revision: credential.revision,
        kind: 'connection', target: endpointId, memberId: user.id }, { value: '' })
      const ref = ({ revision }) => ({ nodeId: node.id, nodeRevision: node.revision, revision })
      const config = { endpointId, credentialId: credential.id, version: credential.version, user: 'fixture', method: 'password' }
      const binding = await change('ssh', { ...ref({ revision: 0 }), action: 'configure', config })
      const seen = await call('ssh/observe', ref(binding))
      assert.equal(seen.binding.observed.fingerprint, host.pin)
      const trusted = await change('ssh', { ...ref(seen.binding), action: 'trust', identity: seen.binding.observed })
      const target = ref(trusted)
      assert.equal((await call('ssh/probe', target)).status, 'connected')
      const detail = () => call('ssh/detail', { id: node.id })
      const link = url + '/console/nodes?node=' + node.id
      await test({ admin, page, guest, host, user, reader, url, call, change, target, config, detail, link, runtime, serverAccess })
    } finally {
      await Promise.all([admin.close(), page.close(), guest.close()])
    }
  }), run => run('setup-code'), tag, options)
}
