import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { launch, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, enable, field, member, settledDialog, text, verify } from './live.mjs'

// Real local accounts and server entry, synthetic Docker replies only.
const browser = await launch()
try {
  await withHost('dist-containers', async (url, code) => {
    assert.equal(new URL(url).hostname, '127.0.0.1')
    const viewport = { width: 1366, height: 900 }
    const admin = await browser.newPage({ viewport })
    const page = await browser.newPage({ viewport })
    page.setDefaultTimeout(15000)
    const errors = [], unexpected = [], applied = [], previews = []
    page.on('pageerror', err => errors.push(err.message))
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery', 'containers')
    const operator = await member(admin, page, url, 'independent', '独立实例维护')
    await assign(admin, url, operator.id, '服务器维护', ['nodes.read', 'nodes.types', 'nodes.create', 'nodes.manage',
      'ssh.read', 'containers.read', 'containers.control', 'containers.image'])
    const { id } = await api(page, url, 'nodes/servers/save', { requestId: randomUUID(),
      change: { action: 'create', id: '', revision: 0, name: '独立容器测试', typeId: 'builtin.server', version: 1, endpoints: [] },
      profile: { tags: [], description: '', revision: 0 } })
    const target = { projectId: '', targetId: 'server.' + id, revision: 3 }
    const host = { ...target, name: '本机夹具', engine: 'isolated', stage: 'test', policyRevision: 2, credentialVersion: 1,
      registry: '', registryVersion: 0, platform: 'linux/amd64', fingerprint: 'pin' }
    const connection = { config: { serverId: id, revision: 3, enabled: true, control: true, images: true, projectId: '' },
      ready: true, canControl: true, canImage: true, engine: host.engine, user: 'ci', platform: host.platform, target }
    const item = { standalone: true, id: 'a'.repeat(64), name: 'original', image: 'sha256:' + 'e'.repeat(64),
      state: 'running', health: '', restartCount: 0, exitCode: 0, startedAt: 1, finishedAt: 0, ports: [], mounts: [], environment: 0, arguments: 1 }
    const shared = { type: 'volume', name: 'shared-store', destination: '/data', access: 'ro' }
    item.mounts = [shared, { ...shared, destination: '/cache', access: 'rw' }]
    const stopped = { ...item, id: 'b'.repeat(64), name: 'stopped', state: 'exited',
      mounts: [shared, { ...shared, destination: '/mirror' }, { type: 'bind', destination: '/etc/sample', access: 'ro' }] }
    const protectedItem = { ...stopped, id: 'c'.repeat(64), name: 'managed', standalone: undefined, mounts: [shared] }
    let current, mode = 'ok'
    await page.route(/\/api\/v1\/containers(?:\/.*)?$/, async route => {
      const path = new URL(route.request().url()).pathname.slice('/api/v1/containers'.length)
      const request = route.request().postDataJSON()
      const send = json => route.fulfill({ json })
      if (path === '/server') return send(connection)
      if (path === '/inventory') return send({ host, containers: [item, stopped, protectedItem], images: [], volumes: [] })
      if (path === '/server/records') return send({ items: request.id && current ? [current] : [], more: false })
      if (path === '/preview') {
        previews.push(request)
        if (mode === 'denied') return route.fulfill({ status: 403, json: {} })
        const before = request.kind === 'rename' ? item : stopped
        current = { projectId: '', id: randomUUID(), revision: 1, kind: request.kind, name: request.name || before.name,
          originName: before.name, host, containerId: before.id, image: before.image, beforeState: before.state, state: 'preview',
          reason: request.reason, createdAt: Date.now(), expiresAt: Date.now() + 90000, applicant: 'operator', actions: ['execute'], mounts: [] }
        return send(mode === 'stale' ? { ...current, originName: 'changed' } : current)
      }
      if (path === '/decision-preview') return send({ requiresProof: true, user: 'ci' })
      if (path === '/review') return send({ token: 'mock-ticket', expiresAt: Date.now() + 45000 })
      if (path === '/apply' && request.token === 'mock-ticket' && request.change.id === current?.id && request.change.action === 'execute') {
        applied.push(current.kind)
        current = { ...current, state: 'success', revision: 2, actions: [], afterState: current.kind === 'rename' ? 'running' : 'removed' }
        return send(current)
      }
      unexpected.push(path)
      return route.fulfill({ status: 404 })
    })
    const address = url + '/console/servers?server=' + id + '&tab=containers'
    await page.goto(address)
    await text(page, '不允许改名或删除').waitFor()
    assert.equal(await button(page, '更多操作 · managed').count(), 0)
    const menu = name => page.getByRole('menuitem', { name, exact: true })
    const open = async (name, label) => {
      await button(page, '更多操作 · ' + name).click()
      if (name === 'original') assert.ok(await menu('删除已停止容器').isDisabled())
      await menu(label).click()
      return settledDialog(page)
    }
    const run = async (name, label, count) => {
      const dialog = await open(name, label)
      if (name === 'original') {
        const input = field(dialog, '新容器名')
        for (const invalid of ['original', '../x', 'matrestra-next-owner']) {
          await input.fill(invalid)
          assert.ok(await button(dialog, '预览操作').isDisabled())
        }
        await input.fill('renamed')
      } else {
        await dialog.getByText(/可写层将永久丢失/).waitFor()
        const mounts = dialog.getByRole('region', { name: '挂载与外部依赖' })
        await text(mounts, '当前清单 · 1 个命名卷').waitFor()
        await text(mounts, '另有 2 个容器挂载，已知可写 1 个').waitFor()
        await mounts.getByText(/另有 1 处挂载无法按卷名核对/).waitFor()
        assert.equal(await text(mounts, 'shared-store').count(), 1)
      }
      await button(dialog, '预览操作').click()
      await dialog.waitFor({ state: 'hidden' })
      const confirm = await settledDialog(page)
      if (name === 'original') await text(confirm, '原名 original → 新名 renamed').waitFor()
      assert.equal(applied.length, count)
      await verify(page, operator.password)
      assert.equal(applied.length, count)
      await button(confirm, '确认执行').click()
      await confirm.waitFor({ state: 'hidden' })
      await text(page, '核验通过').waitFor()
      if (name === 'stopped') await page.getByText(/核验结果 已删除/).waitFor()
      assert.equal(applied.length, count + 1)
      await button(page, '返回服务器清单').click()
    }
    await run('original', '重命名容器', 0)
    await field(page, '查找容器').fill('stopped')
    assert.equal(await button(page, '更多操作 · original').count(), 0)
    await run('stopped', '删除已停止容器', 1)
    assert.deepEqual(applied, ['rename', 'remove_container'])
    for (const failure of ['stale', 'denied']) {
      mode = failure
      const dialog = await open('original', '重命名容器')
      await field(dialog, '新容器名').fill('renamed')
      await button(dialog, '预览操作').click()
      await dialog.getByText(/无法核对独立容器/).waitFor()
      await button(dialog, '取消').click()
      await dialog.waitFor({ state: 'hidden' })
    }
    assert.equal(applied.length, 2)
    assert.equal(previews.length, 4)
    for (const request of previews) {
      assert.deepEqual(request.target, target)
      assert.equal(request.containerId, request.kind === 'rename' ? item.id : stopped.id)
      assert.equal(request.name, request.kind === 'rename' ? 'renamed' : '')
    }
    connection.canImage = false
    await page.reload()
    await button(page, '重启').waitFor()
    assert.equal(await button(page, '更多操作 · stopped').count(), 0)
    assert.deepEqual(unexpected, [])
    assert.deepEqual(errors, [])
    await page.close()
    await admin.close()
  }, run => run('setup-code'), 'containers')
  console.log('Standalone container rename and stopped removal review, receipts and stale guards passed')
} finally {
  await browser.close()
}
