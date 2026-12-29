import assert from 'node:assert/strict'
import { test } from 'node:test'
import { addition, initial, nodeOf, transition } from '../src/features/engine/model.ts'
import { connectionIssue, portSelection, writeConnection } from '../src/features/engine/connections.ts'
import { launch, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, check, choose, enable, field, member, noOverflow, settledDialog, text } from './live.mjs'

test('select either port first, retarget, cancel, and start again after a completed selection', () => {
  const output = portSelection(undefined, 'from', 'a')
  const input = portSelection(undefined, 'to', 'b')
  const pair = { from: 'a', to: 'b' }
  assert.deepEqual(portSelection(output, 'to', 'b'), pair)
  assert.deepEqual(portSelection(input, 'from', 'a'), pair)
  assert.deepEqual(portSelection(input, 'to', 'c'), { from: '', to: 'c' })
  assert.equal(portSelection(output, 'from', 'a'), undefined)
  assert.deepEqual(portSelection({ ...pair, edge: pair }, 'from', 'a'), output)
})

test('invalid edges do not mutate the graph or bypass the draft limit', () => {
  const d = addition()
  d.nodes.push(nodeOf('third', 'engine.add', 150, 100))
  d.edges.push({ from: 'plus', to: 'third' })
  for (const e of [
    { from: 'third', to: 'plus' }, { from: 'third', to: 'third' }, { from: 'third', to: 'start' },
    { from: 'end', to: 'plus' }, { from: 'start', to: 'missing' }, { from: 'start', to: 'plus', when: '' },
    { from: 'third', to: 'end', when: 'true' },
  ]) {
    assert.ok(connectionIssue(d, e))
    assert.equal(writeConnection(d, e), d)
  }
  const original = d.edges.find(e => e.from === 'plus' && e.to === 'end')
  assert.ok(original)
  assert.equal(writeConnection(d, { from: 'third', to: 'plus' }, original), d)
  const full = { ...d, edges: Array.from({ length: 1024 }, (_, i) => ({ from: 'start', to: String(i) })) }
  assert.match(connectionIssue(full, { from: 'third', to: 'end' }), /1024/)
  assert.equal(writeConnection(full, undefined, full.edges[0]).edges.length, 1023)
})

test('branch values are unique per source, switch cases preserve exact text and reject unsafe values', () => {
  const d = addition()
  const edge = { from: 'plus', to: 'end' }
  d.nodes[1].type = 'engine.branch'
  d.nodes.push(nodeOf('next', 'engine.end', 500, 100))
  d.edges[1].when = 'true'
  for (const when of ['', 'true', 'partial']) assert.ok(connectionIssue(d, { ...edge, to: 'next', when }))
  assert.equal(connectionIssue(d, { ...edge, when: 'false' }), '')
  d.nodes[1].type = 'engine.switch'
  for (const when of [' ', 'x'.repeat(81), 'bad\nvalue', 'token=example']) assert.ok(connectionIssue(d, { ...edge, when }))
  for (const when of ['default', ' true ', '正'.repeat(80)]) {
    assert.equal(writeConnection(d, { ...edge, when }).edges.at(-1).when, when)
  }
})

test('change or delete exactly one edge, keep dispatch order, and undo in one operation', () => {
  const draft = addition()
  const [first, second] = draft.edges
  const changed = writeConnection(draft, { ...first, when: 'partial' }, first)
  assert.equal(changed.edges[0].when, 'partial')
  assert.equal(changed.edges[1], second)
  assert.equal(first.when, undefined)
  assert.equal(writeConnection(changed, undefined, first), changed)
  const removed = writeConnection(changed, undefined, changed.edges[0])
  assert.deepEqual(removed.edges, [second])
  assert.equal(removed.nodes, draft.nodes)
  const h = transition(initial({ name: 'test', draft: changed }), { name: 'test', draft: removed })
  assert.equal(transition(h, 'undo').current.draft, changed)
  assert.equal(transition(transition(h, 'undo'), 'redo').current.draft, removed)
})

