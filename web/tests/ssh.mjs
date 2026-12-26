import assert from 'node:assert/strict'
import { createServer } from 'node:net'
import { once } from 'node:events'
import { launch, withHost } from './runtime.mjs'
import { api, apply, assign, bootstrap, button, choose, enable, field, member, noOverflow, secret, text } from './live.mjs'

const browser = await launch()
const offline = createServer(socket => socket.destroy())
offline.listen(0, '127.0.0.1')
await once(offline, 'listening')
try {
  for (const tag of ['ssh', 'complete']) {
    await withHost('dist-' + tag, async (url, code) => {
      const admin = await browser.newPage()
      const owner = await browser.newPage({ viewport: { width: 320, height: 880 } })
      const visitor = await browser.newPage()
      owner.setDefaultTimeout(12000)
      visitor.setDefaultTimeout(12000)
      const errors = []
      for (const p of [owner, visitor]) {
        p.on('pageerror', err => errors.push(err.name))
        p.on('response', r => { if (r.status() >= 400) errors.push(new URL(r.url()).pathname) })
      }
      await bootstrap(admin, url, code)
      await enable(admin, url, 'catalog', 'nodes', 'vault', 'ssh')
      const user = await member(admin, owner, url, 'registrar', '节点维护员')
      const reader = await member(admin, visitor, url, 'reviewer', '复核员')
      await assign(admin, url, user.id, '节点接入', ['nodes.types', 'nodes.define', 'nodes.create', 'nodes.read', 'vault.manage',
        'vault.use', 'ssh.read', 'ssh.manage', 'ssh.trust', 'ssh.observe', 'ssh.probe'])
      await assign(admin, url, reader.id, '查看节点接入', ['nodes.read', 'ssh.read'])
      const definition = await api(owner, url, 'nodes/types/publish', {
        definition: { name: '构建节点', kind: 'server', schema: { properties: [], events: [], actions: [] } },
      })
      const node = await api(owner, url, 'nodes/save', { change: { action: 'create', name: '备用主机', typeId: definition.id, version: 1,
        endpoints: [{ label: '主连接', host: '127.0.0.1', port: offline.address().port, transport: 'ssh', capabilities: [] }] } })
      const { endpoints } = await api(owner, url, 'nodes/detail', { id: node.id })
      const use = async (change, value = '') => {
        const { token } = await api(owner, url, 'vault/review', { change, value, proof: { password: user.password } })
        return api(owner, url, 'vault/apply', { change, value, token })
      }
      const password = secret()
      const cred = await use({ action: 'create', name: '连接凭据', purpose: 'connection' }, password)
      await use({ action: 'attach', id: cred.id, revision: cred.revision, kind: 'connection', memberId: user.id, target: endpoints[0].id })
      const open = async page => {
        await page.goto(url + '/console/ssh')
        await text(page, 'SSH 主机连接').waitFor()
        await button(page, '节点详情').click()
        await text(page, '此类节点可作为静态资源使用，无需完成联网接入。').waitFor()
        const [detail] = await Promise.all([
          page.waitForResponse(r => new URL(r.url()).pathname === '/api/v1/ssh/detail'),
          button(page, '查看 SSH 接入').click(),
        ])
        assert.equal(detail.status(), 200, 'load scoped SSH detail')
        await button(page, '刷新 SSH 接入').waitFor()
      }
      await open(owner)
      await field(owner, 'SSH 登录用户').fill('runner')
      await choose(owner, 'SSH 认证方式', '密码')
      await choose(owner, '连接凭据', cred.id + ' · v1')
      await button(owner, '预览接入配置').click()
      await apply(owner, user.password)
      await button(owner, '观测主机指纹').click()
      await text(owner, '连接超时或不可达').waitFor()
      assert.equal(await button(owner, '只读连通测试').count(), 0)
      assert.equal((await owner.content()).includes(password), false)
      await noOverflow(owner)
      await open(visitor)
      await text(visitor, '等待观测').waitFor()
      for (const name of ['预览接入配置', '观测主机指纹', '核验主机指纹', '只读连通测试']) assert.equal(await button(visitor, name).count(), 0)
      assert.deepEqual(errors, [])
      console.log(tag, 'SSH configuration, pre-auth failure, scoped controls and narrow viewport passed')
    }, run => run('setup-code'), tag)
  }
} finally {
  offline.close()
  await browser.close()
}
