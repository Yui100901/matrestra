// Invoked from TestContainerConsole on a disposable loopback host.
import assert from 'node:assert/strict'
import { launch } from './runtime.mjs'
import { acknowledge, api, apply, button, choose, field, noOverflow, settledDialog, text } from './live.mjs'

const { TEST_CONTAINER_URL: url, TEST_CONTAINER_LOGIN: password } = process.env
assert.ok(url && new URL(url).hostname === '127.0.0.1' && password)
const browser = await launch()
const errors = []
const home = url + '/console/containers'
const production = process.env.TEST_CONTAINER_STAGE === 'production'
const suffix = production ? ' · 生产 · linux/amd64' : ' · 测试 · linux/amd64'
const source = '服务' + suffix
const destination = 'destination' + suffix
const decisions = []

async function login(handle, width) {
  const page = await browser.newPage({ viewport: { width, height: 880 } })
  page.setDefaultTimeout(12000)
  page.on('pageerror', err => errors.push(err.name))
  page.on('request', req => {
    const path = new URL(req.url()).pathname
    if (!/\/containers\/(review|apply)$/.test(path)) return
    const body = req.postDataJSON()
    decisions.push([path.split('/').pop(), body.change.action, 'proof' in body, 'token' in body])
  })
  await api(page, url, 'login', { space: 'east', handle, password })
  return page
}

async function inventory(page) {
  await page.goto(home)
  await choose(page, '清单主机', source)
  await button(page, '刷新清单').click()
  await text(page, '运行中').waitFor()
  await field(page, '查找容器').fill('missing')
  await button(page, '清空筛选').click()
  await field(page, '查找容器').fill('registry.example')
  await button(page, 'app').click()
  assert.equal(new URL(page.url()).searchParams.get('container'), 'c'.repeat(64))
  await button(page, '全部容器').click()
  await text(page, '配置与挂载 · 1').click()
  await page.getByText(/环境变量 1 项/).waitFor()
  await noOverflow(page)
  await page.getByRole('tab', { name: '镜像 1' }).click()
  await page.getByRole('tabpanel', { name: '镜像 1' }).getByText('registry.example/project/app:stable').waitFor()
  await noOverflow(page)
  await page.getByRole('tab', { name: '命名卷 1' }).click()
  await page.getByText(/app · 运行中 · rw/).waitFor()
  await choose(page, '清单主机', destination)
  await page.waitForURL(u => !!u.searchParams.get('target'))
  await text(page, '配置与挂载 · 1').waitFor()
  assert.equal(await page.getByRole('tab', { name: '命名卷 1' }).getAttribute('aria-selected'), 'false')
  await choose(page, '清单主机', source)
  await button(page, '刷新清单').click()
  await text(page, '运行中').waitFor()
  await page.route('**/containers/inventory', route => route.abort(), { times: 1 })
  await button(page, '刷新清单').click()
  await text(page, '清单查询失败，已清空上次结果').waitFor()
  assert.equal(await button(page, '预览打包').count(), 0)
  await button(page, '刷新清单').click()
}

async function cancelImpact(page, action) {
  const count = decisions.length
  await button(page, action).click()
  const modal = await settledDialog(page)
  assert.equal(await field(modal, '当前登录密码').count(), 0)
  assert.equal(await button(modal, '验证身份').count(), 0)
  await button(modal, '取消').click()
  await modal.waitFor({ state: 'hidden' })
  assert.equal(decisions.length, count)
}

