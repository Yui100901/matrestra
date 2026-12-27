import assert from 'node:assert/strict'
import { execFileSync, spawn } from 'node:child_process'
import { once } from 'node:events'
import { checkSSHOnboarding } from './ssh-onboarding.mjs'
import { checkServerInfo } from './server-info.mjs'
import { readFileSync, unlinkSync } from 'node:fs'
import { join } from 'node:path'
import { createInterface } from 'node:readline'
import { launch, withHost } from './runtime.mjs'
import { acknowledge, api, apply, assign, bootstrap, button, choose, enable, field, member, noOverflow, secret, settledDialog, text } from './live.mjs'
import { authenticatorCode } from './totp.mjs'

// Three loopback observations: unreachable, first pin, then a changed key.
// The helper accepts no authentication and has no command or session channel.
async function withSSH(tag, work) {
  const rootLogin = tag === 'complete'
  await withHost('dist-' + tag, async (url, code, { root }) => {
    const bin = join(root, process.platform === 'win32' ? 'observations.exe' : 'observations')
    execFileSync('go', ['build', '-trimpath', '-o', bin, './internal/modules/ssh/testdata/observations.go'], {
      cwd: '..', env: { ...process.env, CGO_ENABLED: '0' },
    })
    const child = spawn(bin, [], { cwd: root, stdio: ['pipe', 'pipe', 'inherit'] })
    const exited = once(child, 'close')
    const lines = createInterface({ input: child.stdout })
    try {
      const [line] = await once(lines, 'line', { signal: AbortSignal.timeout(10000) })
      await work(url, code, JSON.parse(line), rootLogin ? join(root, 'db', 'initial-root-password.txt') : undefined)
    } finally {
      lines.close()
      child.stdin.end()
      if (child.exitCode === null && child.signalCode === null) child.kill('SIGTERM')
      await exited
    }
  }, rootLogin ? undefined : run => run('setup-code'), tag)
}