const end = (id, y) => ({
  ...nodeOf(id, 'engine.end', 520, y),
  inputs: [{ name: 'route', value: id }], outputs: [{ name: 'route', label: '实际分支', kind: 'text', required: true }],
})
const draft = {
  nodes: [
    { ...nodeOf('start', 'engine.start', 0, 0), sources: ['MANUAL'],
      parameters: [{ name: 'flag', label: '检查结果', kind: 'boolean', required: true, default: 'true' }] },
    { ...nodeOf('gate', 'engine.branch', 250, 0), inputs: [{ name: 'condition', from: 'start', port: 'flag' }] },
    end('accept', -88), end('reject', 88),
  ],
  edges: [],
}

async function exercise(page, reader, url) {
  const saved = await api(page, url, 'engine/save', { name: '分支连线测试', draft })
  const path = url + '/console/engine?graph=' + saved.id
  await page.goto(path)
  const canvas = page.getByRole('region', { name: '执行图画布' })
  const panel = page.getByRole('region', { name: '连线属性' })
  const click = name => button(page, name).click()
  const edge = name => button(canvas, '连线 ' + name)
  const connect = async (a, b) => { await click('出口 ' + a); await click('入口 ' + b) }
  const count = n => text(page, '4 个节点 · ' + n + ' 条连线').waitFor()
  await count(0)
  assert.equal(await button(canvas, '入口 start').count(), 0)
  assert.equal(await button(canvas, '出口 accept').count(), 0)
  await click('出口 start')
  await panel.waitFor()
  const area = await canvas.boundingBox()
  const corner = { x: area.x + 32, y: area.y + 34 }
  const gate = button(canvas, '节点 gate')
  const beforePan = await gate.boundingBox()
  await page.mouse.move(corner.x, corner.y)
  await canvas.locator('svg[aria-hidden="false"] > path[vector-effect="non-scaling-stroke"][d]').waitFor()
  await page.mouse.down()
  await page.mouse.move(corner.x + 46, corner.y + 22, { steps: 5 })
  await page.mouse.up()
  assert.ok((await gate.boundingBox()).x > beforePan.x + 38)
  assert.equal(await button(canvas, '出口 start').getAttribute('aria-pressed'), 'true')
  await page.keyboard.press('Escape')
  await panel.waitFor({ state: 'hidden' })
  await click('适应画布')
  assert.ok(await button(page, '保存草稿').isDisabled())
  await connect('gate', 'gate')
  await text(panel, '不能连接节点自身。').waitFor()
  await click('取消连线')
  await count(0)
  // A click on the input can come first. Keyboard activation must never
  // move a node or pan the surface.
  await click('放大画布')
  const loc = button(canvas, '节点 gate')
  const original = await loc.boundingBox()
  await button(canvas, '入口 gate').press('Enter')
  await button(canvas, '出口 start').press('Space')
  await count(1)
  assert.deepEqual(await loc.boundingBox(), original)
  await click('适应画布')
  const ordinary = edge('start → gate · 正常')
  await ordinary.click()
  await choose(page, '连线条件', '部分完成')
  await click('应用条件')
  await edge('start → gate · 部分完成').waitFor()
  await click('撤销')
  await ordinary.waitFor()
  await connect('start', 'gate')
  await text(panel, '相同条件的连线已存在。').waitFor()
  assert.ok(await button(panel, '添加连线').isDisabled())
  await click('取消连线')
  await ordinary.press('Enter')
  await page.keyboard.press('Delete')
  await count(0)
  await click('撤销')
  await count(1)
  await click('重做')
  await count(0)
  await connect('start', 'gate')
  await connect('gate', 'accept')
  await choose(page, '连线条件', '不成立')
  await click('添加连线')
  await count(2)
  await connect('gate', 'reject')
  await choose(page, '连线条件', '不成立')
  await text(panel, '该条件已用于另一条出线。').waitFor()
  await choose(page, '连线条件', '成立')
  await click('添加连线')
  await count(3)
  await edge('gate → accept · 不成立').click()
  await click('交换成立与不成立')
  await edge('gate → accept · 成立').waitFor()
  await edge('gate → reject · 不成立').waitFor()
  await noOverflow(page)
  await click('删除连线')
  await count(2)
  await click('撤销')
  await count(3)
  await click('保存草稿')
  await text(page, '草稿已保存 · 修订 2').waitFor()
  await page.reload()
  await count(3)
  const stored = await api(page, url, 'engine/detail', { id: saved.id })
  assert.deepEqual(stored.draft.edges, [
    { from: 'start', to: 'gate' }, { from: 'gate', to: 'accept', when: 'true' }, { from: 'gate', to: 'reject', when: 'false' },
  ])
  assert.deepEqual(stored.draft.nodes.map(n => [n.id, n.x, n.y]), draft.nodes.map(n => [n.id, n.x, n.y]))
  await click('发布预检')
  const review = await settledDialog(page)
  await button(review, '确认发布').click()
  await review.waitFor({ state: 'hidden' })
  await page.getByText(/已发布 v1/).waitFor()
  await click('运行与规则')
  await settledDialog(page)
  for (const route of ['accept', 'reject']) {
    if (route === 'reject') await check(page, '填写 flag').check()
    await click('手动启动')
    await click('确认启动')
    await text(page, 'route = "' + route + '"').waitFor()
  }
  await click('关闭面板')
  await reader.goto(path)
  const view = reader.getByRole('region', { name: '执行图画布' })
  await button(view, '节点 gate').waitFor()
  assert.equal(await view.getByRole('button', { name: /^(出口|入口|连线) / }).count(), 0)
  assert.equal(await button(reader, '保存草稿').count(), 0)
}

