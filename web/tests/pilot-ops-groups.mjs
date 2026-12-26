// Optional #297 handoff. Keep the fixed-list pilot usable before the
// node list supports selection across filters.
import assert from 'node:assert/strict'
import { apply, button, choose, field, noOverflow, text } from './live.mjs'

async function pick(page, name) {
  await field(page, '搜索节点').fill(name)
  await page.getByRole('checkbox', { name: '选择节点 ' + name, exact: true }).check()
}

async function save(page, password) {
  await button(page, '预览分组变更').click()
  await page.getByRole('dialog', { name: '核对分组变更' }).waitFor()
  const submitted = page.waitForResponse('**/api/v1/nodes/groups/save')
  await apply(page, password)
  const response = await submitted
  assert.equal(response.status(), 200)
  return response.json()
}

// Group edits can only update membership. Freeze, connection attempts
// and execution all require separate operator actions.
function observe(page) {
  const calls = []
  const trace = request => {
    const path = new URL(request.url()).pathname
    if (/\/(ssh\/(probe|observe)|nodes\/groups\/(freeze|approval)|ops\/(preview|expand|review|apply)|batches\/(preview|retry|review|apply))$/.test(path)) calls.push(path)
  }
  page.on('request', trace)
  return () => {
    page.off('request', trace)
    return calls
  }
}

export async function createFromList(page, url, password, nodes, pin) {
  const done = observe(page)
  await page.goto(url + '/console/nodes')
  for (const node of nodes) await pick(page, node.name)
  const total = text(page, '已选 10 台')
  await total.waitFor()
  const [first] = nodes
  await field(page, '搜索节点').fill(first.name)
  const row = page.locator('[data-list-row]').filter({ hasText: first.name })
  await button(row, '节点详情').click()
  const ssh = page.getByRole('region', { name: 'SSH 接入状态' })
  await text(ssh, '最近连通测试 · 当前配置暂无测试记录').waitFor()
  assert.equal(new URL(page.url()).searchParams.get('node'), first.id)
  assert.ok((await ssh.innerText()).includes(pin))
  await noOverflow(page)
  await button(page, '查看 SSH 接入').click()
  assert.deepEqual(done(), [])

  const effects = observe(page)
  await button(page, '只读连通测试').click()
  await ssh.getByText(/最近连通测试 · 只读连通测试通过/).waitFor()
  await button(page, '返回节点清单').click()
  await total.waitFor()
  await button(page, '新建分组').click()
  await field(page, '组名').fill('隔离演练')
  const group = await save(page, password)
  assert.equal(group.name, '隔离演练')
  assert.deepEqual(group.members.map(m => m.id).sort(), nodes.map(m => m.id).sort())
  assert.deepEqual(effects(), ['/api/v1/ssh/probe'])
  return group
}

export async function appendFromList(page, url, password, group, extra) {
  const done = observe(page)
  await page.goto(url + '/console/nodes')
  await pick(page, '隔离主机1')
  await pick(page, extra.name)
  await button(page, '加入已有分组').click()
  await choose(page, '已有分组', group.name + ' · ' + group.id)
  await text(page, '保留原有 10 个成员和角色，本次新增 1 个。').waitFor()
  const next = await save(page, password)
  assert.equal(next.id, group.id)
  assert.equal(next.revision, group.revision + 1)
  assert.equal(next.members.length, 11)
  assert.deepEqual(next.members.filter(v => v.id !== extra.id), group.members)
  assert.deepEqual(done(), [])
  return next
}
