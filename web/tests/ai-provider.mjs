import assert from 'node:assert/strict'
import { once } from 'node:events'
import { copyFileSync, mkdtempSync, readFileSync, rmSync } from 'node:fs'
import { createServer } from 'node:https'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { checkModelDock } from './ai-dock.mjs'
import { certificate, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, enable, field, member, noOverflow, secret, text } from './live.mjs'

// The test CA is scoped to one disposable host. No system trust store edits.
export async function checkProvider(browser, installed) {
  const root = mkdtempSync(join(tmpdir(), 'matrestra-model-'))
  const key = secret()
  let server
  try {
    const cert = certificate(root)
    const calls = []
    server = createServer({ cert, key: readFileSync(join(root, 'server.key')) }, async (req, res) => {
      const parts = []
      for await (const part of req) parts.push(part)
      const body = Buffer.concat(parts).toString()
      assert.ok(req.headers.authorization === 'Bearer ' + key && !body.includes(key))
      calls.push(req.url)
      if (calls.length === 3) { res.writeHead(403); res.end(); return }
      if (req.url === '/first') { res.writeHead(429); res.end(); return }
      res.setHeader('Content-Type', 'application/json')
      res.end(JSON.stringify({ choices: [{ finish_reason: 'stop', message: {
        role: 'assistant', content: '核对运行记录\npassword=hidden',
      } }] }))
    })
    server.listen(0, '127.0.0.1')
    await once(server, 'listening')
    const models = ['first', 'backup'].map(id => ({
      id, model: id, endpoint: 'https://127.0.0.1:' + server.address().port + '/' + id, timeoutMs: 3000,
    }))
    await withHost('dist-ai', async (url, code, runtime) => {
      copyFileSync(installed, join(runtime.root, 'worker.mjs'))
      const admin = await browser.newPage()
      const page = await browser.newPage({ viewport: { width: 390, height: 800 } })
      page.setDefaultTimeout(15000)
      await bootstrap(admin, url, code)
      await enable(admin, url, 'vault', 'engine', 'ai')
      const user = await member(admin, page, url)
      await assign(admin, url, user.id, '配置问答', ['ai.use', 'ai.manage', 'vault.use', 'vault.manage', 'engine.read'])
      const { available, order } = await api(page, url, 'ai/models')
      order.ids = ['first', 'backup']
      const proof = { password: user.password }
      const { token } = await api(page, url, 'ai/models/review', { order, proof })
      await api(page, url, 'ai/models/apply', { order, token })
      const use = async (change, value = '') => {
        if (change.action === 'create') return api(page, url, 'vault/apply', { change, value })
        const { token } = await api(page, url, 'vault/review', { change, value, proof })
        return api(page, url, 'vault/apply', { change, value, token })
      }
      for (const m of available) {
        const cred = await use({ action: 'create', name: m.id, purpose: 'model' }, key)
        await use({ action: 'attach', id: cred.id, revision: cred.revision, kind: 'connection', memberId: user.id, target: m.target })
      }
      await page.goto(url + '/console/ai')
      await field(page, '本轮问题').fill('如何确认失败原因？')
      const [response] = await Promise.all([
        page.waitForResponse(r => r.url() === url + '/api/v1/ai/ask'),
        button(page, '发送问题').click(),
      ])
      assert.equal(response.status(), 200)
      const turn = await response.json()
      assert.equal(turn.state, 'answered')
      assert.deepEqual(turn.attempts.map(a => a.state), ['quota', 'ok'])
      const label = '第 1 轮 · 已回答'
      await text(page, label).waitFor()
      assert.deepEqual(calls, ['/first', '/backup'])
      await text(page, '核对运行记录 [已脱敏]').waitFor()
      await field(page, '本轮问题').fill('再核对一次')
      await button(page, '发送问题').click()
      await text(page, '第 2 轮 · 模型拒绝访问，请核对授权').waitFor()
      assert.deepEqual(calls, ['/first', '/backup', '/first'])
      await noOverflow(page)
      const session = await api(page, url, 'ai/session', { id: '' })
      assert.ok(!JSON.stringify(session).includes(key) && !JSON.stringify(session).includes('hidden'))
      await runtime.restart()
      await page.reload()
      await button(page, '读取最近会话').click()
      await text(page, label).waitFor()
      await page.getByRole('link', { name: '查看已有执行图' }).click()
      await page.getByRole('heading', { name: '执行图', exact: true }).waitFor()
      await checkModelDock(page, url, calls)
      await page.close()
      await admin.close()
      console.log('Model authorization, session recovery and manual fallback passed')
    }, run => run('setup-code'), 'ai', { agent: { node: process.execPath, models, ca: join(root, 'server.pem') } })
  } finally {
    if (server?.listening) await new Promise(resolve => server.close(resolve))
    rmSync(root, { recursive: true, force: true })
  }
}
