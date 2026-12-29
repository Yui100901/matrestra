import { checkGraphDirectory } from './graph-directory.mjs'
import { graphViewport, fixedActions } from './engine-viewport.mjs'
import assert from 'node:assert/strict'
import { launch, recordBuild, withHost, withZoom } from './runtime.mjs'
import { api, assign, bootstrap, box, button, check, enable, field, identifier, member, noOverflow, opaqueDialog, settledDialog, text, verifyCopy } from './live.mjs'
import { acceptable, addition, append, valid } from '../src/features/engine/model.ts'

const first = addition(), twice = append(first, first)
assert.deepEqual(twice.nodes.slice(0, 3), first.nodes)
assert.equal(twice.nodes[4].inputs[0].from, twice.nodes[3].id)
assert.equal(twice.nodes[5].inputs[0].from, twice.nodes[4].id)
assert.deepEqual(twice.nodes[3].sources, [])
for (const [kind, value] of [['number', '0'], ['text', ''], ['boolean', 'false'], ['credential', 'ref@2']]) {
  assert.equal(valid({ kind, required: false }, value), true)
}
assert.equal(valid({ kind: 'number' }, ''), false)
assert.equal(valid({ kind: 'credential' }, 'plaintext'), false)
assert.equal(acceptable([{ name: 'v', required: true, kind: 'number' }], [], 'MANUAL'), false)

for (const value of ['1.1', '-0', '9223372036854775808']) assert.equal(valid({ kind: 'integer' }, value), false)
assert.ok(valid({ kind: 'integer' }, '0'))
assert.ok(valid({ kind: 'repository' }, 'A'.repeat(26)))
assert.equal(valid({ kind: 'artifact' }, '../a'), false)
assert.equal(valid({ kind: 'text', name: 'maTreStra_task' }, 'a'), false)
assert.equal(valid({ kind: 'text', name: 'jobToken' }, 'a'), false)
const multi = { kind: 'multi', required: true, options: ['js', 'go', 'py'], limit: 2 }
assert.ok(valid(multi, '["go","js"]'))
for (const v of ['[]', '["go","go"]', '["go","py","js"]', 'null', '["other"]']) assert.equal(valid(multi, v), false)

const area = page => page.getByRole('region', { name: '执行图画布' })
const dialog = page => page.getByRole('dialog')
const canvasTheme = page => area(page).evaluate(el => {
  const style = getComputedStyle(el)
  return [style.backgroundColor, style.backgroundImage, style.color, style.fontFamily, style.borderRadius]
})
const click = (page, name) => button(page, name).click()
async function tool(page, name) {
  await click(page, '更多工具')
  await page.getByRole('menuitem', { name, exact: true }).click()
}
async function measureEditor(page, width, height) {
  await page.setViewportSize({ width, height })
  await nextPaint(page)
  const box = await area(page).boundingBox()
  assert.ok(box.y <= 235 && box.height >= (width <= 600 ? 300 : 650), JSON.stringify(box))
  assert.equal(await page.evaluate(() => document.documentElement.scrollHeight), height)
  await noOverflow(page)
}
const nextPaint = page => page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))

async function chooseOption(page, label, option, close = true) {
  const control = box(page, label)
  await control.scrollIntoViewIfNeeded()
  if (await control.getAttribute('aria-expanded') !== 'true') await control.press('Enter')
  const list = await control.getAttribute('aria-controls')
  assert.ok(list)
  const menu = page.locator('.ant-select-dropdown:visible').filter({ has: page.locator('[id=' + JSON.stringify(list) + ']') })
  const item = menu.locator('.ant-select-item-option').getByText(option, { exact: true })
  if (label === '入口与来源') {
    // These two graphs each expose a single automatic source. Verify the
    // highlighted option before selecting it with the keyboard.
    await menu.locator('.ant-select-item-option-active').getByText(option, { exact: true }).waitFor()
    await control.press('Enter')
    await page.getByRole('spinbutton', { name: '冷却时间（秒）' }).waitFor()
    return
  }
  await item.click()
  if (close && await control.getAttribute('aria-expanded') === 'true') await control.press('Escape')
}
async function invokeRule(page, reason, result) {
  await click(page, '核对调用')
  const review = await settledDialog(page, { name: '确认调用 API 规则' })
  const [response] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith('/api/v1/engine/invoke')),
    click(review, '确认调用'),
  ])
  assert.equal(response.status(), 200)
  assert.equal((await response.json()).reason, reason)
  await review.waitFor({ state: 'hidden' })
  await text(page, result).waitFor()
}
async function saveRule(page) {
  const paths = []
  const observe = r => {
    const path = new URL(r.url()).pathname
    if (path.includes('/engine/rules/') || path.endsWith('/me/authenticator')) paths.push(path.split('/').at(-1))
  }
  page.on('request', observe)
  const [res] = await Promise.all([page.waitForResponse('**/api/v1/engine/rules/apply'), click(page, '保存规则')])
  page.off('request', observe)
  assert.deepEqual(paths, ['apply'])
  const body = res.request().postDataJSON()
  assert.ok(!body.proof && !body.token)
  if (!body.change.id) assert.ok(body.requestId)
  assert.equal(res.status(), 200)
  const rule = await res.json()
  assert.ok(!rule.enabled && !rule.nextAt)
  await button(page, '保存规则').waitFor({ state: 'hidden' })
}

