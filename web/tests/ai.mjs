import { checkProvider } from './ai-provider.mjs'
import assert from 'node:assert/strict'
import { copyFileSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { launch, recordBuild, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, check as checkbox, enable, field, member, noOverflow, settledDialog, text } from './live.mjs'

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
      await text(page, '未安装适配器').waitFor()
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
      await text(page, '提问需要凭据使用权和本人获准的模型连接。').waitFor()
      assert.equal(await button(page, '发送问题').count(), 0)
      await checkbox(page, '引用授权摘要进行诊断').check()
      await field(page, '设备标识').fill('foreign0000000000000')
      await button(page, '预览诊断依据').click()
      if (tag === 'ai') await text(page, '移除不可用的来源后请重新预览。').waitFor()
      else await page.getByText('当前账号无权执行此操作', { exact: false }).waitFor()
      await noOverflow(page)
      await checkbox(page, '引用授权摘要进行诊断').uncheck()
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
  }

  await checkProvider(browser, installed)
  await withHost('dist-ai', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage()
    await bootstrap(admin, url, code)
    await enable(admin, url, 'vault', 'ai')
    const user = await member(admin, page, url)
    await assign(admin, url, user.id, '助手', ['ai.use'])
    await page.goto(url + '/console/ai')
    await text(page, 'Node.js 不可用').waitFor({ timeout: 10000 })
    await text(page, '未配置外部模型，可继续在手工工作台操作。').waitFor()
    assert.equal(await button(page, '调整顺序').count(), 0)
    assert.equal((await api(page, url, 'ai/check', { protocol: 1 })).state, 'node_unavailable')
    console.log('Node absence isolated from the main service')
  }, run => run('setup-code'), 'ai', { agent: { node: resolve('missing-node') } })
} finally { await browser.close() }
