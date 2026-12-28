import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { launch, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, choose, enable, field, member, text } from './live.mjs'

// Only the in-browser Docker surface is simulated. The real local host owns
// the account, server catalogue, revisions, group and permissions. No engine
// or server is contacted. Unknown Docker requests fail closed.
export async function checkDockerFleet(browser) {
  await withHost('dist-containers', async (url, code) => {
    assert.equal(new URL(url).hostname, '127.0.0.1')
    const admin = await browser.newPage()
    const page = await browser.newPage()
    page.setDefaultTimeout(15000)
    const errors = []
    page.on('pageerror', e => errors.push(e.message))
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery', 'containers')
    const who = await member(admin, page, url, 'fleet-user', '跨机诊断')
    await assign(admin, url, who.id, '独立容器服务器', ['nodes.read', 'nodes.types', 'nodes.create', 'nodes.groups', 'nodes.manage',
      'ssh.read', 'containers.read', 'containers.image', 'containers.control'])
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
    const requests = []
    const collected = []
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
    const inventory = id => {
      const images = ['1', '2', '3', '4'].map((i, n) => ({
        id: digest(i), tags: ['web:' + i, ...(n === 3 ? ['web:latest'] : [])], protected: i === '3',
        platform: 'linux/amd64', digests: [], size: 4194304, createdAt: Date.now() - 86400000 * 60,
      }))
      const volumes = ['loose', 'attached', 'matrestra-internal', 'protected-data'].map(name =>
        ({ name, local: true, driver: 'local', protected: name === 'protected-data' }))
      return { host: host(id), images, volumes,
        containers: [{ name: id === a.id ? 'web-first' : 'web-second', id: digest('a').slice(7), image: digest('1'),
          state: 'running', health: id === a.id ? 'unhealthy' : 'healthy', network: 'bridge', ports: [], restartCount: 2,
          mounts: [{ type: 'volume', name: 'attached', destination: '/data', access: 'rw' }] }],
        report: { version: 'fixture', observedAt: Date.now(), networks: [], unavailable: [],
          images: images.map(x => ({ id: x.id, bytes: x.size, shared: 1048576, references: 0 })),
          volumes: volumes.map(v => ({ id: v.name, bytes: 100, references: 0 })) },
      }
    }
    let blocked = true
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
    await button(fleet, '异常容器 1').click()
    await text(fleet, '一号引擎 · web-first').waitFor()
    assert.equal(await text(fleet, '只读引擎 · web-second').count(), 0)
    await choose(page, '诊断范围', '镜像')
    await field(fleet, '查找 Docker 资源').fill('web:1')
    await text(fleet, '一号引擎 · 镜像 · web:1').waitFor()
    assert.equal(await text(fleet, '仍有引用').count(), 2)
    await field(fleet, '查找 Docker 资源').fill('web:2')
    await text(fleet, '无镜像管理权限').waitFor()
    await button(fleet, '可预检回收 2 项').click()
    await text(fleet, '一号引擎 · 镜像 · web:2').waitFor()
    await text(fleet, '一号引擎 · 卷 · loose').waitFor()
    assert.equal(await fleet.getByText(/matrestra-internal|protected-data|web:3|web:4/).count(), 0)
    assert.deepEqual(unexpected, [])
    assert.deepEqual(errors, [])
    await admin.close()
    await page.close()
    console.log('Docker fleet selection, permission failure, selective retry and cross-host diagnostics passed')
  }, run => run('setup-code'), 'containers')
}

if (import.meta.main) {
  const browser = await launch()
  try { await checkDockerFleet(browser) } finally { await browser.close() }
}