async function approve(owner, reviewer, label, execute) {
  await button(owner, '提交申请').waitFor()
  assert.equal(await button(owner, execute).count(), 0)
  await noOverflow(owner)
  await button(owner, '提交申请').evaluate(b => { b.click(); b.click() })
  await text(owner, '待独立审批').waitFor()
  assert.deepEqual(decisions, [['apply', 'request', false, false]])
  assert.equal(await owner.getByRole('dialog').count(), 0)
  await cancelImpact(owner, '撤回申请')
  assert.equal(await button(owner, '批准').count(), 0)
  await reviewer.goto(home)
  const pending = reviewer.locator('div').filter({ has: text(reviewer, '待独立审批') })
    .filter({ has: button(reviewer, '查看详情') }).last()
  await pending.getByText(label).waitFor()
  await button(pending, '查看详情').click()
  await field(reviewer, '审批意见').waitFor()
  await reviewer.route('**/api/v1/delivery/reviews', route => route.abort(), { times: 1 })
  await reviewer.goto(url + '/console/tasks?view=reviews')
  await text(reviewer, '生产发布读取失败，未计入总数').waitFor()
  const row = reviewer.getByRole('article')
  await row.getByText(execute === '执行恢复' ? /生产容器恢复/ : /生产容器打包/).waitFor()
  await button(reviewer, '重试读取').click()
  await text(reviewer, '生产发布读取失败，未计入总数').waitFor({ state: 'hidden' })
  await row.getByRole('link', { name: '前往审批' }).click()
  assert.ok(new URL(reviewer.url()).searchParams.get('operation'))
  await field(reviewer, '审批意见').waitFor()
  await reviewer.getByText(label).first().waitFor()
  assert.ok(await button(reviewer, '批准').isDisabled())
  if (execute === '执行恢复') {
    await reviewer.getByText(/old → new/).waitFor()
    await text(reviewer, 'engine-remote').waitFor()
    await text(reviewer, 'engine-destination').waitFor()
  }
  await field(reviewer, '审批意见').fill('批准已核实的隔离范围')
  await cancelImpact(reviewer, '驳回')
  await button(reviewer, '批准').click()
  await apply(reviewer, password)
  await text(reviewer, '待申请人执行').waitFor()
  assert.equal(await button(reviewer, execute).count(), 0)
  await noOverflow(reviewer)
  await button(owner, '刷新状态').click()
  assert.deepEqual(decisions.slice(1), [['review', 'approve', true, false], ['apply', 'approve', false, true]])
}

async function authorize(owner, reviewer, label, execute) {
  decisions.length = 0
  await field(owner, '操作理由与恢复安排').fill('停写期间排空请求，验证卷内容和健康状态')
  await noOverflow(owner)
  await button(owner, '预览影响').click()
  if (production) await approve(owner, reviewer, label, execute)
  const high = production || execute === '停写并打包'
  if (!high) await cancelImpact(owner, execute)
  await button(owner, execute).click()
  const dialog = await settledDialog(owner)
  await dialog.getByText(/SSH 用户 ci/).waitFor()
  await dialog.getByText(execute === '执行恢复' ? /old → new/ : /打包范围/).waitFor()
  if (high) await apply(owner, password)
  else await acknowledge(owner, '/containers/review')
  await text(owner, '核验通过').waitFor()
  assert.deepEqual(decisions.slice(production ? 3 : 0), [['review', 'execute', high, false], ['apply', 'execute', false, true]])
  await noOverflow(owner)
  assert.ok(!/private-volume-content|unprinted-value|PRIVATE=/.test(await owner.locator('body').innerText()))
}

try {
  const owner = await login('integrator', 320)
  const reviewer = await login('reviewer', 1200)
  await inventory(owner)
  if (!production) {
    await button(owner, '重启').click()
    const dialog = await settledDialog(owner)
    await dialog.getByText(/SSH 用户 ci/).waitFor()
    await acknowledge(owner, '/containers/review')
    await owner.getByText(/核验结果 运行中/).waitFor()
    assert.deepEqual(decisions, [['review', 'execute', false, false], ['apply', 'execute', false, true]])
    decisions.length = 0
    await button(owner, '返回项目记录').click()
  } else {
    assert.equal(await button(owner, '重启').count(), 0)
  }
  await button(owner, '预览打包').click()
  await authorize(owner, reviewer, '应用打包 app', '停写并打包')
  await button(owner, '恢复到新主机').click()
  await choose(owner, '恢复主机', destination)
  await field(owner, '新容器名称').fill('new-app')
  await authorize(owner, reviewer, '应用恢复 new-app', '执行恢复')
  await text(owner, '容器健康状态 · healthy').waitFor()
  assert.deepEqual(errors, [])
} finally { await browser.close() }