async function confirmRule(page, name, cancel = false) {
  const requests = []
  const onRequest = req => {
    const path = new URL(req.url()).pathname
    if (/\/engine\/rules\/(review|apply)$|\/me\/authenticator$/.test(path)) requests.push(req)
  }
  page.on('request', onRequest)
  await click(page, name)
  const active = await settledDialog(page, { name: name === '保存并停用' ? '保存并停用规则' : name })
  await active.getByText(/规则修订 .* → /).waitFor()
  assert.equal(await active.locator('input[autocomplete="current-password"],input[autocomplete="one-time-code"]').count(), 0)
  await click(active, cancel ? '取消' : '确认执行')
  await active.waitFor({ state: 'hidden' })
  page.off('request', onRequest)
  assert.deepEqual(requests.map(r => new URL(r.url()).pathname.split('/').at(-1)), cancel ? [] : ['review', 'apply'])
  assert.ok(requests.every(r => !('proof' in r.postDataJSON())))
}
async function publish(page) {
  await opaqueDialog(page, () => click(page, '发布预检'))
  const plan = dialog(page).locator('code[title]').filter({ hasText: /^[a-f0-9]{8}…[a-f0-9]{8}$/i })
  const hash = await plan.getAttribute('title')
  assert.match(hash, /^[a-f0-9]{64}$/i)
  assert.ok(!(await dialog(page).innerText()).includes(hash))
  await verifyCopy(page, '复制计划摘要', hash)
  await click(page, '确认发布')
  await dialog(page).waitFor({ state: 'hidden' })
  await page.getByText(/已发布 v1，自动化规则需单独启用/).waitFor()
}

async function controls(page, zoom, width, review) {
  await page.setViewportSize({ width, height: 920 })
  await nextPaint(page)
  await noOverflow(page)
  const result = await page.evaluate(review => {
    const root = document.querySelector(review ? '[role=dialog]' : 'main')
    if (!root) throw new Error('Missing graph editor')
    const clipped = []
    for (const el of root.querySelectorAll('button, .ant-select, input:not([type=hidden])')) {
      // Nodes pan within a separately clipped drawing plane.
      if (el.closest('[aria-hidden=true], [role=region][aria-label="执行图画布"]')) continue
      const rect = el.getBoundingClientRect()
      if (rect.width <= 1 || !rect.height) continue
      if (rect.left < -1 || rect.right > innerWidth + 1 || (el.tagName === 'BUTTON' && el.scrollWidth > el.clientWidth + 1)) {
        clipped.push(el.getAttribute('aria-label') || el.textContent || el.tagName)
      }
    }
    return { width: innerWidth, zoom: devicePixelRatio, clipped, transform: getComputedStyle(root).transform }
  }, review)
  const label = [review ? 'preview' : 'inspector', zoom, width].join(' ')
  if (review) assert.equal(result.transform, 'none', label)
  assert.equal(result.zoom, zoom, label)
  assert.ok(Math.abs(result.width - width / zoom) < 1, label)
  assert.deepEqual(result.clipped, [], label)
}

