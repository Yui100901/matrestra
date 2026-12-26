import assert from 'node:assert/strict'
import { createServer } from 'node:net'
import { once } from 'node:events'
import { checkSSHOnboarding } from './ssh-onboarding.mjs'
import { checkServerInfo } from './server-info.mjs'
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
      await assign(admin, url, reader.id, '只读 SSH', ['ssh.read'])
      await visitor.goto(url + '/console/ssh')
      await text(visitor, '没有访问权限').waitFor()
      assert.equal(await visitor.getByRole('link', { name: 'SSH 主机连接', exact: true }).count(), 0)
      await assign(admin, url, reader.id, '查看节点', ['nodes.read', 'catalog.read'])
      const lamp = await api(owner, url, 'nodes/types/publish', {
        definition: { name: '基础灯具', kind: 'device', schema: { properties: [], events: [], actions: [] } },
      })
      await api(owner, url, 'nodes/save', { change: { action: 'create', name: '大厅灯具', typeId: lamp.id, version: 1, endpoints: [] } })
      await visitor.goto(url + '/console/ssh')
      await text(visitor, '请联系管理员登记服务器，并分配节点和 SSH 的查看权限。').waitFor()
      assert.equal(await visitor.getByRole('link', { name: /登记服务器|创建服务器类型|分配连接引用|前往 SSH 接入/ }).count(), 0)
      await owner.goto(url + '/console/ssh')
      await text(owner, '当前没有可见服务器。请先登记服务器节点，核对节点与 SSH 授权。').waitFor()
      assert.equal(await text(owner, '大厅灯具').count(), 0)
      await owner.getByRole('link', { name: '登记服务器' }).click()
      await text(owner, '正在登记服务器节点，可先建档，也可填写 SSH 地址和端口。').waitFor()
      await noOverflow(owner)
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
      await owner.goto(url + '/console/vault?node=' + node.id + '&endpoint=' + endpoints[0].id)
      await button(owner, '分配引用').click()
      await choose(owner, '使用人', '节点维护员 · ' + user.id)
      await button(owner, '填入来源页的目标').click()
      assert.equal(await field(owner, '目标标识').inputValue(), endpoints[0].id)
      await noOverflow(owner)
      await button(owner, '核对影响').click()
      await apply(owner, user.password)
      const open = async page => {
        await page.goto(url + '/console/ssh')
        await page.getByRole('heading', { name: 'SSH 主机连接', exact: true }).waitFor()
        const requests = []
        const trace = r => {
          const path = new URL(r.url()).pathname
          if (/^\/api\/v1\/(ssh|vault)\//.test(path)) requests.push(path)
        }
        page.on('request', trace)
        const [detail] = await Promise.all([
          page.waitForResponse(r => new URL(r.url()).pathname === '/api/v1/ssh/detail'),
          page.getByRole('link', { name: '前往 SSH 接入' }).click(),
        ])
        assert.equal(detail.status(), 200, 'load scoped SSH detail')
        assert.equal(new URL(page.url()).searchParams.get('node'), node.id)
        await text(page, 'SSH 接入').waitFor()
        await text(page, '最近连通测试 · 当前配置暂无测试记录').waitFor()
        await button(page, '刷新 SSH 接入').waitFor()
        await noOverflow(page)
        assert.equal(new URL(page.url()).searchParams.get('connect'), '1')
        assert.ok(requests.every(path => path === '/api/v1/ssh/detail' ||
          page === owner && path === '/api/v1/vault/references'), 'opening the guide must not operate the host')
        assert.equal(requests.filter(p => p === '/api/v1/ssh/detail').length, 1)
        page.off('request', trace)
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
      const checkProfile = async () => {
        await text(visitor, '等待观测').waitFor()
        assert.equal(visitor.url(), url + '/console/nodes?node=' + node.id)
        const section = visitor.getByRole('region', { name: 'SSH 接入状态' })
        await text(section, 'runner@127.0.0.1:' + offline.address().port).waitFor()
        await section.getByText(/尚未核验/).waitFor()
        await button(section, '查看 SSH 接入').waitFor()
        await noOverflow(visitor)
      }
      await visitor.goto(url + '/console/catalog')
      await visitor.getByRole('article', { name: node.name }).getByRole('link', { name: '节点详情' }).click()
      await checkProfile()
      await visitor.goto(url + '/console/nodes')
      await field(visitor, '搜索节点').fill(node.name)
      await button(visitor, '节点详情').click()
      await checkProfile()
      await visitor.setViewportSize({ width: 320, height: 844 })
      await visitor.goto(url + '/console/home')
      await button(visitor, '打开导航').click()
      await field(visitor.getByRole('navigation', { name: '功能导航' }), '查找菜单').fill(node.name)
      await button(visitor, '在节点中搜索').click()
      await visitor.getByRole('link', { name: '节点详情 · ' + node.name + ' · ' + node.id }).click()
      await checkProfile()
      const basic = await browser.newPage()
      const limited = await member(admin, basic, url, 'basic', '仅查看节点')
      await assign(admin, url, limited.id, '节点清单只读', ['nodes.read'])
      const leaked = []
      basic.on('request', r => {
        const path = new URL(r.url()).pathname
        if (/^\/api\/v1\/(ssh|vault)\//.test(path)) leaked.push(path)
      })
      await basic.goto(visitor.url())
      await text(basic, '此类节点可作为静态资源使用，无需完成联网接入。').waitFor()
      assert.equal(await basic.getByRole('region', { name: 'SSH 接入状态' }).count(), 0)
      assert.deepEqual(leaked, [])
      await basic.close()
      assert.deepEqual(errors, [])
      console.log(tag, 'SSH configuration, pre-auth failure, scoped controls and narrow viewport passed')
    }, run => run('setup-code'), tag)
  }
  await checkSSHOnboarding(browser)
  await checkServerInfo(browser)
} finally {
  offline.close()
  await browser.close()
}
