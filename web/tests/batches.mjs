import assert from 'node:assert/strict'
import { launch, recordBuild, withHost } from './runtime.mjs'
import { api, apply, assign, bootstrap, button, choose, enable, field, member, noOverflow, text } from './live.mjs'
import { checkDeviceModules, checkPreflight, deviceAssembly, eventually, registrarPoints, sensor, sensorModules, sensorSchema } from './sensor-fixture.mjs'

const tag = deviceAssembly('iot')
const browser = await launch()
try {
  await withHost('dist-' + tag, async (url, code, runtime) => {
    recordBuild(tag, runtime)
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: { width: 320, height: 850 } })
    const reader = await browser.newPage()
    const errors = []
    for (const p of [page, reader]) {
      p.on('pageerror', err => errors.push(err.name))
      p.setDefaultTimeout(15000)
    }
    await bootstrap(admin, url, code)
    await enable(admin, url, ...sensorModules, 'actions', 'batches')
    await checkDeviceModules(admin, url, tag, 'actions', 'batches')
    if (tag === 'complete') await enable(admin, url, 'engine')
    const actor = await member(admin, page, url, 'runner', '值班员')
    const viewer = await member(admin, reader, url, 'viewer', '只读员')
    await assign(admin, url, actor.id, '群控审计', ['platform.audit'])
    await assign(admin, url, actor.id, '群控值班', [...registrarPoints, 'nodes.manage', 'nodes.groups',
      'actions.read', 'actions.run', 'batches.read', 'batches.run', ...(tag === 'complete' ? ['engine.read'] : [])])
    await assign(admin, url, viewer.id, '群控记录', ['nodes.read', 'batches.read', 'actions.read'])
    const request = (name, data, status) => api(page, url, name, data, status)
    const schema = { ...sensorSchema, actions: [
      { key: 'dim', risk: 'normal', retrySafe: true, access: 'free', confirm: 'brightness', outputs: [],
        inputs: [{ key: 'brightness', required: true, type: 'integer', minimum: 0, maximum: 100, unit: '%' }] },
    ] }
    const type = await request('nodes/types/publish', { definition: { name: '灯组终端', kind: 'device', schema } })
    const lamps = new Map()
    for (const label of ['前排灯', '后排灯']) {
      const dev = await sensor(page, actor.password, runtime, url, type, label)
      lamps.set(dev.node.id, dev)
    }
    const offline = await request('nodes/save', { change: {
      action: 'create', name: '离线灯', typeId: type.id, version: 1, endpoints: [],
    } })
    const group = { name: '演示厅', members: [...lamps.keys(), offline.id].map(id => ({ id, revision: 1, sceneRole: '照明' })) }
    const { token } = await request('nodes/groups/review', { group, proof: { password: actor.password } })
    await request('nodes/groups/save', { group, token })
    await page.goto(url + '/console/batches')
    await button(page, '冻结当前成员').click()
    for (const value of ['0', '100']) {
      await field(page, 'brightness').fill(value)
      assert.ok(await button(page, '预检群组动作').isEnabled())
    }
    await field(page, 'brightness').fill('101')
    await text(page, '亮度不能超过 100%').first().waitFor()
    assert.ok(await button(page, '预检群组动作').isDisabled())
    await field(page, 'brightness').fill('55')
    await checkPreflight(page, '预检群组动作', group.name + ' · 3 台')
    const advanced = () => page.locator('summary').filter({ hasText: '分批设置' }).press('Enter')
    await advanced()
    await field(page, '每批台数').fill('1')
    await field(page, '单台超时秒数').fill('90')
    await button(page, '预检群组动作').press('Enter')
    await text(page, '设备离线').waitFor()
    await text(page, '亮度 55%').waitFor()
    const commit = () => button(page, '复核并下发')
    assert.ok(await commit().isDisabled())
    const exclude = page.getByRole('checkbox', { name: /我已核对并同意排除/ })
    assert.ok((await exclude.locator('..').locator('..').innerText()).includes(offline.id))
    await exclude.check()
    await noOverflow(page)
    await commit().click()
    await noOverflow(page)
    await apply(page, actor.password)
    await text(page, '等待投递').waitFor()
    const history = () => request('batches/list', {})
    const first = (await history()).items[0]
    const read = () => request('batches/get', { id: first.id })
    const admitted = await read()
    const [a, b] = admitted.items.filter(row => row.wave)
    assert.deepEqual([a.wave, b.wave, a.state, b.state], [1, 2, 'queued', 'waiting'])
    const pull = v => lamps.get(v.nodeId).call('action', { mode: 'pull' })
    const finish = ({ operationId, target, generation, attempt }, outcome) => lamps.get(target).call('action', {
      mode: 'result', result: { operationId, target, generation, attempt, outcome, ...(outcome === 'succeeded' ? { outputs: {} } : {}) },
    })
    // Both restarts reuse the exact database, bind addresses and device session.
    await runtime.crash()
    assert.deepEqual(await pull(b), {})
    const { command } = await pull(a)
    assert.equal(command.operationId, a.operationId)
    assert.equal(command.inputs.brightness, 55)
    await runtime.crash()
    assert.deepEqual(await pull(a), {})
    await finish(command, 'failed')
    await finish(command, 'failed')
    const paused = await eventually(read, v => v.summary.state === 'paused', 'failure threshold')
    assert.equal(paused.summary.reason, 'threshold')
    assert.deepEqual(await pull(b), {})
    // A lost /me/events connection invalidates the current console view.
    // A failing second source must not hide or advance the paused batch.
    if (tag === 'complete') await page.route('**/engine/tasks', r =>
      r.fulfill({ status: 503, json: { code: 'unavailable', requestId: 'task-source' } }))
    await page.goto(url + '/console/home')
    await text(page.locator('main'), '任务中心').click()
    if (tag === 'complete') {
      await page.getByText(/执行图.*task-source/).waitFor()
      await page.unroute('**/engine/tasks')
      await button(page, '重试读取').click()
      await button(page, '重试读取').waitFor({ state: 'hidden' })
    } else await text(page, '执行图 · 未安装').waitFor()
    await choose(page, '任务状态', '待处理')
    await text(page, paused.summary.id).waitFor()
    await noOverflow(page)
    assert.equal(await button(page, '继续下一批').count(), 0)
    await page.getByRole('link', { name: '查看原任务' }).click()
    assert.equal(new URL(page.url()).searchParams.get('batch'), paused.summary.id)
    const progress = async status => {
      await text(page, status).waitFor()
      await page.locator('main .ant-select').filter({ hasText: ' · ' + status }).waitFor()
    }
    await progress('已暂停 · 已达失败阈值')
    await page.getByRole('link', { name: '查看相关审计' }).click()
    await page.getByRole('article', { name: 'batches.accept' }).waitFor()
    const trace = await request('iam/audit/search', { field: 'cause', query: first.id })
    assert.equal(trace.items[0].action, 'batches.accept')
    assert.ok(trace.items.every(v => v.cause === first.id) && trace.items.some(v => v.action.includes('pause')))
    assert.equal(await page.getByRole('article').count(), trace.items.length)
    await button(page, '清除筛选').click()
    await field(page, '查找记录').fill('群控')
    await text(page, '包含群控事件 · batches').waitFor()
    await page.getByRole('article', { name: 'batches.accept' }).waitFor()
    assert.equal(await page.getByRole('article', { name: 'identity.exchange' }).count(), 0)
    await button(page, '返回群组控制').click()
    await progress('已暂停 · 已达失败阈值')
    await button(page, '查询群控进度').click()
    await button(page, '继续下一批').click()
    await progress('执行中')
    const next = (await pull(b)).command
    assert.equal(next.operationId, b.operationId)
    await finish(next, 'succeeded')
    const continued = await request('iam/audit/search', { field: 'action', query: '群控继续' })
    assert.ok(continued.items.some(v => v.action === 'batches.continue' && v.cause === first.id))
    await lamps.get(b.nodeId).report('brightness', 55)
    const result = await eventually(read, v => v.summary.state === 'finished', 'settlement')
    assert.deepEqual(result.summary.counts, { total: 3, waiting: 0, inFlight: 0, succeeded: 1, failed: 1, skipped: 1, unknown: 0, retryable: 1 })
    await button(page, '查询群控进度').click()
    await text(page, '回报已确认').waitFor()
    await progress('已结束 · 部分执行成功')
    await noOverflow(page)
    await reader.goto(url + '/console/batches')
    await text(reader, '执行失败').waitFor()
    await reader.goto(url + '/console/home')
    await reader.getByRole('link', { name: '查看进度', exact: true }).click()
    assert.equal(new URL(reader.url()).searchParams.get('batch'), first.id)
    await text(reader, '群控号 ' + first.id).waitFor()
    assert.equal(await button(reader, '新建群控').count(), 0)
    assert.equal(await reader.getByRole('button', { name: /重新预检失败项/ }).count(), 0)
    await api(reader, url, 'batches/retry', { id: first.id }, 403)
    await page.getByRole('button', { name: /重新预检失败项/ }).click()
    await text(page, '失败重试预检').waitFor()
    assert.equal(await page.locator('main article').count(), 1)
    await commit().click()
    await apply(page, actor.password)
    await text(page, '等待投递').waitFor()
    const retry = (await pull(a)).command
    assert.notEqual(retry.operationId, a.operationId)
    await finish(retry, 'succeeded')
    assert.deepEqual(await pull(b), {})
    assert.deepEqual(await pull(a), {})
    // The retry finishes without a manual refresh. The picker must move
    // with the poll, even if a previous record's read is still in flight.
    await progress('已结束 · 全部执行成功')
    let release
    const held = new Promise(resolve => { release = resolve })
    const pending = page.waitForRequest('**/api/v1/batches/get')
    await page.route('**/api/v1/batches/get', async route => {
      const response = await route.fetch()
      await held
      await route.fulfill({ response })
    }, { times: 1 })
    await button(page, '查询群控进度').click()
    const delayed = await pending
    await page.getByRole('combobox', { name: '选择群控记录' }).press('Enter')
    await page.locator('.ant-select-dropdown:visible').getByText(/已结束 · 部分执行成功/).last().click()
    await progress('已结束 · 部分执行成功')
    release()
    await (await delayed.response()).finished()
    await text(page, '群控号 ' + first.id).waitFor()
    await page.route('**/api/v1/batches/get', route => route.fulfill({ status: 403, json: { code: 'forbidden' } }), { times: 1 })
    await button(page, '查询群控进度').click()
    await text(page, '群控号 ' + first.id).waitFor({ state: 'hidden' })
    assert.equal(await page.locator('main').getByText(/已结束 · 部分执行成功/).count(), 0)
    await button(page, '查询群控进度').click()
    await progress('已结束 · 部分执行成功')
    assert.equal((await read()).items.find(v => v.nodeId === a.nodeId).retriedBy, (await history()).items[0].id)
    // Original incident: three connected lamps, two waves, no manual refresh.
    const side = await sensor(page, actor.password, runtime, url, type, '侧灯')
    lamps.set(side.node.id, side)
    const all = { name: '全厅', members: [...lamps.keys()].map(id => ({ id, revision: 1, sceneRole: '照明' })) }
    const proof = await request('nodes/groups/review', { group: all, proof: { password: actor.password } })
    const room = await request('nodes/groups/save', { group: all, token: proof.token })
    await page.goto(url + '/console/batches')
    await choose(page, '目标设备组', room.name + ' · ' + room.id)
    await button(page, '冻结当前成员').click()
    await field(page, 'brightness').fill('55')
    await advanced()
    await field(page, '每批台数').fill('2')
    await button(page, '预检群组动作').click()
    await commit().click()
    await apply(page, actor.password)
    await progress('执行中')
    const final = (await history()).items[0]
    const { items } = await request('batches/get', { id: final.id })
    assert.equal(final.waves, 2)
    assert.equal(items.length, 3)
    for (const row of items.sort((x, y) => x.wave - y.wave)) {
      const { command: delivery } = await eventually(() => pull(row), v => !!v.command, 'missing wave ' + row.wave)
      assert.equal(delivery.inputs.brightness, 55)
      await finish(delivery, 'succeeded')
      await lamps.get(row.nodeId).report('brightness', 55)
    }
    await progress('已结束 · 全部执行成功')
    await text(page, '群控号 ' + final.id).waitFor()
    assert.equal((await history()).items[0].counts.succeeded, 3)
    await page.goto(url + '/console/home')
    await page.getByRole('link', { name: '全部群控记录' }).click()
    await text(page, '群控号 ' + final.id).waitFor()
    await noOverflow(page)
    await page.goto(url + '/console/capabilities')
    const search = field(page, '筛选有效权限')
    let firstSummary
    for (const term of ['群控', '群组']) {
      await search.fill(term)
      await text(page, 'batches.run').waitFor()
      const result = await page.locator('main').innerText()
      assert.ok(!result.includes('actions.read'))
      if (firstSummary) assert.equal(result, firstSummary)
      firstSummary = result
    }
    await search.fill('调光 侧灯')
    await text(page, 'actions.read').first().waitFor()
    await text(page, '侧灯').waitFor()
    assert.equal(await text(page, '前排灯').count(), 0)
    await noOverflow(page)
    const self = await request('me/capabilities')
    const scope = self.objects.find(v => v.module === 'actions' && v.id === side.node.id).scope
    await assign(admin, url, actor.id, '设备试算', ['iam.roles', 'iam.bindings', 'iam.members'])
    await api(admin, url, 'iam/delegation', { memberId: actor.id, permission: 'actions.read', scope })
    await page.goto(url + '/console/effective')
    const picker = page.getByRole('combobox', { name: '查询资源' })
    await picker.fill('侧灯 调光')
    await page.locator('.ant-select-dropdown:visible').getByText(/侧灯 · 单台设备动作 · actions/).last().click()
    await button(page, '试算权限').click()
    await text(page, '侧灯').first().waitFor()
    await text(page, 'actions.read').first().waitFor()
    await noOverflow(page)
    assert.deepEqual(errors, [])
    console.log(tag, 'batch', first.id, 'targets', a.operationId, b.operationId, 'retry', retry.operationId)
    console.log('Frozen batch exclusions, SIGKILL before and after dispatch, no redelivery, threshold, read access and one safe retry passed')
  }, run => run('setup-code'), tag, { devices: true })
} finally {
  await browser.close()
}
