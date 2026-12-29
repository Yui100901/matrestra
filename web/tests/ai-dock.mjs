import assert from 'node:assert/strict'
import { api, assign, button, enable, field, member, noOverflow, text } from './live.mjs'

const pin = page => button(page, '展开 AI 助手')
const drawer = page => page.getByRole('complementary', { name: '系统 AI 助手' })

async function open(page) {
  const before = page.url()
  await pin(page).click()
  const pane = drawer(page)
  await pane.waitFor()
  assert.equal(page.url(), before)
  const size = page.viewportSize()
  const bounds = await pane.boundingBox()
  const main = await page.getByRole('main').boundingBox()
  assert.ok(bounds.x > 0 && bounds.x + bounds.width <= size.width && bounds.y === 0 &&
    bounds.height === size.height && main.x + main.width <= bounds.x + 1)
  await noOverflow(page)
  return pane
}

// The same guide runs on installations with the classic group action
// and on those with a direct terminal. Assert against the actual toolbar.
export async function checkServerGuide(admin, url) {
  await enable(admin, url, 'catalog', 'nodes', 'ssh', 'services', 'logs', 'ops')
  const type = await api(admin, url, 'nodes/types/publish', { definition: {
    name: '助手入口检查', kind: 'server', schema: { properties: [], actions: [], events: [] },
  } })
  await api(admin, url, 'nodes/save', { change: {
    action: 'create', name: '问答测试机', typeId: type.id, version: 1, endpoints: [],
  } })
  await admin.setViewportSize({ width: 1536, height: 936 })
  await admin.goto(url + '/console/servers')
  const selection = field(admin, '选择 问答测试机')
  await selection.check()
  await admin.getByRole('link', { name: '群体控制', exact: true }).waitFor()
  const direct = await button(admin, '模拟终端').isVisible()
  const pane = await open(admin)
  await button(pane, '怎样给多台服务器发送命令？').click()
  await pane.getByText(direct ? /选择「模拟终端」/ : /选择「群体控制」/).waitFor()
  await button(pane, '收起 AI 助手').click()
  assert.equal(await selection.isChecked(), true)
  console.log('Desktop guide matched ' + (direct ? 'direct terminal' : 'group control'))
}

export async function checkOfflineDock(admin, url) {
  await admin.setViewportSize({ width: 1440, height: 900 })
  const paths = []
  const inspect = request => {
    const path = new URL(request.url()).pathname
    // Home also loads pending review counts for authorized reviewers.
    if (path.startsWith('/api/v1/ai/') && !['/api/v1/ai/controls/reviews', '/api/v1/ai/proposals/reviews'].includes(path)) paths.push(path)
  }
  admin.on('request', inspect)
  await admin.goto(url + '/console/home')
  await pin(admin).waitFor()
  assert.deepEqual(paths, [], 'the collapsed launcher must not read any conversation')
  const pane = await open(admin)
  await text(pane, '离线帮助').waitFor()
  const query = field(pane, '搜索离线帮助')
  await query.fill('模板')
  await query.press('Enter')
  await pane.getByText(/预览不会自动发布或执行/).waitFor()
  await query.fill('保留输入')
  // An ordinary workspace navigation must not submit or clear the drawer.
  await button(admin, '账号菜单').click()
  await admin.getByRole('menuitem', { name: /我的权限/ }).click()
  await admin.waitForURL(url + '/console/capabilities')
  assert.equal(await query.inputValue(), '保留输入')
  await query.press('Escape')
  await pane.waitFor({ state: 'hidden' })
  await pin(admin).and(admin.locator(':focus')).waitFor()
  await open(admin)
  await query.waitFor()
  assert.equal(await query.inputValue(), '保留输入')
  await pane.getByText(/预览不会自动发布或执行/).waitFor()
  assert.equal(await pane.getByRole('link', { name: '模型设置' }).getAttribute('target'), '_blank')
  assert.deepEqual([...new Set(paths)], ['/api/v1/ai/models'])
  await button(pane, '收起 AI 助手').click()
  admin.off('request', inspect)
}

