import assert from 'node:assert/strict'
import { withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, enable, member, noOverflow, settledDialog, text } from './live.mjs'
import { eventually, registrarPoints, sensor, sensorModules, sensorSchema } from './sensor-fixture.mjs'

// A private installation for the entire stop/start cycle. The window owner
// cannot subscribe, and the subscriber cannot change the alarm policy.
export async function alertResume(browser, tag) {
  await withHost('dist-' + tag, async (url, code, runtime) => {
    const admin = await browser.newPage()
    const author = await browser.newPage()
    const reader = await browser.newPage({ viewport: { width: 320, height: 840 } })
    const root = await bootstrap(admin, url, code)
    await enable(admin, url, ...sensorModules)
    const writer = await member(admin, author, url, 'alarms', '窗口维护员')
    const owner = await member(admin, reader, url, 'subscriber', '订阅人')
    await assign(admin, url, writer.id, '设置告警', [...registrarPoints, 'telemetry.read', 'telemetry.history', 'events.read', 'events.manage'])
    const grant = await assign(admin, url, owner.id, '仅订阅', ['telemetry.read', 'events.read', 'events.subscribe', 'notices.read'])
    const type = await api(author, url, 'nodes/types/publish', {
      definition: { kind: 'device', name: '回归灯具', schema: sensorSchema },
    })
    const lamp = await sensor(author, writer.password, runtime, url, type, '独立测试灯')
    const nodeId = lamp.node.id
    const field = 'property.brightness'
    const scope = { nodeId, nodeRevision: lamp.node.revision }
    const windows = async () => (await api(author, url, 'events/board', { id: nodeId })).windows
    const board = async () => (await windows()).find(v => v.policy.key === 'brightness')
    const subscription = () => api(reader, url, 'events/subscriptions', {})
    const all = async () => (await api(author, url, 'events/feed', { nodeId, field })).items
    const mine = async () => (await api(reader, url, 'events/feed', { all: true, mine: true })).items
    const pending = async actor => {
      const page = await api(actor, url, 'events/recovery', { offset: 0 })
      assert.equal(page.more, false)
      return page.items
    }
    const preview = async () => {
      const plan = await api(admin, url, 'modules/events/preview', { enable: false })
      // A module administrator without business grants must not learn counts.
      assert.deepEqual(plan.configurations, [{ code: 'event_windows' }, { code: 'event_subscriptions' }])
      assert.equal(JSON.stringify(plan).includes(owner.id), false)
      assert.equal(JSON.stringify(plan).includes(nodeId), false)
      return plan
    }
    const rejectStale = async plan => {
      assert.ok(plan.token && !plan.outstanding && !plan.waiting)
      await api(admin, url, 'modules/apply', { token: plan.token }, 409)
    }
    const policy = { ...scope, key: 'brightness', enabled: true, seconds: 1, above: 90, below: 70, revision: 0 }
    await api(author, url, 'events/window', { ...policy, above: 100 }, 400)
    await api(author, url, 'events/window', { ...policy, below: 0 }, 400)
    const other = await api(author, url, 'events/window', { ...policy, key: 'temperature' })
    const removed = await api(reader, url, 'events/follow', { ...scope, field: 'property.temperature', enabled: true, revision: 0 })

    // Keep exactly one active policy and one subscription at each apply.
    // Changing either target or just the threshold must invalidate the plan.
    const oldWindow = await preview()
    const manual = await api(author, url, 'events/window', { ...other.policy, enabled: false })
    const lowerThreshold = await api(author, url, 'events/window', { ...policy, above: 89 })
    await rejectStale(oldWindow)
    const oldThreshold = await preview()
    const { policy: original } = await api(author, url, 'events/window', { ...lowerThreshold.policy, above: 90 })
    await rejectStale(oldThreshold)
    const oldFollow = await preview()
    await api(reader, url, 'events/follow', { ...removed, enabled: false })
    const before = await api(reader, url, 'events/follow', { ...scope, field, enabled: true, revision: 0 })
    await rejectStale(oldFollow)
    assert.deepEqual((await board()).policy, original)
    assert.equal((await subscription()).active, 1)

    // Equality does not trigger the alarm. A later high sample does.
    await lamp.report('brightness', 90)
    assert.equal((await board()).state, 'normal')
    await lamp.report('brightness', 95)
    const [first] = await eventually(mine, list => list.length === 1, 'first alarm should be delivered')
    assert.equal(first.kind, 'sustained')
    const stop = await eventually(preview, p => p.token && !p.waiting && !p.outstanding, 'no pending work before stop')
    await api(admin, url, 'modules/apply', { token: stop.token })
    await api(reader, url, 'events/subscriptions', {}, 403)
    await lamp.report('brightness', 97)
    await runtime.restart()
    await api(admin, url, 'login', root)
    await enable(admin, url, 'events')
    await lamp.reconnect()
    const paused = await board()
    assert.equal(paused.policy.enabled, false)
    assert.equal(paused.policy.revision, original.revision + 1)
    assert.equal(paused.nextAt, 0)
    assert.deepEqual((await windows()).find(v => v.policy.key === 'temperature'), manual)
    const links = await subscription()
    assert.equal(links.pending, 1)
    assert.equal(links.active, 0)
    assert.equal(links.items[0].state, 'paused')
    assert.equal(links.items[0].follow.field, field)
    const target = { name: lamp.node.name, currentRevision: lamp.node.revision }
    const personal = [{ ...target, follow: links.items[0].follow }]
    assert.deepEqual(await pending(author), [{ ...target, window: paused.policy }])
    assert.deepEqual(await pending(reader), personal)
    assert.deepEqual(await mine(), [first])
    assert.equal(first.valueJson, '', 'the personal feed omits raw readings')
    assert.deepEqual(await all(), [{ ...first, valueJson: '95' }])
    const history = await api(author, url, 'telemetry/history', { nodeId, key: 'brightness' })
    assert.equal(history.items.length, 3)
    await api(author, url, 'events/window', original, 409)
    await api(reader, url, 'events/follow', before, 409)
    await api(reader, url, 'events/window', { ...paused.policy, enabled: true }, 403)
    await api(author, url, 'events/follow', { ...links.items[0].follow, enabled: true }, 403)
    const resumed = await api(author, url, 'events/window', { ...paused.policy, enabled: true })
    assert.equal(resumed.state, 'waiting')
    assert.deepEqual(await pending(author), [])
    assert.deepEqual(await pending(reader), personal)
    assert.equal((await subscription()).active, 0)
    await lamp.report('brightness', 98)
    const [skipped] = await eventually(all, list => list.length === 2, 'window alone should record the next alarm')
    assert.equal(skipped.kind, 'sustained')
    assert.deepEqual(await mine(), [first])
    await reader.goto(url + '/console/inbox')
    await text(reader, '1 项待确认').waitFor()
    await button(reader, '核对恢复').click()
    const dialog = await settledDialog(reader)
    await text(dialog, '属性 · 亮度 · brightness').waitFor()
    await noOverflow(reader)
    await button(dialog, '恢复本人订阅').click()
    await text(reader, '1 项有效订阅').waitFor()
    assert.deepEqual(await pending(reader), [])
    assert.deepEqual(await mine(), [first])
    await lamp.report('brightness', 70)
    assert.equal((await board()).active, true)
    await lamp.report('brightness', 68)
    const [recovery] = await eventually(mine, list => list.length === 2, 'new recovery event should be delivered')
    assert.equal(recovery.kind, 'recovery')
    assert.equal(recovery.cycle, skipped.cycle)
    await lamp.report('brightness', 99)
    const [last] = await eventually(mine, list => list.length === 3, 'new alarm should be delivered')
    assert.equal(last.kind, 'sustained')
    assert.deepEqual((await all()).map(e => e.id), [last.id, recovery.id, skipped.id, first.id])
    assert.deepEqual((await mine()).map(e => e.id), [last.id, recovery.id, first.id])
    assert.deepEqual((await windows()).find(v => v.policy.key === 'temperature'), manual)
    await api(admin, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision })
    await api(reader, url, 'events/subscriptions', {}, 403)
    await api(reader, url, 'events/feed', { all: true, mine: true }, 403)
    await Promise.all([admin.close(), author.close(), reader.close()])
    console.log(tag, 'stale stop plans, restart, independent recovery from policy and inbox, no backfill, revocation passed')
  }, run => run('setup-code'), tag, { devices: true })
}
