import assert from 'node:assert/strict'
import { existsSync } from 'node:fs'
import { withRoom } from '../practice/lamps.mjs'
import { panel } from '../practice/panel.mjs'
import { api, apply, button, choose, field, noOverflow, text } from './live.mjs'
import { eventually } from './sensor-fixture.mjs'
import { launch } from './runtime.mjs'

const browser = await launch()
let first, password, root
try {
  const context = await browser.newContext({ serviceWorkers: 'block', viewport: { width: 320, height: 840 } })
  context.setDefaultTimeout(14000)
  const errors = []
  context.on('page', p => p.on('pageerror', e => errors.push(e.name)))
  await withRoom('dist-iot', context, async (room, dir) => {
    root = dir
    const { url, list, control } = room
    assert.equal(new URL(url).hostname, '127.0.0.1')
    let ended = false
    const page = await panel(context, room, () => { ended = true })
    const get = (path, data, status) => api(page, url, path, data, status)
    const open = async link => {
      const [tab] = await Promise.all([context.waitForEvent('page'), link.click()])
      await tab.waitForLoadState()
      assert.equal(new URL(tab.url()).origin, url)
      assert.equal(await tab.evaluate(() => typeof window.practice), 'undefined')
      return tab
    }
    const lamps = list()
    first = lamps[0]
    password = room.password
    const card = page.getByRole('article', { name: first.name })
    await text(card, '25%').waitFor()
    assert.deepEqual(lamps.map(v => v.level), [25, 50, 75])
    const devices = () => get('devices')
    const peers = await devices()
    assert.equal(peers.length, 3)
    assert.equal(new Set(peers.map(v => v.keyHint)).size, 3)
    assert.equal(new Set(peers.map(v => v.id)).size, 3)
    for (const lamp of lamps) {
      const p = peers.find(v => v.node.id === lamp.id)
      assert.ok(p.online && p.id === lamp.device && p.generation === lamp.generation)
      const state = await get('telemetry/read', { id: lamp.id })
      assert.equal(Number(state.properties[0].actual.valueJson), lamp.level)
    }
    const groups = await get('nodes/groups')
    assert.equal(groups.length, 1)
    assert.deepEqual(groups[0].members.map(v => v.id).sort(), lamps.map(v => v.id).sort())
    await get('modules', undefined, 403)
    await assert.rejects(control(-1, 'offline'))
    await assert.rejects(control(0, 'enroll'))
    const origin = await context.request.get(url + '/practice')
    assert.equal(origin.status(), 404)
    const contents = await page.content()
    assert.ok(!contents.includes(password) && !contents.includes('PRIVATE KEY'))
    const proof = field(page, '本轮复核口令')
    await button(page, '显示练习员复核口令').click()
    await proof.waitFor()
    assert.ok(await proof.inputValue() === password)
    await noOverflow(page)
    await button(page, '隐藏口令').click()
    assert.ok(!(await proof.inputValue()))
    await card.locator('summary').click()
    await text(card, first.device).waitFor()
    const detail = await open(card.getByRole('link', { name: '查看接入详情' }))
    await text(detail, first.device).waitFor()
    await detail.close()
    await noOverflow(page)
    await button(card, '离线 15 秒').click()
    await text(card, '离线').waitFor()
    assert.ok(!(await devices()).find(v => v.id === first.device).online)
    await button(card, '立即接入').click()
    await text(card, '已重新认证并上报').waitFor()
    const current = (await devices()).find(v => v.id === first.device)
    assert.ok(current.online && current.generation > first.generation && current.node.id === first.id)
    assert.equal(current.generation, list()[0].generation)

    async function dim(level, late = false) {
      const action = await open(card.getByRole('link', { name: '设备动作' }))
      await field(action, 'brightness').fill(String(level))
      if (late) {
        await action.locator('summary').filter({ hasText: '投递设置' }).click()
        await field(action, '超时秒数').fill('4')
      }
      await button(action, '预检单台动作').click()
      await button(action, '确认下发').click()
      return action
    }
    const actions = () => get('actions/list', { nodeId: first.id })
    const single = await dim(60)
    await eventually(actions, v => v.items[0]?.state === 'succeeded' && v.items[0].readingId, 'single confirmation')
    await text(card, '60%').waitFor()
    await button(single, '查询进度').click()
    await text(single, '回报已确认').waitFor()
    await single.close()

    const compare = await open(page.getByRole('link', { name: '设备观测' }))
    await button(compare, '多设备对比').click()
    const picker = compare.getByRole('combobox', { name: '对比设备' })
    for (const lamp of lamps) {
      await picker.fill(lamp.name)
      await compare.locator('.ant-select-dropdown:visible').getByText(lamp.name + ' · ' + lamp.id, { exact: true }).click()
      await picker.press('Escape')
    }
    await text(compare, '最大差值 25 个百分点').waitFor()
    assert.deepEqual(list().map(l => l.level), [60, 50, 75])
    await noOverflow(compare)

    const group = await open(page.getByRole('link', { name: '群组控制' }))
    await button(group, '冻结当前成员').click()
    await field(group, 'brightness').fill('40')
    await group.locator('summary').filter({ hasText: '分批设置' }).click()
    await field(group, '每批台数').fill('2')
    await button(group, '预检群组动作').click()
    await button(group, '复核并下发').click()
    await apply(group, password)
    await text(group, '已结束 · 全部执行成功').waitFor()
    const batch = (await get('batches/list', {})).items[0]
    const { items } = await get('batches/get', { id: batch.id })
    assert.equal(batch.waves, 2)
    assert.deepEqual(items.map(i => i.wave).sort(), [1, 1, 2])
    assert.equal(batch.counts.succeeded, 3)
    assert.deepEqual(list().map(l => l.level), [40, 40, 40])
    await group.close()
    await compare.bringToFront()
    await button(compare, '刷新对比').click()
    await text(compare, '最大差值 0 个百分点').waitFor()
    await compare.getByText(/最近有效值参与对比 3 \/ 3/).waitFor()
    await compare.close()
    const tasks = await open(page.getByRole('link', { name: '任务中心' }))
    await tasks.getByRole('link', { name: '查看原任务' }).click()
    await text(tasks, '已结束 · 全部执行成功').waitFor()
    assert.equal(new URL(tasks.url()).searchParams.get('batch'), batch.id)
    await tasks.close()

    await button(card, '下次回执迟到').click()
    await button(card, '取消迟到').waitFor()
    const late = await dim(80, true)
    await text(card, '80%').waitFor()
    const result = await eventually(actions, v => v.items[0].lateOutcome === 'succeeded', 'expected a late receipt')
    assert.equal(result.items[0].state, 'unknown')
    assert.equal(result.items[0].attempts, 1)
    await button(late, '查询进度').click()
    await late.getByText(/迟到回执 · 执行成功/).waitFor()
    await late.getByText(/最新读数 · 亮度 · brightness · 80%/).waitFor()
    await field(late, 'brightness').fill('60')
    assert.ok(await button(late, '预检单台动作').isDisabled())
    await field(late, 'brightness').fill('')
    await noOverflow(late)
    await choose(late, '现场核对结论', '已执行')
    await button(late, '记录核对结果').click()
    await apply(late, password)
    await late.getByText(/人工确认已执行/).waitFor()
    await late.close()
    await page.reload()
    await text(card, '80%').waitFor()
    await noOverflow(page)
    await button(page, '结束练习').click()
    await button(page, '继续练习').click()
    assert.ok(!ended)
    await button(page, '结束练习').click()
    await button(page, '结束并清理').click()
    await eventually(async () => ended, Boolean, 'practice shutdown')
    assert.deepEqual(errors, [])
  })
  await context.close()
  assert.ok(!existsSync(root))
  const other = await browser.newContext({ serviceWorkers: 'block' })
  await withRoom('dist-iot', other, async (room, dir) => {
    assert.ok(dir !== root && room.password !== password)
    root = dir
    assert.ok(!room.list().some(v => v.device === first.device || v.id === first.id))
    assert.deepEqual(room.list().map(v => v.level), [25, 50, 75])
    const { items } = await api(other, room.url, 'batches/list', {})
    assert.equal(items.length, 0)
    let stopped = false
    const tab = await panel(other, room, () => { stopped = true })
    const lamp = tab.getByRole('article', { name: '门口灯' })
    const generation = room.list()[2].generation
    await button(lamp, '离线 15 秒').click()
    await text(lamp, '离线').waitFor()
    await text(lamp, '已重新认证并上报').waitFor({ timeout: 26000 })
    assert.ok(room.list()[2].generation > generation && room.list()[2].online)
    await tab.close()
    assert.ok(stopped)
  })
  assert.ok(!existsSync(root))
  console.log('Three isolated HTTPS lamps, two waves, reconnect, delayed result, cleanup and fresh rerun passed')
} finally {
  await browser.close()
}
