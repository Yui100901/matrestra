import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { launch, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, check, choose, enable, field, member, text } from './live.mjs'

// Only the in-browser Docker surface is simulated. The real local host owns
// the account, server catalogue, revisions, group and permissions. No engine
// or server is contacted. Unknown Docker requests fail closed.
export async function checkDockerFleet(browser, tag = 'containers') {
  const logs = tag === 'complete'
  await withHost('dist-' + tag, async (url, code) => {
    assert.equal(new URL(url).hostname, '127.0.0.1')
    const admin = await browser.newPage()
    const page = await browser.newPage()
    page.setDefaultTimeout(15000)
    const errors = []
    page.on('pageerror', e => errors.push(e.message))
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery', 'containers')
    if (logs) await enable(admin, url, 'services', 'logs')
    const who = await member(admin, page, url, 'fleet-user', '跨机诊断')
    await assign(admin, url, who.id, '独立容器服务器', ['nodes.read', 'nodes.types', 'nodes.create', 'nodes.groups', 'nodes.manage',
      'ssh.read', 'containers.read', 'containers.image', 'containers.control', ...(logs ? ['logs.read'] : [])])
    async function create(name) {
      return api(page, url, 'nodes/servers/save', { requestId: randomUUID(),
        change: { action: 'create', id: '', revision: 0, name, typeId: 'builtin.server', version: 1, endpoints: [] },
        profile: { tags: [], description: '', revision: 0 } })
    }
    const a = await create('一号引擎')
    const b = await create('只读引擎')
    const c = await create('未接入引擎')
    const unused = await create('未选服务器')
    const group = { name: '集成分组', servers: true, members: [a, b, c].map(({ id, revision }) => ({ id, revision, sceneRole: '' })) }
    const { token } = await api(page, url, 'nodes/groups/review', { group })
    await api(page, url, 'nodes/groups/save', { group, token })
    const home = url + '/console/servers?server=' + a.id + '&tab=containers'
    await page.goto(home)
    await button(page, '跨服务器诊断').waitFor()
    const requests = [], follow = []
    page.on('request', r => {
      if (/\/logs\/(open|poll|apply|review)$/.test(r.url())) follow.push(new URL(r.url()).pathname)
    })
    const collected = [], checks = []
    const unexpected = []
    const digest = id => 'sha256:' + id.repeat(64)
    const connection = id => ({
      config: { serverId: id, revision: 1, enabled: id !== c.id },
      ready: id !== c.id, canImage: id === a.id, canControl: id === a.id,
      target: { targetId: 'server.' + id, revision: 1, projectId: '' },
      engine: 'docker-' + id, platform: 'linux/amd64', fingerprint: 'fixture-' + id,
    })
    const host = id => {
      const { engine, platform, fingerprint, target } = connection(id)
      return { ...target, engine, platform, fingerprint, stage: 'test', name: id === a.id ? a.name : b.name }
    }
    const createdAt = Date.now() - 86400000 * 60
    let claimed = false
    let swapped = false
    const plans = [], reviews = [], writes = [], history = []
    const operations = []
    const inventory = id => {
      const images = ['1', '2', '3', '4'].map((i, n) => ({
        id: digest(i), tags: ['web:' + i, ...(n === 3 ? ['web:latest'] : [])], protected: i === '3',
        platform: 'linux/amd64', digests: [], layers: [digest(i), ...(n < 2 ? [digest('f')] : [])], size: 4194304, createdAt,
      }))
      // Same architecture and tag, different config or repository digest.
      // Missing digests and other platforms must not become false positives.
      if (id === b.id) {
        images[0].id = digest('5')
        images[2].digests = ['web@' + digest('b')]
        images[3].platform = 'linux/arm64'
        images[3].id = digest('7')
      }
      images[1].digests = ['web@' + digest(id === a.id ? 'a' : 'b')]
      const volumes = ['loose', 'attached', 'matrestra-internal', 'protected-data', 'managed-app', 'unspecified', 'backup-only'].map(name =>
        ({ name, local: true, driver: 'local', protected: name === 'protected-data', managed: name === 'managed-app',
          references: name === 'backup-only' ? ['backup'] : [],
          identity: digest(swapped ? 'b' : 'a') }))
      return { host: host(id), images, volumes,
        containers: [{ name: id === a.id ? 'web-first' : 'web-second', id: digest('a').slice(7), image: images[0].id,
          state: 'running', health: id === a.id ? 'unhealthy' : 'healthy', network: 'bridge', ports: [], restartCount: id === a.id ? 3 : 2,
          mounts: [{ type: 'volume', name: 'attached', destination: '/data', access: 'rw' }] }],
        report: { version: 'fixture', observedAt: Date.now(), networks: [], unavailable: [],
          images: images.map(x => ({ id: x.id, bytes: x.size, shared: 1048576, references: 0 })),
          volumes: volumes.map(v => ({ id: v.name, bytes: 100, references: v.name === 'unspecified' ? -1 : claimed && v.name === 'loose' ? 1 : 0 })) },
      }
    }
    let blocked = true
    if (logs) await page.route('**/api/v1/logs', route => route.fulfill({ json: {
      items: [{ id: 'source', revision: 1, enabled: true, available: true, canFilter: true,
        kind: 'container', selector: digest('a').slice(7), target: 'server.' + a.id }],
    } }))
    await page.route('**/api/v1/containers/**', async route => {
      const path = new URL(route.request().url()).pathname.split('/containers/')[1]
      const input = route.request().postDataJSON()
      if (path === 'server') {
        requests.push(input.id)
        if (input.id === b.id && blocked) return route.fulfill({ status: 403, json: { error: 'denied' } })
        return route.fulfill({ json: connection(input.id) })
      }
      if (path === 'report') {
        const id = input.targetId.slice('server.'.length)
        collected.push(id)
        return route.fulfill({ json: inventory(id) })
      }
      if (logs && path === 'report/log-check') {
        checks.push(input)
        if (checks.length > 1) return route.fulfill({ status: 403, json: { code: 'forbidden' } })
        return route.fulfill({ json: { observedAt: Date.now(), lines: 20, matched: 3, warnings: 1, errors: 2, partial: true } })
      }
      if (path === 'preview' && input.target.targetId === 'server.' + a.id) {
        plans.push(input)
        const op = { id: randomUUID(), projectId: '', state: 'preview', revision: 1, batchId: 'SYNTHETICBATCH',
          applicant: who.id, host: host(a.id), name: input.name || 'web:2', image: input.image, kind: input.kind,
          configuration: input.volumeIdentity,
          createdAt: Date.now(), expiresAt: Date.now() + 600000, actions: ['execute'], reason: input.reason }
        operations.push(op)
        return route.fulfill({ json: op })
      }
      if (path === 'server/records') {
        history.push(input.serverId)
        const items = operations.filter(v => v.host.targetId === 'server.' + input.serverId && (!input.id || v.id === input.id))
        return route.fulfill({ json: { items, more: false, targets: [] } })
      }
      if (path === 'decision-preview') {
        const op = operations.find(v => v.id === input.id)
        return route.fulfill({ json: { requiresProof: op.kind === 'remove_volume', user: 'fixture' } })
      }
      if (path === 'review') {
        reviews.push(input.change.id)
        return route.fulfill({ json: { token: 'fixture-ticket' } })
      }
      if (path === 'apply' && input.token === 'fixture-ticket' && input.change.id === operations[0].id) {
        const op = operations[0]
        writes.push(op.id)
        Object.assign(op, { state: 'success', revision: 2, actions: [], finishedAt: Date.now() })
        return route.fulfill({ json: op })
      }
      unexpected.push(path)
      return route.fulfill({ status: 400, json: { error: 'invalid' } })
    })
    await button(page, '跨服务器诊断').click()
    const fleet = page.getByRole('dialog', { name: 'Docker 跨服务器诊断' })
    await choose(page, 'Docker 服务器分组', '集成分组 · 3 台', '集成分组')
    await button(fleet, '选用分组成员').click()
    assert.equal(requests.length, 0)
    await button(fleet, '开始诊断').click()
    await text(fleet, '已采集 1 / 3 台').waitFor()
    assert.deepEqual(collected, [a.id])
    assert.ok(!requests.includes(unused.id))
    await text(fleet, '尚未启用 Docker 接入。').waitFor()
    blocked = false
    await button(fleet, '重试失败的 2 台').click()
    await text(fleet, '已采集 2 / 3 台').waitFor()
    assert.deepEqual(collected, [a.id, b.id])
    await text(fleet, 'Engine 诊断 · 需检查 1 个容器').click()
    await text(fleet, '累计重启至少 3 次 1 个 · 上限 0').waitFor()
    await text(fleet, '健康检查失败 1 个 · 上限 0').waitFor()
    assert.equal(checks.length, 0)
    if (logs) {
      await button(fleet, '检查最近日志').click()
      await fleet.getByText('样本 20 行 · 错误 2 行 · 警告 1 行', { exact: false }).waitFor()
      assert.equal(checks[0].target.targetId, 'server.' + a.id)
      await button(fleet, '检查最近日志').click()
      await text(fleet, '无法核验日志，请检查来源和授权。').waitFor()
      assert.equal(await fleet.getByText('样本 20 行', { exact: false }).count(), 0)
    } else assert.equal(await button(fleet, '检查最近日志').count(), 0)
    const layers = text(fleet, '镜像层与共享关系 · 1 个共享层')
    await layers.first().click()
    assert.equal(await layers.count(), 2)
    await button(fleet, '同标签差异 2 处').click()
    await text(fleet, 'web:1 · linux/amd64').waitFor()
    await text(fleet, 'web:2 · linux/amd64').waitFor()
    await field(fleet, '查找 Docker 资源').fill('web-first')
    assert.equal(await text(fleet, 'web:2 · linux/amd64').count(), 0)
    const link = fleet.getByRole('link', { name: 'web-first 日志' })
    const href = logs ? await link.getAttribute('href') : undefined
    if (logs) {
      const to = new URL(href, url)
      assert.equal(to.pathname, '/console/logs')
      assert.equal(to.searchParams.get('server'), a.id)
      assert.equal(to.searchParams.get('container'), 'web-first')
    } else assert.equal(await link.count(), 0)
    await button(fleet, '异常容器 1').click()
    await text(fleet, '一号引擎 · web-first').waitFor()
    assert.equal(await text(fleet, '只读引擎 · web-second').count(), 0)
    await choose(page, '诊断范围', '镜像')
    await field(fleet, '查找 Docker 资源').fill('web:1')
    await text(fleet, '一号引擎 · 镜像 · web:1').waitFor()
    assert.equal(await text(fleet, '仍有引用').count(), 2)
    await field(fleet, '查找 Docker 资源').fill('web:2')
    await text(fleet, '无镜像管理权限').waitFor()
    await choose(page, '诊断范围', '卷')
    await field(fleet, '查找 Docker 资源').fill('backup-only')
    await text(fleet, '应用备份占用').first().waitFor()
    assert.equal(await text(fleet, '应用备份占用').count(), 2)
    await button(fleet, '可预检回收 2 项').click()
    await text(fleet, '一号引擎 · 镜像 · web:2').waitFor()
    await text(fleet, '一号引擎 · 卷 · loose').waitFor()
    assert.equal(await fleet.getByText(/matrestra-internal|protected-data|managed-app|unspecified|backup-only|web:3|web:4/).count(), 0)
    await button(fleet, '闲置资源回收').click()
    assert.equal(await fleet.getByRole('checkbox').count(), 2)
    await choose(page, '镜像保留期', '保留最近 90 天和时间未知的镜像')
    assert.equal(await fleet.getByRole('checkbox').count(), 1)
    await choose(page, '镜像保留期', '保留最近 30 天和时间未知的镜像')
    await check(fleet, '一号引擎 · 镜像 · web:2').check()
    await check(fleet, '一号引擎 · 卷 · loose').check()
    claimed = true
    await button(fleet, '预检所选资源').click()
    await text(fleet, '已有记录 1 项 · 预检失败 1 项').waitFor()
    await text(fleet, '仍有引用').waitFor()
    assert.deepEqual(plans.map(v => v.kind), ['remove'])
    assert.equal(plans[0].image, digest('2'))
    claimed = false
    swapped = true
    await button(fleet, '重新预检失败项').click()
    await text(fleet, '资源标识或标签已变化，请重新诊断。').waitFor()
    assert.equal(plans.length, 1)
    swapped = false
    await button(fleet, '重新预检失败项').click()
    await text(fleet, '已有记录 2 项 · 预检失败 0 项').waitFor()
    assert.deepEqual(plans.map(v => v.kind), ['remove', 'remove_volume'])
    assert.ok(plans[0].batchId && plans[0].batchId === plans[1].batchId)
    assert.equal(plans[1].name, 'loose')
    assert.equal(plans[1].volumeIdentity, digest('a'))
    assert.deepEqual(writes, [])
    await button(fleet, '核对操作').last().click()
    await button(fleet, '删除空闲卷').click()
    const proof = page.getByRole('dialog', { name: '删除空闲卷', exact: true })
    await field(proof, '当前登录密码').waitFor()
    await button(proof, '取消').click()
    await proof.waitFor({ state: 'hidden' })
    await button(fleet, '返回批次').click()
    await button(fleet, '核对操作').first().click()
    await button(fleet, '删除镜像').click()
    assert.deepEqual(writes, [])
    await button(page.getByRole('dialog', { name: '删除镜像', exact: true }), '确认执行').click()
    await text(fleet, '核验通过').waitFor()
    assert.deepEqual(writes, [operations[0].id])
    assert.deepEqual(reviews, [operations[0].id])
    await button(fleet, '返回批次').click()
    await text(fleet, '核验通过').waitFor()
    await button(fleet, '查询回收记录').click()
    await text(fleet, '核验通过').waitFor()
    await field(fleet, '筛选回收记录').fill('loose')
    assert.equal(await button(fleet, '核对操作').count(), 1)
    assert.deepEqual([...new Set(history)].sort(), [a.id, b.id, c.id].sort())
    assert.equal(plans.length, 2)
    assert.equal(writes.length, 1)
    if (logs) {
      // Use the real source catalogue again when following the normal link.
      await page.unroute('**/api/v1/logs')
      await page.goto(new URL(href, url).href)
      await page.getByText('容器日志 · web-first', { exact: false }).first().waitFor()
    }
    assert.deepEqual(follow, [])
    assert.deepEqual(unexpected, [])
    assert.deepEqual(errors, [])
    await admin.close()
    await page.close()
    console.log(tag, 'Docker fleet diagnostics, tag differences, log links, scoped cleanup and history passed')
  }, run => run('setup-code'), tag)
}

if (import.meta.main) {
  const browser = await launch()
  try { await checkDockerFleet(browser, process.argv[2] === 'complete' ? 'complete' : 'containers') } finally { await browser.close() }
}
