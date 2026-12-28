import assert from 'node:assert/strict'
import { launch } from './runtime.mjs'
import { assign, button, field, noOverflow, text } from './live.mjs'
import { withConnectedServer } from './connected-server.mjs'

const browser = await launch()
try {
  await withConnectedServer(browser, 'complete', async ({ admin, page, user, url, call, target }) => {
    const id = target.nodeId
    const metrics = url + '/console/servers?server=' + id + '&tab=metrics'
    const errors = []
    page.on('pageerror', err => errors.push(err.message))
    await assign(admin, url, user.id, '现场只读', ['nodes.read', 'ssh.collect', 'ssh.read', 'ssh.use', 'containers.read'])
    await page.goto(metrics)
    await button(page, '采集现场').click()
    const unitLink = page.getByRole('link', { name: 'watch.service', exact: true })
    await unitLink.waitFor()
    const system = new URL(await unitLink.getAttribute('href'), url)
    assert.equal(system.searchParams.get('unit'), 'watch.service')
    const real = (await call('ssh/metrics', { id })).inspections.incidents[0]
    assert.equal(real.docker, undefined)
    assert.equal(real.ports[0].port, 9000)
    assert.equal(await page.getByRole('button', { name: /Docker 端口/ }).count(), 0)

    // The local SSH fixture does not have a Docker socket. Simulate only
    // the separately authorized inventory. Host tests cover its grant checks.
    const container = 'a'.repeat(64)
    const mapping = { id: container, name: 'checkout', pids: [24], ports: [
      { protocol: 'tcp', private: 80, public: 8080, address: '::' }, { protocol: 'udp', private: 53 },
    ] }
    await page.route('**/api/v1/ssh/metrics', async route => {
      const response = await route.fetch()
      const json = await response.json()
      assert.equal(json.inspections.incidents[0].id, real.id)
      json.inspections.incidents[0].docker = { target, revision: 7, status: 'ready', observedAt: Date.now(), items: [mapping] }
      await route.fulfill({ json })
    })
    await page.reload()
    const label = 'checkout · ' + container.slice(0, 12)
    const link = page.getByRole('link', { name: label, exact: true })
    await link.waitFor()
    const exact = new URL(await link.getAttribute('href'), url)
    assert.equal(exact.searchParams.get('server'), id)
    assert.equal(exact.searchParams.get('container'), container)
    assert.equal(exact.searchParams.get('containerRevision'), '7')
    await button(page, '监听端口 · 1').click()
    await text(page, '127.0.0.1:9000').waitFor()
    await link.waitFor()
    assert.equal(await page.getByText(/主机 \[::\]:8080/).count(), 0)
    await button(page, 'Docker 端口 · 2').click()
    await page.getByText(/主机 \[::\]:8080/).waitFor()
    await page.getByText(/仅暴露，未发布/).waitFor()
    assert.equal(await text(page, '127.0.0.1:9000').count(), 0)
    await field(page, '筛选现场记录').fill('8080')
    assert.equal(await link.count(), 1)
    await noOverflow(page)

    let revision = 7
    let replaced = false
    const requests = []
    await page.route('**/api/v1/containers/**', async route => {
      const key = new URL(route.request().url()).pathname.split('/containers/')[1]
      requests.push(key)
      const input = route.request().postDataJSON()
      const target = { targetId: 'server.' + id, projectId: '', revision }
      if (key === 'server' && input.id === id) return route.fulfill({ json: {
        config: { serverId: id, enabled: true, revision }, ready: true, target, engine: 'demo', user: 'fixture', platform: 'linux/amd64',
      } })
      if (key === 'server/records') return route.fulfill({ json: { items: [] } })
      if (key === 'inventory' && input.targetId === target.targetId) return route.fulfill({ json: {
        host: { ...target, engine: 'demo', stage: 'test' }, volumes: [], images: [],
        containers: ['checkout', 'other'].map((name, i) => ({
          name, id: i ? 'b'.repeat(64) : replaced ? 'c'.repeat(64) : container, image: 'sha256:' + 'f'.repeat(64),
          ports: [], mounts: [], restartCount: 0, state: 'running', health: 'healthy', network: 'bridge',
        })),
      } })
      return route.fulfill({ status: 403, json: { code: 'permission_denied' } })
    })
    await page.goto(exact.href)
    await button(page, 'checkout').waitFor()
    assert.equal(await button(page, 'other').count(), 0)
    await noOverflow(page)
    replaced = true
    await page.reload()
    await text(page, '指定容器已不存在或当前不可见，请重新选择。').waitFor()
    assert.equal(await button(page, 'checkout').count(), 0)
    await button(page, '全部容器').click()
    await button(page, 'other').waitFor()
    revision++
    const reads = requests.filter(k => k === 'inventory').length
    await page.goto(exact.href)
    await button(page, '查看当前容器').waitFor()
    assert.equal(requests.filter(k => k === 'inventory').length, reads)
    await page.route('**/api/v1/ssh/services', route => route.fulfill({ json: {
      items: ['watch.service', 'unrelated.service'].map(unit => ({ unit, description: 'fixture', active: 'active', sub: 'running' })),
    } }))
    await page.goto(system.href)
    await text(page, 'watch.service').waitFor()
    assert.equal(await text(page, 'unrelated.service').count(), 0)
    assert.deepEqual(errors, [])
    console.log('Incident snapshots separate /proc sockets from Docker ports and pin exact authorized runtimes')
  }, ['projects', 'engine', 'delivery', 'containers'], { viewport: { width: 1440, height: 900 } })
} finally { await browser.close() }
