import { checkCatalog } from './ai-catalog.mjs'
import { checkEntry } from './ai-entry.mjs'
import { checkControls } from './ai-controls.mjs'
import { checkApproval } from './ai-approval.mjs'
import { checkProvider } from './ai-provider.mjs'
import { checkSaves } from './ai-saves.mjs'
import assert from 'node:assert/strict'
import { copyFileSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { launch, recordBuild, withHost } from './runtime.mjs'
import { acknowledge, api, assign, bootstrap, button, check as checkbox, enable, field, member, noOverflow, settledDialog, text } from './live.mjs'

const installed = resolve(process.env.MATRESTRA_TEST_AGENT || '../agent/dist/worker.js')
const models = ['east', 'west'].map(id => ({
  id, model: 'local-' + id, endpoint: 'https://' + id + '.example/chat', timeoutMs: 3000,
}))
const browser = await launch()
try {
  for (const tag of ['ai', 'complete']) {
    await withHost('dist-' + tag, async (url, code, runtime) => {
      recordBuild(tag, runtime)
      const admin = await browser.newPage()
      const page = await browser.newPage({ viewport: { width: 390, height: 800 } })
      const script = join(runtime.root, 'worker.mjs')
      const errors = []
      page.setDefaultTimeout(10000)
      page.on('pageerror', error => errors.push(error.name))
      await bootstrap(admin, url, code)
      await enable(admin, url, 'vault', 'engine')
      if (tag === 'complete') await enable(admin, url, 'catalog', 'nodes')
      const user = await member(admin, page, url, 'operator', '操作员')
      await api(page, url, 'ai/status', undefined, 403)
      await enable(admin, url, 'ai')
      await api(page, url, 'ai/check', { protocol: 1 }, 403)
      await assign(admin, url, user.id, '助手与手工图', ['ai.use', 'ai.manage', 'engine.read', 'engine.create'])
      await page.goto(url + '/console/ai')
      await button(page, '检查模型设置').click()
      await text(page, '未安装适配器').waitFor()
      await text(page, '配置模型与凭据').waitFor()
      assert.doesNotMatch(await page.locator('body').innerText(), /MATRESTRA_|worker\.js/)
      await noOverflow(page)
      const check = async expected => {
        const [response] = await Promise.all([
          page.waitForResponse(r => r.url() === url + '/api/v1/ai/check' && r.request().method() === 'POST'),
          button(page, '检查适配器').click(),
        ])
        assert.equal(response.status(), 200)
        await text(page, expected).waitFor()
        await noOverflow(page)
      }
      writeFileSync(script, "process.stdin.once('data', () => { console.log(JSON.stringify({version:2})); process.stdin.destroy() })")
      await check('协议版本不兼容')
      writeFileSync(script, "process.stdin.once('data', () => process.exit(42))")
      await check('适配器暂时故障')
      await api(page, url, 'engine')
      copyFileSync(installed, script)
      await page.reload()
      await text(page, '等待检查').waitFor()
      await check('适配器可用')
      await button(page, '问答与草稿').click()
      await text(page, '提问需要凭据使用权和本人获准的模型连接。').waitFor()
      assert.equal(await button(page, '发送问题').count(), 0)
      await checkbox(page, '引用授权摘要进行诊断').check()
      await field(page, '设备标识').fill('foreign0000000000000')
      await button(page, '预览诊断依据').click()
      if (tag === 'ai') await text(page, '移除不可用的来源后请重新预览。').waitFor()
      else await page.getByText('当前账号无权执行此操作', { exact: false }).waitFor()
      await noOverflow(page)
      await checkbox(page, '引用授权摘要进行诊断').uncheck()
      await checkbox(page, '生成执行图草稿').check()
      await field(page, '本轮问题').fill('并行等待，汇合后结束')
      await button(page, '生成并检查').click()
      await text(page, '编译与要求检查通过，尚未保存').waitFor()
      await text(page, 'split → wait_seconds_a').waitFor()
      await noOverflow(page)
      await field(page, '本轮问题').fill('上游已完成构建，只部署主产物')
      await button(page, '生成并检查').click()
      await text(page, '草稿仍有缺项，不能提交保存').waitFor()
      await text(page, '上游已完成').waitFor()
      assert.deepEqual(await api(page, url, 'engine'), [])
      await noOverflow(page)
      await checkbox(page, '生成执行图草稿').uncheck()
      await button(page, '模型设置').click()
      await button(page, '调整顺序').click()
      await button(page, '选用 east').click()
      await button(page, '选用 west').click()
      await button(page, '上移 west').click()
      await noOverflow(page)
      await button(page, '复核模型顺序').click()
      await settledDialog(page)
      const dialog = page.getByRole('dialog')
      await text(dialog, '1. west · west.example').waitFor()
      await field(dialog, '当前登录密码').fill(user.password)
      await button(dialog, '验证身份').click()
      await button(dialog, '确认执行').click()
      await dialog.waitFor({ state: 'hidden' })
      await text(page, '模型顺序已保存 · 修订 1').waitFor()
      assert.deepEqual((await api(page, url, 'ai/models')).order.ids, ['west', 'east'])
      const sensitive = []
      const monitor = request => {
        const path = new URL(request.url()).pathname
        if (/\/(authenticator|password|ask|confirmations|vault)\b/.test(path)) sensitive.push(path)
      }
      page.on('request', monitor)
      for (const [label, revision, ids] of [
        ['上移 east', 2, ['east', 'west']], ['移除 east', 3, ['west']], ['清空顺序', 4, []],
      ]) {
        await button(page, '调整顺序').click()
        await button(page, label).click()
        await button(page, '复核模型顺序').click()
        if (!ids.length) {
          const clearing = await settledDialog(page)
          await text(clearing, 'west · west.example').waitFor()
          await button(clearing, '取消').click()
          await clearing.waitFor({ state: 'hidden' })
          assert.deepEqual((await api(page, url, 'ai/models')).order.ids, ['west'])
          await button(page, '复核模型顺序').click()
        }
        await acknowledge(page, '/ai/models/review')
        await text(page, '模型顺序已保存 · 修订 ' + revision).waitFor()
        assert.deepEqual((await api(page, url, 'ai/models')).order.ids, ids)
      }
      page.off('request', monitor)
      assert.deepEqual(sensitive, [])
      assert.equal((await api(page, url, 'ai/models')).state, 'disabled')
      await button(page, '调整顺序').click()
      await button(page, '选用 east').click()
      await button(page, '复核模型顺序').click()
      const again = await settledDialog(page)
      await text(again, '新增主机').waitFor()
      await field(again, '当前登录密码').waitFor()
      await button(again, '取消').click()
      await again.waitFor({ state: 'hidden' })
      assert.equal((await api(page, url, 'ai/models')).state, 'disabled')
      await noOverflow(page)
      await page.setViewportSize({ width: 1280, height: 850 })
      await noOverflow(page)
      await api(page, url, 'ai/check', { protocol: 0 }, 400)
      const { token } = await api(admin, url, 'modules/ai/preview', { enable: false })
      await api(admin, url, 'modules/apply', { token })
      await api(page, url, 'ai/check', { protocol: 1 }, 403)
      await api(page, url, 'ai/status', undefined, 403)
      await page.goto(url + '/console/engine')
      await page.getByRole('heading', { name: '执行图', exact: true }).waitFor()
      assert.equal(await text(page, 'AI 助手').count(), 0)
      await api(page, url, 'engine')
      assert.deepEqual(errors, [])
      await page.close()
      await admin.close()
      console.log(tag, 'uninstalled, incompatible, crashed, recovered and disabled adapter checks passed')
    }, run => run('setup-code'), tag, { agent: { node: process.execPath, models } })
    await checkApproval(browser, tag)
    await checkControls(browser, tag)
  }

  await checkSaves(browser, models)
  await checkEntry(browser)
  await checkCatalog(browser)
  await checkProvider(browser, installed)
  await withHost('dist-ai', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage()
    await bootstrap(admin, url, code)
    await enable(admin, url, 'vault', 'engine', 'ai')
    const user = await member(admin, page, url)
    await assign(admin, url, user.id, '助手', ['ai.use', 'engine.create'])
    await page.goto(url + '/console/ai')
    await button(page, '模型状态').click()
    await text(page, 'Node.js 不可用').waitFor({ timeout: 10000 })
    await text(page, '未配置外部模型，可继续在手工工作台操作。').waitFor()
    assert.equal(await button(page, '调整顺序').count(), 0)
    await page.getByText(/拥有模型目录权限的成员/).waitFor()
    await button(page, '刷新模型清单').click()
    assert.doesNotMatch(await page.locator('body').innerText(), /MATRESTRA_|worker\.js/)
    await button(page, '问答与草稿').click()
    await button(page, '使用离线模板').click()
    await page.getByText('模板在本机生成，无需模型或适配器。', { exact: false }).waitFor()
    assert.equal((await api(page, url, 'ai/check', { protocol: 1 })).state, 'node_unavailable')
    console.log('Node absence isolated from the main service')
  }, run => run('setup-code'), 'ai', { agent: { node: resolve('missing-node') } })
} finally { await browser.close() }