// The provider fixture is a real HTTPS loopback adapter. Losing a successful
// first response must not cause another upstream call on an explicit retry.
export async function checkModelDock(page, url, calls) {
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto(url + '/console/home')
  const pane = await open(page)
  const question = field(pane, '侧栏问题')
  await text(pane, '模型问答').waitFor()
  await question.fill('如何确认部署结果？')
  await question.press('Shift+Enter')
  assert.equal(await question.inputValue(), '如何确认部署结果？\n')
  await question.press('Escape')
  await pane.waitFor({ state: 'hidden' })
  await open(page)
  await text(pane, '模型问答').waitFor()
  assert.equal(await question.inputValue(), '如何确认部署结果？\n')
  const baseline = calls.length
  const sent = []
  page.on('request', r => { if (r.url() === url + '/api/v1/ai/ask') sent.push(r.postDataJSON()) })
  await page.route('**/api/v1/ai/ask', async route => {
    const response = await route.fetch()
    assert.equal(response.status(), 200)
    await route.fulfill({ status: 502, json: { code: 'unavailable' } })
  }, { times: 1 })
  await question.press('Enter')
  await button(pane, '核对原请求').waitFor()
  assert.equal(sent.length, 1)
  assert.equal(sent[0].mode, 'chat')
  assert.equal(sent[0].question, '如何确认部署结果？')
  assert.equal(sent[0].sessionId, '')
  assert.deepEqual(sent[0].sources, [])
  assert.equal(sent[0].contextRevision, '')
  const after = calls.length
  assert.ok(after > baseline)
  await button(pane, '核对原请求').click()
  const log = pane.getByRole('log', { name: '侧栏问答' })
  await text(log, '核对运行记录 [已脱敏]').waitFor()
  assert.equal(sent.length, 2)
  assert.deepEqual(sent[0], sent[1])
  assert.equal(calls.length, after)
  assert.equal(await log.getByText(/password|hidden/).count(), 0)
  await question.fill('再看一次')
  await button(pane, '发送问题').click()
  await text(log, '核对运行记录 [已脱敏]').nth(1).waitFor()
  assert.equal(sent.length, 3)
  assert.ok(sent[2].sessionId && sent[2].revision === 1)
  assert.notEqual(sent[2].requestId, sent[0].requestId)
  // Reopening must verify the session instead of trusting a cached answer.
  await button(pane, '收起 AI 助手').click()
  await page.route('**/api/v1/ai/session', route => route.fulfill({ status: 403, json: { code: 'permission_denied' } }), { times: 1 })
  await open(page)
  await pane.getByText(/记录已隐藏/).waitFor()
  assert.equal(await log.getByText(/已脱敏/).count(), 0)
  assert.ok(await question.isDisabled())
  await button(pane, '新对话').click()
  assert.equal(await question.inputValue(), '')
  assert.equal(await log.getByText(/已脱敏/).count(), 0)
  assert.equal(page.url(), url + '/console/home')
  await noOverflow(page)
}

export async function checkDockAccess(browser, admin, url) {
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } })
  try {
    const user = await member(admin, page, url, 'dock', '侧栏核对', 'default')
    const home = url + '/console/home'
    await page.goto(home)
    await page.getByRole('heading', { name: '工作台', exact: true }).waitFor()
    assert.equal(await pin(page).count(), 0)
    const grant = await assign(admin, url, user.id, '查看侧栏', ['ai.use'])
    await page.reload()
    const pane = await open(page)
    await field(pane, '搜索离线帮助').fill('待清空草稿')
    await api(admin, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision })
    await pane.waitFor({ state: 'detached' })
    assert.equal(await pin(page).count(), 0)
    await assign(admin, url, user.id, '重新查看侧栏', ['ai.use'])
    await open(page)
    const query = field(pane, '搜索离线帮助')
    await query.waitFor()
    assert.equal(await query.inputValue(), '')
  } finally {
    await page.close()
  }
}