async function switchCases(page, url) {
  const saved = await api(page, url, 'engine/save', { name: '多路条件', draft: {
    nodes: [nodeOf('entry', 'engine.start', 0, 0),
      { ...nodeOf('route', 'engine.switch', 260, 0), inputs: [{ name: 'case', value: 'blue' }] }, end('finish', 0)],
    edges: [{ from: 'entry', to: 'route' }, { from: 'route', to: 'finish', when: 'default' }],
  } })
  await page.setViewportSize({ width: 1366, height: 900 })
  await page.goto(url + '/console/engine?graph=' + saved.id)
  const click = name => button(page, name).click()
  const panel = page.getByRole('region', { name: '连线属性' })
  await click('出口 route')
  await click('入口 finish')
  const value = field(panel, '分支值')
  for (const invalid of [' ', 'default', '甲'.repeat(81)]) {
    await value.fill(invalid)
    assert.ok(await button(panel, '添加连线').isDisabled())
  }
  await value.fill('green')
  await click('添加连线')
  await click('连线 route → finish · 默认分支')
  assert.equal(await value.inputValue(), 'default')
  await click('连线 route → finish · green')
  assert.equal(await value.inputValue(), 'green')
  await value.fill('blue')
  await value.press('Delete')
  await click('应用条件')
  await text(page, '3 个节点 · 3 条连线').waitFor()
  await click('节点 route')
  await click('blue → finish')
  assert.equal(await value.inputValue(), 'blue')
  await noOverflow(page)
  await click('保存草稿')
  await text(page, '草稿已保存 · 修订 2').waitFor()
  const { draft: updated } = await api(page, url, 'engine/detail', { id: saved.id })
  assert.deepEqual(updated.edges.map(e => e.when), [undefined, 'default', 'blue'])
  await click('发布预检')
  const review = await settledDialog(page)
  await button(review, '关闭预检').click()
  await review.waitFor({ state: 'hidden' })
}

for (const tag of ['engine', 'complete']) test(tag + ' canvas wiring, publication, branch results and read-only surface', async () => {
  const browser = await launch()
  try {
    await withHost('dist-' + tag, async (url, code) => {
      const owner = await browser.newPage()
      const page = await browser.newPage({ viewport: { width: 1440, height: 900 } })
      const reader = await browser.newPage({ viewport: { width: 1366, height: 900 } })
      const errors = []
      for (const p of [page, reader]) {
        p.setDefaultTimeout(12000)
        p.on('pageerror', e => errors.push(e.name))
        p.on('response', r => { if (r.status() >= 400) errors.push(new URL(r.url()).pathname) })
      }
      await bootstrap(owner, url, code)
      await enable(owner, url, 'engine')
      const author = await member(owner, page, url, 'designer', '编排员')
      const viewer = await member(owner, reader, url, 'viewer', '查看员')
      await assign(owner, url, author.id, '编排与运行', ['engine.create', 'engine.read', 'engine.edit', 'engine.publish', 'engine.run'])
      await assign(owner, url, viewer.id, '只读', ['engine.read'])
      await exercise(page, reader, url)
      await switchCases(page, url)
      assert.deepEqual(errors, [])
    }, run => run('setup-code'), tag)
  } finally { await browser.close() }
})