const browser = await launch()
try {
  for (const tag of ['ssh', 'complete']) {
    await withSSH(tag, async (url, code, remote, rootFile) => {
      const owner = await browser.newPage({ viewport: { width: 320, height: 880 } })
      const admin = rootFile ? owner : await browser.newPage()
      const visitor = await browser.newPage()
      owner.setDefaultTimeout(12000)
      visitor.setDefaultTimeout(12000)
      const errors = []
      for (const p of [owner, visitor]) {
        p.on('pageerror', err => errors.push(err.name))
        p.on('response', r => { if (r.status() >= 400) errors.push(new URL(r.url()).pathname) })
      }
      let user
      if (rootFile) {
        const password = readFileSync(rootFile, 'utf8').trim()
        unlinkSync(rootFile)
        await api(admin, url, 'login', { space: 'default', handle: 'root', password })
        await api(admin, url, 'me/password/skip', {})
        user = { ...(await api(admin, url, 'me')).member, password }
      } else {
        await bootstrap(admin, url, code)
        user = await member(admin, owner, url, 'registrar', '节点维护员')
      }
      await enable(admin, url, 'catalog', 'nodes', 'vault', 'ssh')
      assert.equal((await api(owner, url, 'me')).member.installationRoot, !!rootFile)
      const space = rootFile ? 'default' : 'east'
      const reader = await member(admin, visitor, url, 'reviewer', '复核员', space)
      if (!rootFile) await assign(admin, url, user.id, '节点接入', ['nodes.types', 'nodes.define', 'nodes.create', 'nodes.read', 'vault.manage',
        'vault.use', 'ssh.read', 'ssh.manage', 'ssh.trust', 'ssh.observe', 'ssh.probe'])
      await assign(admin, url, reader.id, '只读 SSH', ['ssh.read'])
      await visitor.goto(url + '/console/servers')
      await text(visitor, '没有访问权限').waitFor()
      assert.equal(await visitor.getByRole('link', { name: '服务器管理', exact: true }).count(), 0)
      await assign(admin, url, reader.id, '查看节点', ['nodes.read', 'catalog.read'])
      const lamp = await api(owner, url, 'nodes/types/publish', {
        definition: { name: '基础灯具', kind: 'device', schema: { properties: [], events: [], actions: [] } },
      })
      await api(owner, url, 'nodes/save', { change: { action: 'create', name: '大厅灯具', typeId: lamp.id, version: 1, endpoints: [] } })
      await visitor.goto(url + '/console/servers')
      await text(visitor, '请联系管理员分配可见的服务器。').waitFor()
      assert.equal(await visitor.getByRole('link', { name: /登记服务器|创建服务器类型|分配连接引用|前往 SSH 接入/ }).count(), 0)
      await owner.goto(url + '/console/servers')
      await text(owner, '还没有服务器').waitFor()
      assert.equal(await text(owner, '大厅灯具').count(), 0)
      await owner.getByRole('button', { name: /接入服务器$/ }).click()
      await field(owner, '主机地址').waitFor()
      await button(owner, '取消').click()
      await noOverflow(owner)
      const definition = await api(owner, url, 'nodes/types/publish', {
        definition: { name: '构建节点', kind: 'server', schema: { properties: [], events: [], actions: [] } },
      })
      const node = await api(owner, url, 'nodes/save', { change: { action: 'create', name: '备用主机', typeId: definition.id, version: 1,
        endpoints: [{ label: '主连接', host: '127.0.0.1', port: remote.port, transport: 'ssh', capabilities: [] }] } })
      const { endpoints } = await api(owner, url, 'nodes/detail', { id: node.id })
      const password = secret()
      const cred = await api(owner, url, 'vault/apply', {
        change: { action: 'create', name: '连接凭据', purpose: 'connection' }, value: password,
      })
      await owner.goto(url + '/console/vault?node=' + node.id + '&endpoint=' + endpoints[0].id)
      await button(owner, '分配引用').click()
      await choose(owner, '使用人', user.displayName + ' · ' + user.id)
      await button(owner, '填入来源页的目标').click()
      assert.equal(await field(owner, '目标标识').inputValue(), endpoints[0].id)
      await noOverflow(owner)
      await button(owner, '核对影响').click()
      await apply(owner, user.password)
      if (rootFile) {
        const factor = await api(owner, url, 'me/authenticator/begin', { password: user.password })
        await api(owner, url, 'me/authenticator/enable', { code: authenticatorCode(factor.secret) })
      }
      const open = async page => {
        await page.goto(url + '/console/servers')
        await page.getByRole('heading', { name: '服务器管理', exact: true }).waitFor()
        const requests = []
        const trace = r => {
          const path = new URL(r.url()).pathname
          if (/^\/api\/v1\/(ssh|vault)\//.test(path)) requests.push(path)
        }
        page.on('request', trace)
        const [detail] = await Promise.all([
          page.waitForResponse(r => new URL(r.url()).pathname === '/api/v1/ssh/detail'),
          page.getByRole('link', { name: 'SSH 接入', exact: true }).click(),
        ])
        assert.equal(detail.status(), 200, 'load scoped SSH detail')
        assert.equal(new URL(page.url()).searchParams.get('server'), node.id)
        await button(page, 'SSH 接入').waitFor()
        await text(page, '最近连通测试 · 当前配置暂无测试记录').waitFor()
        await button(page, '刷新 SSH 接入').waitFor()
        await noOverflow(page)
        assert.equal(new URL(page.url()).searchParams.get('tab'), 'ssh')
        assert.ok(requests.every(path => path === '/api/v1/ssh/detail' || path === '/api/v1/ssh/statuses' ||
          page === owner && path === '/api/v1/vault/references'), 'opening the guide must not operate the host')
        assert.equal(requests.filter(p => p === '/api/v1/ssh/detail').length, 1)
        page.off('request', trace)
      }
      await open(owner)
      const posts = []
      owner.on('request', request => {
        const path = new URL(request.url()).pathname
        if (path === '/api/v1/me/authenticator') posts.push('authenticator')
        if (!/\/ssh\/(review|apply)$/.test(path)) return
        const data = request.postDataJSON()
        if (data.proof) posts.push('proof')
        posts.push(path.endsWith('/review') ? 'review' : data.token ? 'apply' : 'save')
      })
      await field(owner, 'SSH 登录用户').fill('invalid name')
      await choose(owner, 'SSH 认证方式', '远端密码')
      const reference = (await api(owner, url, 'vault/references')).find(r => r.credentialId === cred.id && r.state === 'active')
      assert.equal(reference.credentialName, '连接凭据')
      const suffix = reference.referenceId.slice(0, 4) + '…' + reference.referenceId.slice(-6)
      await choose(owner, '连接凭据', '连接凭据 · v1 · ' + suffix)
      assert.ok(await button(owner, '保存接入配置').isDisabled())
      await field(owner, 'SSH 登录用户').fill('builder')
      await button(owner, '保存接入配置').click()
      await text(owner, '等待观测').waitFor()
      assert.deepEqual(posts.splice(0), ['save'])
      assert.ok(await button(owner, '核对接入变更').isDisabled())
      await field(owner, 'SSH 登录用户').fill('runner')
      await button(owner, '核对接入变更').click()
      const cancel = await settledDialog(owner)
      await cancel.getByText(/原配置.*builder@/).waitFor()
      await cancel.getByText(/新配置.*runner@/).waitFor()
      await noOverflow(owner)
      await button(cancel, '取消').click()
      await cancel.waitFor({ state: 'hidden' })
      assert.equal((await api(owner, url, 'ssh/detail', { id: node.id })).binding.user, 'builder')
      assert.deepEqual(posts, [])
      await button(owner, '核对接入变更').click()
      await acknowledge(owner, '/ssh/review')
      assert.deepEqual(posts.splice(0), ['review', 'apply'])
      await button(owner, '观测主机指纹').click()
      await text(owner, '连接超时或不可达').waitFor()
      assert.equal(await button(owner, '只读连通测试').count(), 0)
      assert.equal((await owner.content()).includes(password), false)
      await noOverflow(owner)
      await open(visitor)
      await text(visitor, '等待观测').waitFor()
      for (const name of ['保存接入配置', '核对接入变更', '观测主机指纹', '核验主机指纹', '只读连通测试']) assert.equal(await button(visitor, name).count(), 0)
      const checkProfile = async () => {
        await visitor.waitForURL(url + '/console/servers?server=' + node.id)
        await button(visitor, 'SSH 接入').click()
        const section = visitor.getByRole('region', { name: 'SSH 接入状态' })
        await text(section, 'runner@127.0.0.1:' + remote.port).waitFor()
        await section.getByText(/尚未核验/).waitFor()
        await noOverflow(visitor)
      }
      await visitor.goto(url + '/console/catalog')
      await visitor.getByRole('article', { name: node.name }).getByRole('link', { name: '节点详情' }).click()
      await checkProfile()
      await visitor.goto(url + '/console/servers')
      await field(visitor, '搜索服务器').fill(node.name)
      await button(visitor, '查看详情').click()
      await checkProfile()
      await visitor.setViewportSize({ width: 320, height: 844 })
      await visitor.goto(url + '/console/nodes?node=' + node.id)
      await checkProfile()
      const basic = await browser.newPage()
      const limited = await member(admin, basic, url, 'basic', '仅查看节点', space)
      await assign(admin, url, limited.id, '节点清单只读', ['nodes.read'])
      const leaked = []
      basic.on('request', r => {
        const path = new URL(r.url()).pathname
        if (/^\/api\/v1\/(ssh|vault)\//.test(path)) leaked.push(path)
      })
      await basic.goto(url + '/console/servers?server=' + node.id)
      await text(basic, '服务器已登记').waitFor()
      assert.equal(await basic.getByRole('region', { name: 'SSH 接入状态' }).count(), 0)
      assert.deepEqual(leaked, [])
      await basic.close()

      // The new grant refreshes the live workspace, collapsing the panel.
      await open(owner)
      await button(owner, '观测主机指纹').click()
      await text(owner, '待核验').waitFor()
      assert.equal(await button(owner, '只读连通测试').count(), 0)
      await button(owner, '核验主机指纹').click()
      await (await settledDialog(owner)).getByText(remote.first, { exact: false }).waitFor()
      await acknowledge(owner, '/ssh/review')
      await text(owner, '已信任').waitFor()
      assert.deepEqual(posts.splice(0), ['review', 'apply'])
      await button(owner, '观测主机指纹').click()
      await text(owner, '主机指纹变化，已阻断').waitFor()
      assert.equal(await button(owner, '只读连通测试').count(), 0)
      await button(owner, '核验主机指纹').click()
      const changed = await settledDialog(owner)
      for (const pin of [remote.first, remote.second]) await changed.getByText(pin, { exact: false }).waitFor()
      await noOverflow(owner)
      if (rootFile) {
        await field(changed, '动态码').waitFor()
        await field(changed, '当前登录密码').waitFor()
        await button(changed, '取消').click()
        await changed.waitFor({ state: 'hidden' })
        assert.deepEqual(posts, ['authenticator'])
      } else {
        await apply(owner, user.password)
        await text(owner, '已信任').waitFor()
        assert.deepEqual(posts, ['authenticator', 'proof', 'review', 'apply'])
      }
      const current = (await api(owner, url, 'ssh/detail', { id: node.id })).binding
      assert.equal(current.trusted.fingerprint, rootFile ? remote.first : remote.second)
      assert.deepEqual(errors, [])
      console.log(tag, 'SSH setup, replacement, scoped controls, first trust and changed pin passed')
    })
  }
  await checkSSHOnboarding(browser)
  await checkServerInfo(browser)
} finally {
  await browser.close()
}
