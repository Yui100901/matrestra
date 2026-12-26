import assert from 'node:assert/strict'
import { acknowledge, api, assign, button, choose, field, member, noOverflow, text } from './live.mjs'

const check = (page, label) => page.getByRole('checkbox', { name: '选择节点 ' + label, exact: true }).check()
const requestTrace = page => {
  const calls = []
  const trace = req => {
    const path = new URL(req.url()).pathname
    if (/\/((batches|actions)\/(preview|retry|review|apply)|nodes\/groups\/(freeze|approval(\/review)?))$/.test(path)) calls.push(path)
  }
  page.on('request', trace)
  return () => { page.off('request', trace); assert.deepEqual(calls, []) }
}

export async function createFromBatches(page, url, offline, lamps) {
  const idle = requestTrace(page)
  await page.goto(url + '/console/batches')
  await page.getByRole('link', { name: '从节点清单多选建组' }).press('Enter')
  await text(page, '勾选设备并建组，保存后将返回群组控制。冻结和预检需分别确认。').waitFor()
  for (const label of ['前排灯', '后排灯', offline.name]) {
    await field(page, '搜索节点').fill(label)
    await check(page, label)
  }
  await text(page, '已选 3 台').waitFor()
  const row = page.locator('[data-list-row]').filter({ hasText: offline.name })
  await button(row, '节点详情').press('Enter')
  await page.getByRole('heading', { name: offline.name, exact: true }).waitFor()
  assert.equal(new URL(page.url()).searchParams.get('node'), offline.id)
  await button(page, '返回节点清单').click()
  await text(page, '已选 3 台').waitFor()
  assert.equal(await field(page, '搜索节点').inputValue(), offline.name)
  assert.ok(await row.getByRole('checkbox').isChecked())
  assert.ok(await row.evaluate(el => el === document.activeElement))
  assert.equal(new URL(page.url()).searchParams.get('from'), 'batches')
  await noOverflow(page)
  await button(page, '新建分组').click()
  await field(page, '组名').fill('演示厅')
  await button(page, '清空选择').click()
  await button(page, '继续编辑').click()
  await page.getByRole('dialog').waitFor({ state: 'hidden' })
  assert.equal(await field(page, '组名').inputValue(), '演示厅')
  // Hold the real preview while attempting to change its input.
  const preview = '**/api/v1/nodes/groups/preview'
  const pending = page.waitForRequest(preview)
  const gate = Promise.withResolvers()
  await page.route(preview, async route => {
    await gate.promise
    await route.continue()
  }, { times: 1 })
  try {
    await button(page, '预览分组变更').click()
    await pending
    assert.ok(await field(page, '组名').isDisabled())
    assert.ok(await page.getByRole('checkbox', { name: '选择节点 ' + offline.name }).isDisabled())
    assert.ok(await button(page, '清空选择').isDisabled())
  } finally { gate.resolve() }
  await page.getByRole('dialog', { name: '核对分组变更' }).waitFor()
  // Create another group through the dedicated editor while the first
  // confirmation is open. Sorting it first rules out a default selection.
  const editor = await page.context().newPage()
  const safe = requestTrace(editor)
  await editor.goto(url + '/console/batches')
  await editor.getByRole('link', { name: '前往节点分组新建分组' }).click()
  await text(editor, '新分组').waitFor()
  await field(editor, '组名').fill('A 备用')
  assert.ok(await button(editor, '预览分组变更').isDisabled())
  await choose(editor, '加入节点', offline.name + ' · ' + offline.id)
  await field(editor, '场景角色1').fill('备用灯')
  await button(editor, '预览分组变更').click()
  await acknowledge(editor, '/nodes/groups/review')
  await editor.getByText(/已预选「A 备用」/).waitFor()
  const preset = editor.url()
  await editor.goBack()
  await text(editor, '可见分组').waitFor()
  assert.equal(new URL(editor.url()).search, '')
  assert.equal(await field(editor, '组名').count(), 0)
  await editor.goForward()
  await editor.getByText(/已预选「A 备用」/).waitFor()
  assert.equal(editor.url(), preset)
  await button(editor, '冻结当前成员').waitFor()
  await noOverflow(editor)
  safe()
  await editor.close()
  const created = page.waitForResponse('**/api/v1/nodes/groups/save')
  await acknowledge(page, '/nodes/groups/review')
  const saved = await (await created).json()
  assert.equal(saved.name, '演示厅')
  assert.deepEqual(saved.members.map(m => m.id).sort(), [...lamps.keys(), offline.id].sort())
  await page.getByText(/已预选「演示厅」/).waitFor()
  assert.equal(new URL(page.url()).pathname, '/console/batches')
  const query = new URL(page.url()).searchParams
  assert.equal(query.get('group'), saved.id)
  assert.equal(query.get('revision'), '1')
  await button(page, '冻结当前成员').click()
  await button(page, '确认冻结').waitFor()
  await button(page.getByRole('dialog'), '取消').click()
  await page.getByRole('dialog').waitFor({ state: 'hidden' })
  assert.equal(await button(page, '预检群组动作').count(), 0)
  await noOverflow(page)
  idle()
  return saved
}

