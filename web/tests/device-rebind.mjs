import assert from 'node:assert/strict'
import { withHost } from './runtime.mjs'
import { api, assign, bootstrap, enable, member, noOverflow, secret, text } from './live.mjs'
import { connectSensor, registrarPoints, sensor, sensorModules, sensorSchema } from './sensor-fixture.mjs'

// Keep both generations of the client alive. A new observation from the old
// client must be rejected even if its sample time and sequence are newer.
export async function deviceRebind(browser, tag) {
  await withHost('dist-' + tag, async (url, code, runtime) => {
    const admin = await browser.newPage()
    const editor = await browser.newPage({ viewport: { width: 320, height: 840 } })
    const viewer = await browser.newPage()
    const west = await browser.newPage()
    await bootstrap(admin, url, code)
    await enable(admin, url, ...sensorModules)
    const actor = await member(admin, editor, url, 'registrar', '接入维护')
    await assign(admin, url, actor.id, '登记与观测', [...registrarPoints, 'identity.rotate', 'identity.revoke',
      'telemetry.read', 'telemetry.history', 'telemetry.desire'])
    const call = (path, data, status) => api(editor, url, path, data, status)
    const type = await call('nodes/types/publish', { definition: { name: '测试灯具', kind: 'device', schema: sensorSchema } })
    const first = await sensor(editor, actor.password, runtime, url, type, '入口灯')
    const other = await sensor(editor, actor.password, runtime, url, type, '出口灯')
    const { node } = first
    const { id } = node
    const key = 'brightness'
    const reader = await member(admin, viewer, url, 'limited', '入口读数')
    const scope = { project: 'inventory', environment: 'device', node: id, object: id }
    const readGrant = await assign(admin, url, reader.id, '仅查看入口灯', ['telemetry.read'], scope)
    const values = { nodeId: id, key }
    const history = (page, status) => api(page, url, 'telemetry/history', values, status)
    const properties = page => api(page, url, 'telemetry/read', { id })
    const device = async () => (await call('devices')).find(v => v.node.id === id)
    const sources = [node, other.node].map(n => ({ nodeId: n.id, revision: n.revision, key }))
    const compare = { sources, minutes: 15 }
    const link = url + '/console/telemetry?node=' + id
    const card = editor.getByRole('article', { name: key })
    const verify = async (generation, past) => {
      const [view, { items: [overview] }, result] = await Promise.all([
        properties(viewer), call('devices/overview', { nodeId: id }), call('telemetry/compare', compare),
      ])
      const { actual, desired } = view.properties.find(p => p.field.key === key)
      assert.equal(!!view.waitingForReport, !generation)
      const [line, otherLine] = result.series
      assert.equal(desired.valueJson, '43')
      assert.equal(desired.confirmed, !!generation)
      assert.equal(actual?.generation, generation)
      assert.equal(line.current?.id, actual?.id)
      assert.equal(overview.freshness, generation ? 'fresh' : 'waiting')
      assert.equal(overview.lastReportedAt, actual?.receivedAt ?? 0)
      assert.equal(result.count, generation ? 2 : 1)
      assert.equal(result.difference, generation ? '25' : '')
      assert.equal(line.excluded, generation ? '' : 'history')
      assert.deepEqual(line.samples.map(v => v.generation), past)
      assert.equal(otherLine.current.valueJson, '18')
      assert.equal(otherLine.samples.length, 1)
    }
    const reject = client => client.call('property', {
      id: secret(), key, value: 88, sequence: 100, quality: 'good', sampledAt: Date.now() - 100,
    }, 'authentication_denied', client === first)

    await call('telemetry/desire', { ...values, nodeRevision: node.revision, revision: 0, valueJson: '43' })
    await first.report(key, 43)
    await other.report(key, 18)
    const a = first.generation()
    await verify(a, [a])
    await history(viewer, 403)
    const historyGrant = await assign(admin, url, reader.id, '入口灯历史', ['telemetry.read', 'telemetry.history'], scope)
    const [original] = (await history(viewer)).items
    await api(viewer, url, 'telemetry/history', { nodeId: other.node.id, key }, 403)
    await api(viewer, url, 'telemetry/compare', compare, 403)
    await first.reconnect()
    const b = first.generation()
    assert.ok(b > a)
    await verify(undefined, [a])
    await first.report(key, 43)
    await verify(b, [b, a])
    const current = await device()
    const next = await connectSensor(editor, actor.password, runtime, url, node, current.revision)
    const c = next.generation()
    assert.ok(c > b)
    await reject(first)
    await verify(undefined, [b, a])
    await editor.goto(link)
    await text(card, '暂无回报').waitFor()
    await text(card, '状态待确认').waitFor()
    await noOverflow(editor)
    await next.report(key, 43)
    await verify(c, [c, b, a])
    await editor.reload()
    await text(card, '可信回报').waitFor()
    await text(card, '回报已确认').waitFor()
    const change = { action: 'revoke', nodeId: id, nodeRevision: node.revision, revision: (await device()).revision }
    const { token } = await call('devices/review', { change })
    await call('devices/apply', { change, token })
    await reject(next)
    await verify(undefined, [c, b, a])
    const { items } = await history(viewer)
    assert.deepEqual(items.map(v => v.generation), [c, b, a])
    assert.deepEqual(items[2], original)
    assert.ok(items.every(v => v.valueJson === '43'))
    const revoke = grant => api(admin, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision })
    await revoke(historyGrant)
    await history(viewer, 403)
    const limited = await properties(viewer)
    assert.equal(limited.waitingForReport, true)
    assert.ok(limited.properties.every(p => !p.actual))
    await revoke(readGrant)
    await api(viewer, url, 'telemetry/read', { id }, 403)
    const space = await api(admin, url, 'spaces', { slug: 'west', name: '另一区域' })
    await api(admin, url, 'me/switch', { id: space.id })
    const foreign = await member(admin, west, url, 'foreign', '另一区域查看员', 'west')
    await assign(admin, url, foreign.id, '本区全部读数', ['telemetry.read', 'telemetry.history'])
    await history(west, 403)
    await api(west, url, 'telemetry/read', { id }, 403)
    await api(west, url, 'telemetry/compare', compare, 403)
    await Promise.all([admin.close(), editor.close(), viewer.close(), west.close()])
    console.log(tag, 'current readings and comparison after reconnect, rotation, revocation and scoped history passed')
  }, run => run('setup-code'), tag, { devices: true })
}
