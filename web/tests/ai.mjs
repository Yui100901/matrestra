import assert from 'node:assert/strict'
import { copyFileSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { launch, recordBuild, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, enable, member, noOverflow, text } from './live.mjs'

const installed = resolve(process.env.MATRESTRA_TEST_AGENT || '../agent/dist/worker.js')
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
      const user = await member(admin, page, url, 'operator', '操作员')
      await api(page, url, 'ai/status', undefined, 403)
      await enable(admin, url, 'ai')
      await api(page, url, 'ai/check', { protocol: 1 }, 403)
      await assign(admin, url, user.id, '助手与手工图', ['ai.use', 'engine.read', 'engine.create'])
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
      await page.setViewportSize({ width: 1280, height: 850 })
      await noOverflow(page)
      await api(page, url, 'ai/check', { protocol: 0 }, 400)
      const { token } = await api(admin, url, 'modules/ai/preview', { enable: false })
      await api(admin, url, 'modules/apply', { token })
      await api(page, url, 'ai/check', { protocol: 1 }, 403)
      await api(page, url, 'ai/status', undefined, 403)
      await page.goto(url + '/console/engine')
      await text(page, '执行图').first().waitFor()
      assert.equal(await text(page, 'AI 助手').count(), 0)
      await api(page, url, 'engine')
      assert.deepEqual(errors, [])
      await page.close()
      await admin.close()
      console.log(tag, 'uninstalled, incompatible, crashed, recovered and disabled adapter checks passed')
    }, run => run('setup-code'), tag, { agent: { node: process.execPath } })
  }

  await withHost('dist-ai', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage()
    await bootstrap(admin, url, code)
    await enable(admin, url, 'vault', 'ai')
    const user = await member(admin, page, url)
    await assign(admin, url, user.id, '助手', ['ai.use'])
    await page.goto(url + '/console/ai')
    await text(page, 'Node.js 不可用').waitFor({ timeout: 10000 })
    assert.equal((await api(page, url, 'ai/check', { protocol: 1 })).state, 'node_unavailable')
    console.log('Node absence isolated from the main service')
  }, run => run('setup-code'), 'ai', { agent: { node: resolve('missing-node') } })
} finally { await browser.close() }