export async function addWithoutRetargeting(page, url, group, side, admitted) {
  const snapshots = () => api(page, url, 'nodes/groups/snapshots', { id: group.id })
  const before = await snapshots()
  assert.equal(before.length, 1)
  const idle = requestTrace(page)
  await page.goto(url + '/console/nodes')
  await check(page, '前排灯')
  await check(page, '侧灯')
  await button(page, '加入已有分组').click()
  await choose(page, '已有分组', group.name + ' · ' + group.id)
  await text(page, '保留原有 3 个成员和角色，本次新增 1 个。').waitFor()
  await button(page, '预览分组变更').click()
  await acknowledge(page, '/nodes/groups/review')
  await text(page, '已保存分组 演示厅 · 修订 2').waitFor()
  const changed = (await api(page, url, 'nodes/groups')).find(g => g.id === group.id)
  assert.equal(changed.members.length, 4)
  assert.deepEqual(changed.members.filter(m => m.id !== side.node.id), group.members)
  // The selector deliberately lists only snapshots of the current revision.
  assert.deepEqual(await snapshots(), [])
  const batch = await api(page, url, 'batches/get', { id: admitted.summary.id })
  assert.equal(batch.summary.snapshotId, before[0].id)
  assert.equal(batch.summary.groupRevision, group.revision)
  assert.deepEqual(batch.items.map(v => v.nodeId), admitted.items.map(v => v.nodeId))
  assert.deepEqual(batch.items.map(v => v.nodeId).sort(), before[0].group.members.map(v => v.id).sort())
  const old = url + '/console/batches?group=' + group.id
  for (const suffix of ['&revision=1', '&revision=2&group=' + group.id, '&revision=2&revision=2']) {
    await page.goto(old + suffix)
    await text(page, '指定分组已变化、不可用或链接不明确，请重新选择。').waitFor()
    assert.equal(await button(page, '冻结当前成员').count(), 0)
    assert.equal(await button(page, '预检群组动作').count(), 0)
  }
  idle()
}

export async function limitedGroups(browser, admin, url, objects, side, offline) {
  const page = await browser.newPage({ viewport: { width: 390, height: 844 } })
  page.setDefaultTimeout(15000)
  const user = await member(admin, page, url, 'groupeditor', '独立分组员')
  await assign(admin, url, user.id, '仅分组', ['nodes.groups'])
  const reads = []
  page.on('request', req => {
    const path = new URL(req.url()).pathname
    if (/^\/api\/v1\/(nodes|devices|batches|actions|telemetry|ssh)(\/|$)/.test(path)) reads.push(path)
  })
  await page.goto(url + '/console/node-groups')
  await page.getByRole('heading', { name: '节点分组', exact: true }).waitFor()
  await text(page, '查看分组需要组内全部节点的读取权限。请联系管理员分配可见范围。').waitFor()
  assert.equal(await button(page, '新建分组').count(), 0)
  await noOverflow(page)
  assert.deepEqual(reads, [])
  const manage = node => assign(admin, url, user.id, '维护' + node.name, ['nodes.read', 'nodes.manage'],
    objects.find(v => v.module === 'nodes' && v.id === node.id).scope)
  await assign(admin, url, user.id, '查看灯组', ['nodes.read'])
  await page.reload()
  await text(page, 'A 备用').waitFor()
  assert.equal(await button(page, '新建分组').count(), 0)
  assert.ok(reads.every(p => p === '/api/v1/nodes' || p === '/api/v1/nodes/groups'))
  await manage(side)
  await page.goto(url + '/console/nodes')
  await check(page, side.name)
  assert.equal(await page.getByRole('checkbox', { name: '选择节点 ' + offline.name }).count(), 0)
  await button(page, '加入已有分组').click()
  await text(page, '暂无可完整管理的分组，请先新建分组。').waitFor()
  assert.ok(await button(page, '预览分组变更').isDisabled())
  await manage(offline)
  await page.reload()
  await check(page, offline.name)
  await check(page, side.name)
  const list = () => api(page, url, 'nodes/groups')
  const group = (await list()).find(g => g.name === 'A 备用')
  await button(page, '加入已有分组').click()
  await choose(page, '已有分组', group.name + ' · ' + group.id)
  await text(page, '保留原有 1 个成员和角色，本次新增 1 个。').waitFor()
  await button(page, '预览分组变更').click()
  await acknowledge(page, '/nodes/groups/review')
  await text(page, '已保存分组 A 备用 · 修订 2').waitFor()
  const saved = (await list()).find(g => g.id === group.id)
  assert.equal(saved.members.length, 2)
  assert.equal(saved.members.find(m => m.id === offline.id).sceneRole, '备用灯')
  assert.equal(saved.members.find(m => m.id === side.id).sceneRole, '')
  assert.ok(reads.every(p => p === '/api/v1/nodes' || p.startsWith('/api/v1/nodes/groups')))
  await page.close()
}
