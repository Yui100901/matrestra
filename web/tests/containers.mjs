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
  if (!production) {
    await button(page, '查看配置').click()
    const config = await settledDialog(page)
    await config.getByRole('tab', { name:'Compose 模板' }).click()
    await config.getByText(/填写实际值/).first().waitFor()
    assert.ok(!(await config.innerText()).includes('unprinted-value'))
    await page.keyboard.press('Escape')
    await config.waitFor({state:'hidden'})
    await button(page, '资源诊断').click()
    const report = await settledDialog(page)
    await report.getByText(/shop \/ orders/).waitFor()
    await report.getByRole('tab', {name:'卷 1', exact:true}).click()
    await report.getByText(/app → \/data/).waitFor()
    await page.keyboard.press('Escape')
    await report.waitFor({state:'hidden'})
    await button(page, '重建容器').click()
    const recreate = await settledDialog(page)
    await button(recreate, '预览重建').waitFor()
    assert.ok(!(await recreate.innerText()).includes('unprinted-value'))
    await page.keyboard.press('Escape')
    await recreate.waitFor({state:'hidden'})
  }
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

async function authorize(owner, execute) {
  decisions.length = 0
  await field(owner, '操作理由与恢复安排').fill('停写期间排空请求，验证卷内容和健康状态')
  await noOverflow(owner)
  await button(owner, '预览影响').click()
  assert.equal(await button(owner, '提交申请').count(), 0)
  const high = production || execute === '停写并打包'
  if (!high) await cancelImpact(owner, execute)
  await button(owner, execute).click()
  const dialog = await settledDialog(owner)
  await dialog.getByText(/SSH 用户 ci/).waitFor()
  await dialog.getByText(execute === '执行恢复' ? /old → new/ : /打包范围/).waitFor()
  if (high) await apply(owner, password)
  else await acknowledge(owner, '/containers/review')
  await text(owner, '核验通过').waitFor()
  assert.deepEqual(decisions, [['review', 'execute', high, false], ['apply', 'execute', false, true]])
  await noOverflow(owner)
  assert.ok(!/private-volume-content|unprinted-value|PRIVATE=/.test(await owner.locator('body').innerText()))
}

async function standalone(page) {
  const id = process.env.TEST_CONTAINER_NODE
  assert.ok(id)
  await page.route('**/api/v1/nodes/servers', route => route.fulfill({ json: [
    {id, name:'Docker fixture', kind:'server', typeId:'builtin.server', revision:1, profile:{revision:1,tags:[]}, endpoints:[]},
  ]}))
  await page.goto(url + '/console/servers?server=' + id + '&tab=containers')
  await page.getByLabel('镜像管理与部署').check()
  await button(page,'检测并确认配置').click()
  const modal = await settledDialog(page)
  await modal.getByText('engine-' + id, {exact:true}).first().waitFor()
  await button(modal,'保存配置').click()
  await button(page,'app').waitFor()
  await noOverflow(page)
  await page.getByRole('tab',{name:'镜像 1'}).click()
  await button(page,'批量导出与回收').click()
  const batch = await settledDialog(page)
  await choose(page, '批量镜像操作', '回收未使用镜像')
  await batch.getByText('容器引用中').waitFor()
  assert.equal(await button(batch,'预览所选镜像').isDisabled(),true)
  await button(batch,'取消').click()
  await batch.waitFor({state:'hidden'})
  await button(page,'创建容器').click()
  const form = await settledDialog(page)
  await form.getByPlaceholder('orders-web').fill('orders')
  await form.getByPlaceholder('NODE_ENV=production').fill('REGION=west-2')
  await button(form,'预览影响').click()
  const check = await settledDialog(page,{name:'创建容器'})
  await check.getByText('REGION',{exact:true}).first().waitFor()
  assert.ok(!(await check.innerText()).includes('west-2'))
  await acknowledge(page,'/containers/review')
  await text(page,'核验通过').waitFor()
  await noOverflow(page)
}

try {
  const owner = await login('integrator', 320)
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
  await authorize(owner, '停写并打包')
  await button(owner, '恢复到新主机').click()
  await choose(owner, '恢复主机', destination)
  await field(owner, '新容器名称').fill('new-app')
  await authorize(owner, '执行恢复')
  await text(owner, '容器健康状态 · healthy').waitFor()
  if (production) await standalone(owner)
  assert.deepEqual(errors, [])
} finally { await browser.close() }