async function zoomLayout(zoom, url, user, id) {
  await withZoom(zoom, async page => {
    page.setDefaultTimeout(15000)
    await api(page, url, 'login', { space: 'east', handle: 'designer', password: user.password })
    const link = url + '/console/engine?graph=' + id
    if (zoom === 1) {
      await page.route('**/api/v1/engine/detail', route => route.abort(), { times: 1 })
      await page.goto(link)
      await text(page, '连接失败，请检查网络后重试').waitFor()
      await page.reload()
    } else {
      await page.goto(link)
    }
    await click(page, '节点 start')
    await box(page, '入口来源').waitFor()
    const widths = [390, 568, 1280, 1440, 1920]
    if (zoom === 1) widths.unshift(320)
    for (const width of widths) await controls(page, zoom, width, false)
    await click(page, '发布预检')
    await settledDialog(page)
    for (const width of widths) {
      await controls(page, zoom, width, true)
      await fixedActions(page, '关闭预检')
    }
    await click(page, '关闭预检')
    await dialog(page).waitFor({ state: 'hidden' })
    await page.setViewportSize({ width: Math.round(320 * zoom), height: 900 })
    await nextPaint(page)
    await noOverflow(page)
    await click(page, '放大画布')
    await noOverflow(page)
  })
}

const browser = await launch()
try {
  for (const tag of ['engine', 'complete']) {
    await withHost('dist-' + tag, async (url, code, runtime) => {
      recordBuild(tag, runtime)
      const admin = await browser.newPage()
      const page = await browser.newPage({ viewport: { width: 1440, height: 960 } })
      page.setDefaultTimeout(15000)
      const errors = []
      page.on('pageerror', e => errors.push(e.name))
      page.on('response', r => {
        if (r.status() >= 400 && r.status() !== 409) errors.push(new URL(r.url()).pathname)
      })
      await bootstrap(admin, url, code)
      await enable(admin, url, 'engine')
      const user = await member(admin, page, url, 'designer', '图设计员')
      await assign(admin, url, user.id, '图设计权限', ['engine.create', 'engine.read', 'engine.edit', 'engine.publish', 'engine.run', 'engine.rules', 'engine.invoke'])
      await page.goto(url + '/console/tasks')
      await page.getByText(/当前可读取的来源还没有可见任务/).waitFor()
      await page.getByRole('link', { name: '查看我的权限', exact: true }).waitFor()
      await page.goto(url + '/console/engine')
      await text(page, '暂无数据').and(page.locator('.ant-empty-description')).waitFor()
      await click(page, '新建执行图')
      await text(page, '从开始节点出发').waitFor()
      await field(page, '执行图名称').fill('演示 · 巡检间隔加一（仅手动）')
      const unsaved = await opaqueDialog(page, () => button(page, '返回目录').press('Enter'))
      await button(unsaved, '放弃并返回').waitFor()
      assert.equal(await button(unsaved, '继续编辑').evaluate(v => v === document.activeElement), true)
      await page.keyboard.press('Escape')
      await unsaved.waitFor({ state: 'hidden' })
      await page.waitForFunction(() => document.activeElement?.getAttribute('aria-label') === '返回目录')
      assert.equal(await field(page, '执行图名称').inputValue(), '演示 · 巡检间隔加一（仅手动）')
      await measureEditor(page, 1440, 900)
      await measureEditor(page, 390, 844)
      await measureEditor(page, 320, 844)
      await button(page, '添加开始节点').press('Enter')
      await text(page, '1 个节点 · 0 条连线').waitFor()
      assert.equal(await area(page).locator('[data-kind="engine.start"]').count(), 1)
      await tool(page, '撤销')
      await button(page, '预览数值加一').press('Space')
      const preview = await settledDialog(page)
      await text(preview, '3 个节点 · 2 条连线').waitFor()
      await noOverflow(page)
      await click(dialog(page), '取消')
      await dialog(page).waitFor({ state: 'hidden' })
      assert.equal(await area(page).getByRole('button').count(), 0)
      for (let i = 0; i < 2; i++) {
        await click(page, i ? '追加模板' : '预览数值加一')
        await settledDialog(page)
        await click(dialog(page), '追加到画布')
        await dialog(page).waitFor({ state: 'hidden' })
        if (!i) {
          await text(page, '3 个节点 · 2 条连线').waitFor()
          await tool(page, '撤销')
          await text(page, '0 个节点 · 0 条连线').waitFor()
          await tool(page, '重做')
          await text(page, '3 个节点 · 2 条连线').waitFor()
          await measureEditor(page, 390, 844)
          await measureEditor(page, 1440, 900)
          await page.setViewportSize({ width: 1440, height: 960 })
        }
      }
      assert.equal(await area(page).getByRole('button', { name: /^节点 / }).count(), 6)
      await click(page, '撤销')
      assert.equal(await area(page).getByRole('button', { name: /^节点 / }).count(), 3)
      await click(page, '适应画布')
      const node = button(page, '节点 start')
      await node.focus()
      const original = await node.boundingBox()
      await node.press('ArrowRight')
      assert.ok((await node.boundingBox()).x > original.x)
      const rect = await node.boundingBox()
      await page.mouse.move(rect.x + 14, rect.y + 24)
      await page.mouse.down()
      await page.mouse.move(rect.x + 55, rect.y + 56, { steps: 6 })
      await page.mouse.up()
      assert.ok((await node.boundingBox()).y > rect.y + 15)
      await area(page).scrollIntoViewIfNeeded()
      const canvas = await area(page).boundingBox()
      const before = await page.evaluate(() => scrollY)
      await page.mouse.move(canvas.x + 18, canvas.y + 20)
      await page.mouse.wheel(0, 80)
      await nextPaint(page)
      assert.equal(await page.evaluate(() => scrollY), before)
      await click(page, '适应画布')
      await click(page, '节点 start')
      await chooseOption(page, '入口来源', '手动', false)
      await chooseOption(page, '入口来源', '定时')
      const [created] = await Promise.all([
        page.waitForResponse('**/api/v1/engine/save'), click(page, '保存草稿'),
      ])
      assert.match(created.request().postDataJSON().requestId, /^[0-9a-f-]{36}$/)
      await text(page, '草稿已保存 · 修订 1').waitFor()
      const path = page.url()
      const id = new URL(path).searchParams.get('graph')
      assert.ok(id)
      const theme = await canvasTheme(page)
      await button(page, '账号菜单').click()
      await page.getByRole('menuitem', { name: '个人安全', exact: true }).click()
      await area(page).waitFor({ state: 'hidden' })
      await page.goBack()
      await area(page).waitFor()
      assert.equal(page.url(), path)
      assert.deepEqual(await canvasTheme(page), theme)
      await page.reload()
      await area(page).waitFor()
      assert.deepEqual(await canvasTheme(page), theme)
      await publish(page)
      await opaqueDialog(page, () => click(page, '运行与规则'))
      await click(page, '手动启动')
      await click(page, '确认启动')
      await text(page, 'total = "1"').waitFor()
      await check(page, '填写 n').check()
      await field(page, '参数 n').fill('4')
      await click(page, '手动启动')
      await click(page, '确认启动')
      await text(page, 'total = "5"').waitFor()
      await page.getByRole('tab', { name: '触发规则' }).click()
      await click(page, '新建规则')
      await chooseOption(page, '入口与来源', 'start · 定时')
      await click(page, '无副作用试算')
      await page.getByText(/试算通过，未产生运行/).waitFor()
      assert.equal((await api(page, url, 'engine/history', { id })).length, 2)
      await saveRule(page)
      await click(page, '编辑规则')
      await saveRule(page)
      await confirmRule(page, '启用规则', true)
      await confirmRule(page, '启用规则')
      await click(page, '编辑规则')
      await confirmRule(page, '保存并停用', true)
      await click(page, '取消编辑')
      await confirmRule(page, '停用规则')
      await click(page, '关闭面板')
      await dialog(page).waitFor({ state: 'hidden' })
      await graphViewport(page)
      const steps = { name: '延时测试', draft: { nodes: [
        { id: 'entry', type: 'engine.start', version: 1, sources: ['MANUAL'] },
        { id: 'wait', type: 'engine.wait', version: 1, inputs: [{ name: 'seconds', value: '300' }] },
        { id: 'end', type: 'engine.end', version: 1 },
      ], edges: [{ from: 'entry', to: 'wait' }, { from: 'wait', to: 'end' }] } }
      const saved = await api(page, url, 'engine/save', steps)
      const revision = { id: saved.id, revision: saved.revision }
      const delayedPreview = await api(page, url, 'engine/preview', { ...steps, ...revision })
      await api(page, url, 'engine/publish', { ...revision, digest: delayedPreview.plan.digest })
      const active = await api(page, url, 'engine/start', { id: saved.id, version: 1, entry: 'entry', key: 'from-workbench', inputs: [] })
      await page.goto(url + '/console/home')
      await text(page.locator('main'), '任务中心').click()
      if (tag === 'complete') await text(page, '群组控制 · 缺少查看权限').waitFor()
      await click(page.getByRole('group', { name: '任务状态' }), '待处理')
      await text(page, '当前条件没有匹配结果').waitFor()
      await click(page, '清空条件')
      await identifier(page, active.id).waitFor()
      await click(page.getByRole('group', { name: '任务状态' }), '进行中')
      await identifier(page, active.id).waitFor()
      assert.equal(await page.locator('main article').count(), 1)
      await page.getByRole('link', { name: '查看原任务' }).click()
      await text(page, '运行结果 · 执行中').waitFor()
      assert.equal(new URL(page.url()).searchParams.get('run'), active.id)
      assert.equal(new URL(page.url()).searchParams.get('graph'), saved.id)
      await click(page, '关闭面板')
      await click(page, '返回任务中心')
      await identifier(page, active.id).waitFor()
      await click(page.getByRole('group', { name: '任务状态' }), '完成')
      await text(page, '任务记录 · 2').waitFor()
      assert.equal(await text(page, active.id).count(), 0)
      assert.equal(await identifier(page, active.id).count(), 0)
      await page.goto(url + '/console/calendar')
      await field(page, '选择日期').fill('2026-12-23')
      await text(page, '2026-12-23 · 0 项').waitFor()
      await check(page, '显示停用规则').check()
      await text(page, '2026-12-23 · 1 项').waitFor()
      await page.getByRole('link', { name: '查看来源' }).click()
      await text(page, '周历中的规则').waitFor()
      assert.equal(new URL(page.url()).searchParams.get('graph'), id)
      await click(page, '关闭面板')
      await click(page, '返回计划周历')
      await text(page, '当天共 1 项 · 重叠 0 项 · 显示全部 1 项').waitFor()
      assert.ok(await check(page, '显示停用规则').isChecked())
      await page.goto(url + '/console/engine')
      const callable = addition()
      callable.nodes[0].sources = ['API']
      const endpoint = await api(page, url, 'engine/save', { name: '接口入口', draft: callable })
      await page.goto(url + '/console/engine?graph=' + endpoint.id)
      await publish(page)
      await click(page, '运行与规则')
      await settledDialog(page)
      await page.getByRole('tab', { name: '触发规则' }).click()
      await click(page, '新建规则')
      await chooseOption(page, '入口与来源', 'start · 接口')
      await saveRule(page)
      assert.equal(await button(page, '发起调用').count(), 0)
      await confirmRule(page, '启用规则')
      await click(page, '发起调用')
      await field(page, '幂等键').fill('manual-check')
      await check(page, '填写 n').check()
      await field(page, '参数 n').fill('7')
      await invokeRule(page, 'started', '已启动')
      const runLink = page.getByRole('link', { name: '查看本次运行' })
      const href = await runLink.getAttribute('href')
      await invokeRule(page, 'duplicate', '重复请求，已返回原运行')
      assert.equal(await runLink.getAttribute('href'), href)
      await field(page, '参数 n').fill('8')
      await invokeRule(page, 'key_conflict', '幂等键对应的输入或版本不同，未启动')
      assert.equal((await api(page, url, 'engine/history', { id: endpoint.id })).length, 1)
      await field(page, '参数 n').fill('7')
      await invokeRule(page, 'duplicate', '重复请求，已返回原运行')
      await runLink.click()
      await text(page, 'total = "8"').waitFor()
      await click(page, '关闭面板')
      if (tag === 'engine') {
        const event = addition()
        event.nodes[0].sources = ['RESOURCE_EVENT']
        const ref = await api(page, url, 'engine/save', { name: '事件专用', draft: event })
        await page.goto(url + '/console/engine?graph=' + ref.id)
        await publish(page)
        await click(page, '运行与规则')
        await text(page, '当前没有获准的手动入口。').waitFor()
        assert.equal(await button(page, '手动启动').count(), 0)
        await click(page, '关闭面板')
        const unknown = addition()
        unknown.nodes[1].type = 'missing.preview'
        const legacy = await api(page, url, 'engine/save', { name: '待修复', draft: unknown })
        await page.goto(url + '/console/engine?graph=' + legacy.id)
        await click(page, '发布预检')
        await text(page, '此步骤版本不可用').waitFor()
        await field(page, '执行图名称').fill('本地修改')
        await api(page, url, 'engine/save', { name: '异地修改', id: legacy.id, revision: 1, draft: unknown })
        const [conflict] = await Promise.all([
          page.waitForResponse('**/api/v1/engine/save'), click(page, '保存草稿'),
        ])
        assert.equal(conflict.request().postDataJSON().requestId, undefined)
        await page.getByText(/修订冲突，已保留本地输入/).waitFor()
        assert.equal(await field(page, '执行图名称').inputValue(), '本地修改')
        await click(page, '放弃本地修改')
        await button(await settledDialog(page), '继续编辑').click()
        await dialog(page).waitFor({ state: 'hidden' })
        assert.equal(await field(page, '执行图名称').inputValue(), '本地修改')
        const [copied] = await Promise.all([
          page.waitForResponse('**/api/v1/engine/save'), click(page, '另存为新图'),
        ])
        assert.match(copied.request().postDataJSON().requestId, /^[0-9a-f-]{36}$/)
        await text(page, '草稿已保存 · 修订 1').waitFor()
        const copy = await api(page, url, 'engine/detail', { id: new URL(page.url()).searchParams.get('graph') })
        assert.equal(copy.draft.nodes[1].type, 'missing.preview')
      }
      for (const zoom of [1, 1.25, 1.5]) await zoomLayout(zoom, url, user, id)
      if (tag === 'complete') {
        await enable(admin, url, 'catalog', 'projects')
        await assign(admin, url, user.id, '空间配置发布', ['projects.defaults', 'projects.defaults_edit'])
        const setting = async (name, kind, value, base = { id: '', version: 0 }, scope = {}) => {
          const change = { name, kind, value, base, projectId: '', environment: '', ...scope, change: '测试入口取值' }
          const { stamp } = await api(page, url, 'projects/settings/preview', change)
          const { token } = await api(page, url, 'projects/settings/review', { change, stamp })
          return api(page, url, 'projects/settings/apply', { change, token })
        }
        const one = await setting('interval', 'number', '5')
        await setting('label', 'text', '不可选择')
        const draft = addition()
        draft.nodes[0].sources = ['MANUAL']
        const saved = await api(page, url, 'engine/save', { name: '读取固定配置', draft })
        await page.goto(url + '/console/engine?graph=' + saved.id)
        await click(page, '节点 start')
        await click(page, '固定配置版本')
        const selector = await settledDialog(page)
        await button(selector, '固定 interval v1').waitFor()
        assert.equal(await button(selector, '固定 label v1').count(), 0)
        await noOverflow(page)
        await click(selector, '固定 interval v1')
        await click(page, '保存草稿')
        await text(page, '草稿已保存 · 修订 2').waitFor()
        const after = await api(page, url, 'engine/detail', { id: saved.id })
        const param = after.draft.nodes[0].parameters[0]
        assert.deepEqual(param.setting, { id: one.id, version: 1 })
        assert.equal(param.default, undefined)
        await publish(page)
        const uses = await api(page, url, 'projects/settings/history', param.setting)
        assert.equal(uses.users[0].id, saved.id)
        await setting('interval', 'number', '9', param.setting)
        await click(page, '节点 start')
        const pins = root => root.getByRole('region', { name: '入口固定配置' })
        const stillFive = async root => {
          await text(pins(root), '空间默认 · interval').waitFor()
          await text(pins(root), '使用固定 v1 · 5').waitFor()
          await text(pins(root), '最新 v2 · 9（尚未采用）').waitFor()
        }
        await click(page, '重新核对版本')
        await stillFive(page)
        await click(page, '发布预检')
        await stillFive(await settledDialog(page))
        await click(page, '关闭预检')
        await dialog(page).waitFor({ state: 'hidden' })
        await click(page, '查看或切换配置')
        await dialog(page).getByText(/此配置已有 v2/).waitFor()
        await button(dialog(page), '固定 interval v2').waitFor()
        await page.keyboard.press('Escape')
        await dialog(page).waitFor({ state: 'hidden' })
        await click(page, '运行与规则')
        await page.getByText(/^固定配置 v1 ·/).filter({ has: identifier(page, one.id) }).waitFor()
        await stillFive(dialog(page))
        assert.equal(await check(page, '填写 n').count(), 0)
        await click(page, '手动启动')
        await click(page, '确认启动')
        await text(page, 'total = "6"').waitFor()
        await click(page, '关闭面板')

        await dialog(page).waitFor({ state: 'hidden' })
        await click(page, '节点 start')
        await click(page, '查看或切换配置')
        await click(await settledDialog(page), '固定 interval v2')
        await dialog(page).waitFor({ state: 'hidden' })
        await text(pins(page), '使用固定 v2 · 9').waitFor()
        await click(page, '保存草稿')
        await page.getByText(/草稿已保存 · 修订 3/).waitFor()
        await click(page, '发布预检')
        await text(pins(await settledDialog(page)), '使用固定 v2 · 9').waitFor()
        await click(page, '确认发布')
        await page.getByText(/已发布 v2/).waitFor()
        const original = await api(page, url, 'engine/version', { id: saved.id, version: 1 })
        assert.deepEqual(original.plan.draft.nodes.find(n => n.id === 'start').parameters[0].setting, param.setting)
        await click(page, '运行与规则')
        await text(pins(await settledDialog(page)), '使用固定 v2 · 9').waitFor()
        await click(page, '手动启动')
        await click(page, '确认启动')
        await text(page, 'total = "10"').waitFor()
        await click(page, '关闭面板')
        await dialog(page).waitFor({ state: 'hidden' })

        // The same name and version can mean different values in two scopes.
        // Reopening an environment pin must not even query the space defaults.
        const grant = await assign(admin, url, user.id, '项目配置设计', ['projects.create', 'projects.manage', 'projects.read',
          'projects.settings', 'projects.settings_edit'])
        const project = await api(page, url, 'projects/apply', { change: { action: 'create', name: '灯光试验' } })
        await api(page, url, 'projects/apply', { change: { action: 'environment', name: '试用区',
          projectId: project.id, revision: project.revision } })
        const { environments } = await api(page, url, 'projects/detail', { id: project.id })
        const scope = { projectId: project.id, environment: environments[0].id }
        const base = await setting('period', 'number', '30')
        const local = await setting('period', 'number', '5', { id: base.id, version: base.version }, scope)
        const scoped = addition()
        scoped.nodes[0].sources = ['MANUAL']
        const input = scoped.nodes[0].parameters[0]
        delete input.default
        input.setting = { id: local.id, version: local.version }
        const graph = await api(page, url, 'engine/save', { name: '试用区固定版本', draft: scoped })
        await page.goto(url + '/console/engine?graph=' + graph.id)
        await click(page, '节点 start')
        await text(pins(page), '项目 灯光试验 / 环境 试用区 · period').waitFor()
        await page.setViewportSize({ width: 390, height: 860 })
        await noOverflow(page)
        await page.setViewportSize({ width: 1440, height: 960 })
        const lookups = []
        const record = req => {
          if (new URL(req.url()).pathname === '/api/v1/projects/settings') lookups.push(req.postDataJSON())
        }
        page.on('request', record)
        await click(page, '查看或切换配置')
        const picker = await settledDialog(page)
        await text(picker, 'period · 环境 v1 · 5').waitFor()
        assert.deepEqual(lookups, [scope])
        await chooseOption(page, '配置范围', '空间默认', false)
        await text(picker, 'period · 空间 v1 · 30').waitFor()
        // The outgoing select portal owns Escape until its animation ends.
        await page.locator('.ant-select-dropdown:visible').waitFor({ state: 'hidden' })
        await click(picker, '回到已固定范围')
        await text(picker, 'period · 环境 v1 · 5').waitFor()
        assert.deepEqual(lookups, [scope, { projectId: '', environment: '' }, scope])
        assert.ok(await picker.evaluate(el => el.contains(document.activeElement)))
        await settledDialog(page)
        await page.keyboard.press('Escape')
        await picker.waitFor({ state: 'hidden' })
        await click(page, '查看或切换配置')
        await text(picker, 'period · 环境 v1 · 5').waitFor()
        lookups.length = 0
        // The account event invalidates the open sheet. Reopen the graph
        // node after that update to test the separate server-side denial.
        await api(admin, url, 'iam/bindings/revoke', { id: grant.id, revision: grant.revision })
        await picker.waitFor({ state: 'hidden' })
        await page.getByText('选择节点查看属性', { exact: true }).first().waitFor()
        await click(page, '节点 start')
        await pins(page).getByText(/版本不可用或无权读取/).waitFor()
        assert.equal(await pins(page).getByText(/灯光试验|试用区|period|最新 v/).count(), 0)
        const [denied] = await Promise.all([page.waitForResponse('**/api/v1/projects/settings/history'),
          click(page, '查看或切换配置')])
        assert.equal(denied.status(), 403)
        await settledDialog(page)
        await picker.getByText(/当前引用不可读/).waitFor()
        assert.equal(await picker.getByText(/空间默认|环境 v1|项目 v1/).count(), 0)
        assert.equal(await button(picker, '固定 period v1').count(), 0)
        assert.deepEqual(lookups, [])
        assert.deepEqual(errors.splice(0), ['/api/v1/projects/settings/history'])
        page.off('request', record)
        await page.keyboard.press('Escape')
        await picker.waitFor({ state: 'hidden' })
      }
      const empty = await api(page, url, 'engine/save', { name: '空白草稿', draft: { nodes: [], edges: [] } })
      const viewer = await browser.newPage({ viewport: { width: 320, height: 844 } })
      const reader = await member(admin, viewer, url, 'observer', '只读成员')
      await assign(admin, url, reader.id, '查看执行图', ['engine.read'])
      await viewer.goto(url + '/console/engine?graph=' + empty.id)
      await text(viewer, '此执行图暂无节点。').waitFor()
      for (const label of ['预览数值加一', '追加模板', '添加开始节点', '添加步骤', '保存草稿']) {
        assert.equal(await button(viewer, label).count(), 0)
      }
      await noOverflow(viewer)
      const [apiRule] = (await api(viewer, url, 'engine/rules', { id: endpoint.id })).rules
      const openAPI = async () => {
        await viewer.goto(url + '/console/engine?graph=' + endpoint.id)
        await tool(viewer, '运行与规则')
        await settledDialog(viewer)
        await viewer.getByRole('tab', { name: '触发规则' }).click()
        await text(viewer, '启用中').waitFor()
        assert.equal(await button(viewer, '编辑规则').count(), 0)
      }
      await openAPI()
      assert.equal(await button(viewer, '发起调用').count(), 0)
      await api(viewer, url, 'engine/invoke', { id: apiRule.id, revision: apiRule.revision, key: 'no-right', inputs: [] }, 403)
      await assign(admin, url, reader.id, '仅限接口入口调用', ['engine.read', 'engine.run', 'engine.invoke'],
        { project: 'engine', environment: 'graph', node: endpoint.id, object: endpoint.id })
      await openAPI()
      await click(viewer, '发起调用')
      const key = field(viewer, '幂等键')
      const generated = await key.inputValue()
      assert.match(generated, /^[A-Za-z0-9_.:-]{1,128}$/)
      await click(viewer, '生成新键')
      assert.notEqual(await key.inputValue(), generated)
      await check(viewer, '填写 n').check()
      await field(viewer, '参数 n').fill('9')
      await noOverflow(viewer)
      await invokeRule(viewer, 'started', '已启动')
      await viewer.getByRole('link', { name: '查看本次运行' }).waitFor()
      assert.equal((await api(page, url, 'engine/history', { id: endpoint.id })).length, 2)
      const otherGraph = await api(viewer, url, 'engine/detail', { id })
      assert.ok(!otherGraph.actions.includes('engine.invoke'))
      await viewer.close()
      assert.deepEqual(errors, [])
      console.log(tag, 'canvas, templates, publication, real run, rules and editor checks passed')
    }, run => run('setup-code'), tag)
    await checkGraphDirectory(browser, tag)
  }
} finally { await browser.close() }
