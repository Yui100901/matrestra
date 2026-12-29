import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { checkDockAccess, checkOfflineDock, checkServerGuide } from './ai-dock.mjs'
import { withHost } from './runtime.mjs'
import { recheckInView } from './module-recheck.mjs'
import { api, assign, button, enable, field, member, noOverflow, text } from './live.mjs'

const link = (page, name) => page.getByRole('link', { name, exact: true })

async function inView(page, ...items) {
  const { width, height } = page.viewportSize()
  for (const item of items) {
    await item.waitFor()
    const box = await item.boundingBox()
    assert.ok(box && box.x >= 0 && box.y >= 0 && box.x + box.width <= width && box.y + box.height <= height,
      width + 'px: ' + item + ' outside first screen: ' + JSON.stringify(box))
  }
  await noOverflow(page)
}

async function firstScreen(page, ...items) {
  await inView(page, ...items)
  assert.equal(await page.evaluate(() => scrollY), 0)
}

export async function checkEntry(browser) {
  await withHost('dist-complete', async (url, _, runtime) => {
    const errors = []
    const makePage = async () => {
      const page = await browser.newPage({ viewport: { width: 390, height: 844 } })
      page.setDefaultTimeout(15000)
      page.on('pageerror', e => errors.push(e.name))
      return page
    }
    const admin = await makePage()
    const password = readFileSync(join(runtime.root, 'db', 'initial-root-password.txt'), 'utf8').trim()
    await api(admin, url, 'login', { space: 'default', handle: 'root', password })
    await api(admin, url, 'me/password/skip', {})
    await enable(admin, url, 'vault', 'engine', 'ai')
    await checkOfflineDock(admin, url)
    await checkDockAccess(browser, admin, url)
    const home = url + '/console/ai'
    for (const viewport of [{ width: 1440, height: 900 }, { width: 390, height: 844 },
      { width: 375, height: 667 }, { width: 320, height: 640 }]) {
      await admin.setViewportSize(viewport)
      await admin.goto(home)
      await text(admin, '未配置外部模型，可直接使用离线模板预览执行图。').waitFor()
      const start = button(admin, '使用离线模板')
      await firstScreen(admin, start, link(admin, '查看已有执行图'), button(admin, '检查模型设置'))
      await start.click()
      const example = button(admin, '填入示例')
      const submit = button(admin, '生成并检查')
      const question = field(admin, '本轮问题')
      const check = viewport.height < 700 ? inView : firstScreen
      await check(admin, question, example, submit)
      assert.ok(await submit.isDisabled())
      assert.ok(await example.evaluate(el => document.activeElement === el))
      await admin.keyboard.press('Enter')
      await check(admin, submit)
      assert.equal(await question.inputValue(), '并行等待，汇合后结束')
      assert.ok(await submit.evaluate(el => document.activeElement === el))
      if (viewport.width === 320) {
        await admin.setViewportSize({ width: 320, height: 420 })
        await question.focus()
        await admin.keyboard.press('End')
        await admin.setViewportSize(viewport)
        assert.ok(await question.evaluate(el => document.activeElement === el))
        await noOverflow(admin)
      }
      const [response] = await Promise.all([
        admin.waitForResponse(r => r.url() === url + '/api/v1/ai/ask'),
        submit.click(),
      ])
      assert.equal(response.request().postDataJSON().plan.method, 'template')
      assert.deepEqual((await response.json()).attempts, [])
      await text(admin, '查看 6 个步骤和 6 条连线').waitFor()
      const flow = admin.getByRole('region', { name: '只读流程' })
      await text(flow, '分支 1').waitFor()
      await text(flow, '分支 2').waitFor()
      await text(flow, '等待 2 路汇合').waitFor()
      assert.equal(await flow.locator('summary').count(), 6)
      await flow.locator('summary').first().press('Enter')
      await flow.getByText(/下一步/).first().waitFor()
      assert.deepEqual(await api(admin, url, 'engine'), [])
      await noOverflow(admin)
      await link(admin, '查看已有执行图').click()
      await admin.waitForURL(url + '/console/engine')
      await admin.goBack()
      await text(flow, '等待 2 路汇合').waitFor()
      assert.deepEqual(await api(admin, url, 'engine'), [])
      await noOverflow(admin)
    }

    await admin.setViewportSize({ width: 390, height: 844 })
    await admin.goto(home)
    const input = field(admin, '本轮问题')
    const unsent = '只留在当前页面的未提交问题'
    await input.fill(unsent)
    await button(admin, '提案与复核').click()
    await text(admin, '本页暂无可见的提案').waitFor()
    await button(admin, '工具策略').click()
    await admin.getByText(/^没有可选发起人。.*ai.request/).waitFor()
    await admin.getByText(/^没有可见的已发布执行图/).waitFor()
    await text(admin, '核对发起人与复核人的权限').click()
    await admin.getByText(/^发起人需有受限操作提案权.*engine.run/).waitFor()
    await link(admin, '核对受限操作授权').waitFor()
    await link(admin, '查看业务目标').waitFor()
    await link(admin, '核对草稿授权').waitFor()
    await link(admin, '查看执行图').waitFor()
    assert.ok(await button(admin, '启用受限工具').isDisabled())
    assert.ok(await button(admin, '启用草稿工具').isDisabled())
    await noOverflow(admin)
    await button(admin, '模型设置').click()
    await text(admin, '配置模型与凭据').waitFor()
    await button(admin, '问答与草稿').click()
    assert.equal(await input.inputValue(), unsent)
    assert.ok(!decodeURIComponent(admin.url()).includes(unsent))
    const calls = []
    const inspect = request => {
      const path = new URL(request.url()).pathname
      if (path.endsWith('/ai/ask') || path.endsWith('/ai/check') || path.endsWith('/engine/publish')) calls.push(path)
      if (decodeURI(request.url()).includes(unsent) || request.postData()?.includes(unsent)) calls.push('draft leaked')
    }
    admin.context().on('request', inspect)
    for (const [width, height, target, check] of [
      [1440, 900, '查看模块自检', 'model_catalog'],
      [320, 640, '查看适配器自检', 'agent_file'],
    ]) {
      await admin.setViewportSize({ width, height })
      await input.focus()
      await input.evaluate(el => el.setSelectionRange(2, 5, 'forward'))
      await button(admin, '检查模型设置').press('Enter')
      await text(admin, '问题已保留在本页').waitFor()
      const selfCheck = link(admin, target)
      assert.equal(await selfCheck.getAttribute('target'), '_blank')
      const [popup] = await Promise.all([admin.waitForEvent('popup'), selfCheck.press('Enter')])
      await popup.waitForURL(url + '/console/modules?module=ai&check=' + check)
      await popup.locator('main [role=group][aria-current=true]:focus').waitFor()
      assert.ok(await popup.evaluate(() => window.opener === null))
      const item = popup.locator('main [role=group][aria-current=true]')
      assert.equal(await button(item, '返回来源页').count(), 0)
      await recheckInView(popup, item)
      for (const view of [admin, popup]) {
        assert.ok(!decodeURIComponent(view.url()).includes(unsent))
        assert.equal(await view.evaluate(value =>
          JSON.stringify([history.state, sessionStorage, localStorage]).includes(value), unsent), false)
        await noOverflow(view)
      }
      await popup.close()
      await admin.bringToFront()
      await button(admin, '继续编辑问题').press('Enter')
      assert.equal(await input.inputValue(), unsent)
      assert.deepEqual(await input.evaluate(el => [document.activeElement === el, el.selectionStart, el.selectionEnd]), [true, 2, 5])
      await admin.keyboard.type('B')
      assert.equal(await input.inputValue(), unsent.slice(0, 2) + 'B' + unsent.slice(5))
      await input.fill(unsent)
    }
    for (const status of [200, 503]) {
      await button(admin, '检查模型设置').click()
      const path = '**/api/v1/modules'
      await admin.context().route(path, route => route.fulfill({ status, json: status === 200 ? [] : { code: 'unavailable' } }))
      const [popup] = await Promise.all([admin.waitForEvent('popup'), link(admin, '查看模块自检').click()])
      await (status === 200 ? text(popup, '当前安装包未提供该自检项，请联系部署管理员核对。') :
        popup.locator('main').getByRole('button', { name: /重试|重新加载/ }).first()).waitFor()
      await popup.close()
      await admin.context().unroute(path)
      await button(admin, '问答与草稿').click()
      assert.equal(await input.inputValue(), unsent)
    }
    await link(admin, '查看已有执行图').click()
    const leave = admin.getByRole('dialog', { name: '离开前处理未保存的修改' })
    await button(leave, '继续编辑').click()
    await leave.waitFor({ state: 'hidden' })
    assert.equal(await input.inputValue(), unsent)
    assert.deepEqual(calls, [])
    admin.context().off('request', inspect)
    await admin.setViewportSize({ width: 390, height: 844 })
    await button(admin, '清空问题').click()
    await button(admin, '检查模型设置').click()
    await link(admin, '查看模块自检').click()
    await admin.waitForURL(u => u.pathname === '/console/modules' && u.searchParams.get('module') === 'ai' &&
      u.searchParams.get('check') === 'model_catalog')
    const focused = admin.locator('main [role=group][aria-current=true]:focus')
    await text(focused, 'MATRESTRA_AI_MODELS').waitFor()
    const item = admin.locator('main [role=group][aria-current=true]')
    await recheckInView(admin, item)
    await button(item, '返回来源页').click()
    await text(admin, '配置模型与凭据').waitFor()
    await link(admin, '查看适配器自检').click()
    await text(focused, 'MATRESTRA_AGENT_PATH').waitFor()
    assert.equal(new URL(admin.url()).searchParams.get('check'), 'agent_file')
    await admin.goBack()
    await text(admin, '配置模型与凭据').waitFor()
    assert.equal(new URL(admin.url()).searchParams.get('section'), 'models')

    async function visitAs(handle, label, permissions, query = '') {
      const page = await makePage()
      const user = await member(admin, page, url, handle, label, 'default')
      const grant = await assign(admin, url, user.id, label, ['ai.use', ...permissions])
      const requests = new Set()
      page.on('request', request => {
        const path = new URL(request.url()).pathname
        if (path.startsWith('/api/v1/')) requests.add(path.slice('/api/v1/'.length))
      })
      await page.goto(home + query)
      await button(page, '模型状态').waitFor()
      assert.equal(await button(page, '模型设置').count(), 0)
      assert.equal(await button(page, '检查模型设置').count(), 0)
      return { page, requests, grant, user }
    }
    const review = await visitAs('reviewer', '独立复核人', ['ai.review'])
    await text(review.page, '本页暂无可见的提案').waitFor()
    assert.equal(await button(review.page, '工具策略').count(), 0)
    assert.deepEqual([...review.requests].filter(v => v.startsWith('ai/')), ['ai/controls/history'])
    await noOverflow(review.page)
    await review.page.close()

    const chat = await visitAs('chat', '问答成员', ['vault.use'], '?section=tools')
    await chat.page.getByText(/^未配置外部模型，请联系管理员配置/).waitFor()
    for (const name of ['提案与复核', '工具策略', '使用离线模板']) assert.equal(await button(chat.page, name).count(), 0)
    assert.deepEqual([...chat.requests].filter(v => v.startsWith('ai/')), ['ai/models'])
    await field(chat.page, '本轮问题').fill(unsent)
    await button(chat.page, '模型状态').click()
    await text(chat.page, '可用模型').waitFor()
    assert.equal(await link(chat.page, '查看模块自检').count(), 0)
    await chat.page.getByText(/请向平台管理员申请核对模型目录/).waitFor()
    assert.ok(!chat.requests.has('modules'))
    assert.equal(await button(chat.page, '调整顺序').count(), 0)
    await button(chat.page, '问答与草稿').click()
    assert.equal(await field(chat.page, '本轮问题').inputValue(), unsent)
    await noOverflow(chat.page)
    await api(admin, url, 'iam/bindings/revoke', { id: chat.grant.id, revision: chat.grant.revision })
    await field(chat.page, '本轮问题').waitFor({ state: 'detached' })
    await assign(admin, url, chat.user.id, '重新授权问答', ['ai.use', 'vault.use'])
    await field(chat.page, '本轮问题').waitFor()
    assert.equal(await field(chat.page, '本轮问题').inputValue(), '')
    await chat.page.close()

    const manager = await visitAs('manager', '工具配置人', ['ai.configure', 'ai.tools'])
    await text(manager.page, '你需有执行图读取权（engine.read）才能选择目标。').waitFor()
    await text(manager.page, '选择授权执行图需要读取权（engine.read）。').waitFor()
    assert.ok(await button(manager.page, '启用受限工具').isDisabled())
    assert.ok(await button(manager.page, '启用草稿工具').isDisabled())
    assert.equal(await button(manager.page, '提案与复核').count(), 0)
    for (const name of ['查看业务目标', '核对受限操作授权', '核对草稿授权', '查看执行图']) {
      assert.equal(await link(manager.page, name).count(), 0)
    }
    assert.ok(!manager.requests.has('engine'))
    assert.deepEqual([...manager.requests].filter(v => v.startsWith('ai/')).sort(), ['ai/controls', 'ai/tools'])
    await noOverflow(manager.page)
    await manager.page.setViewportSize({ width: 320, height: 740 })
    await noOverflow(manager.page)
    await manager.page.close()
    await checkServerGuide(admin, url)
    await admin.close()
    assert.deepEqual(errors, [])
    console.log('Offline first-screen preview, permission-trimmed assistant sections and model self-check return passed')
  }, undefined, 'complete', { agent: { node: process.execPath } })
}
