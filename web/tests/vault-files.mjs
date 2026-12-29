import assert from 'node:assert/strict'
import { generateKeyPairSync } from 'node:crypto'
import { api, apply, button, field, noOverflow, secret, settledDialog, text, verify } from './live.mjs'

// Exercise Chromium's file chooser with in-memory test files. Never print a
// request, file name, key or mismatched secret, even on assertion failure.
export async function credentialFiles(page, caller, url, password, readDetailResponses) {
  const key = () => generateKeyPairSync('ed25519').privateKey.export({ type: 'pkcs8', format: 'pem' })
  const first = key()
  const next = key().replaceAll('\n', '\r\n')
  const name = '合成多行连接'
  const filename = secret() + '.pem'
  const prefix = '\uFEFF' + secret() + '密'
  const limit = prefix + ' '.repeat(16384 - Buffer.byteLength(prefix) - 2) + '\r\n'
  const markers = [filename, first.split('\n')[1], next.split('\r\n')[1], prefix.slice(1)]
  const escaped = body => markers.some(marker => body.includes(marker) || body.includes(encodeURIComponent(marker)))
  const calls = []
  const inspections = []
  const responses = []
  const problems = []
  let expected = first
  const trace = request => {
    const path = new URL(request.url()).pathname
    const body = request.postData() ?? ''
    if (escaped(request.url()) || body.includes(filename)) problems.push('file metadata or URL')
    if (path === '/api/v1/me/authenticator') calls.push('authenticator')
    if (!/\/vault\/(apply|review|preview)$/.test(path)) {
      if (escaped(body)) problems.push('unrelated request')
      return
    }
    const action = path.split('/').at(-1)
    const data = request.postDataJSON()
    if (action === 'preview' && data.action === 'inspect') inspections.push(data.id)
    else calls.push(action)
    if (action === 'preview') {
      if ('value' in data || escaped(body)) problems.push('secret in preview')
    } else if (data.value !== expected || escaped(JSON.stringify(data.change)) ||
      (action === 'review') !== ('proof' in data) ||
      action === 'apply' && (data.change.action === 'rotate') !== !!data.token) problems.push('wrong vault payload')
  }
  const response = r => {
    if (r.url().includes('/api/v1/vault')) responses.push(r.text().then(escaped))
  }
  const consoleEntry = message => { if (escaped(message.text())) problems.push('console') }
  const redacted = async () => {
    assert.ok(!escaped(await page.evaluate(() =>
      JSON.stringify([document.documentElement.outerHTML, location.href, history.state, localStorage, sessionStorage]))))
    assert.deepEqual(problems, [])
  }
  const dialog = page.getByRole('dialog')
  const input = field(dialog, '本地凭据文件')
  const choose = async (value, result) => {
    const pending = page.waitForEvent('filechooser')
    await button(dialog, '选择凭据文件').click()
    const picker = await pending
    await picker.setFiles(value === undefined ? [] : { name: filename, mimeType: 'text/plain', buffer: Buffer.from(value) })
    if (result) await dialog.getByText(result).waitFor()
    assert.equal(await input.evaluate(el => el.files.length), 0)
    await redacted()
  }
  const paste = async () => {
    // Isolated event, no access to the system clipboard.
    assert.ok(await field(dialog, '新凭据内容').evaluate(input => {
      const clipboardData = new DataTransfer()
      clipboardData.setData('text/plain', 'first\r\nsecond\n')
      return !input.dispatchEvent(new ClipboardEvent('paste', { bubbles: true, cancelable: true, clipboardData }))
    }))
    await dialog.getByText(/已阻止粘贴/).waitFor()
  }
  const review = async value => {
    expected = value
    const preview = button(dialog, '核对影响')
    assert.ok(await preview.isDisabled())
    await choose(value, /已读取/)
    await preview.click()
    await dialog.getByText(/已固定本地文件内容/).waitFor()
    assert.equal(await field(dialog, '新凭据内容').count(), 0)
    await noOverflow(page)
    await redacted()
  }

  page.on('request', trace)
  page.on('response', response)
  page.on('console', consoleEntry)
  try {
    await button(page, '新建凭据').click()
    await settledDialog(page)
    await field(dialog, '凭据名称').fill(name)
    await paste()
    const save = button(dialog, '保存凭据')
    assert.ok(await save.isDisabled())
    await choose(limit, /已读取 16384 字节/)
    assert.ok(await save.isEnabled())
    await choose(undefined)
    assert.ok(await save.isDisabled())
    await button(dialog, '改为手动输入').click()
    assert.ok(await field(dialog, '新凭据内容').inputValue() === '')
    await button(dialog, '从本地文件读取').click()
    for (const bad of ['', limit + '\n', Buffer.from([0xc3, 0x28])]) {
      await choose(first, /已读取/)
      await choose(bad, /请选择 1 至|无法读取凭据/)
      assert.ok(await save.isDisabled())
    }
    await choose(first, /已读取/)
    await page.evaluate(() => {
      const read = File.prototype.arrayBuffer
      File.prototype.arrayBuffer = async function () {
        File.prototype.arrayBuffer = read
        throw new Error(this.name)
      }
    })
    await choose(next, /无法读取凭据/)
    assert.ok(await save.isDisabled())
    // A delayed result must not repopulate a closed input or overwrite
    // a more recent selection.
    const delayRead = () => page.evaluate(() => {
      const read = File.prototype.arrayBuffer
      File.prototype.arrayBuffer = function () {
        File.prototype.arrayBuffer = read
        return new Promise(resolve => {
          window.finishRead = async () => {
            delete window.finishRead
            resolve(await read.call(this))
            await new Promise(requestAnimationFrame)
          }
        })
      }
    })
    await delayRead()
    await choose(next, /正在本地读取/)
    await button(dialog, '改为手动输入').click()
    await page.evaluate(() => window.finishRead())
    assert.ok(await save.isDisabled())
    assert.ok(await field(dialog, '新凭据内容').inputValue() === '')
    await button(dialog, '从本地文件读取').click()
    await delayRead()
    await choose(next, /正在本地读取/)
    assert.ok(await save.isDisabled())
    await choose(first, /已读取/)
    await page.evaluate(() => window.finishRead())
    await noOverflow(page)
    assert.deepEqual(calls, [])
    await save.click()
    const row = page.getByRole('group', { name, exact: true })
    await row.waitFor()
    assert.deepEqual(calls.splice(0), ['apply'])
    const current = (await api(page, url, 'vault')).find(c => c.name === name)
    const change = { action: 'rotate', id: current.id, revision: current.revision }
    await api(caller, url, 'vault/apply', { change, value: next }, 403)
    assert.deepEqual(inspections, [])
    await row.getByRole('link', { name, exact: true }).click()
    await button(page, '轮换').waitFor()
    assert.deepEqual(inspections, [current.id])
    await button(page, '轮换').click()
    await settledDialog(page)
    await paste()
    assert.deepEqual(calls.splice(0), ['preview', 'authenticator'])
    await review(limit)
    await verify(page, password)
    await redacted()
    const revoked = page.waitForResponse('**/me/confirmations/cancel')
    await button(dialog, '取消').click()
    assert.equal((await revoked).status(), 200)
    await dialog.waitFor({ state: 'hidden' })
    assert.deepEqual(calls.splice(0), ['preview', 'authenticator', 'review'])
    assert.equal((await api(page, url, 'vault')).find(c => c.name === name).version, 1)
    await button(page, '从文件轮换').click()
    await review(next)
    await field(dialog, '当前登录密码').fill(secret())
    await button(dialog, '验证身份').click()
    await page.getByText(/再重新选择凭据文件/).waitFor()
    assert.deepEqual(calls.splice(0), ['preview', 'authenticator', 'review'])
    // Simulate reaching the local expiry deadline on a real ticket.
    await button(page, '从文件轮换').click()
    await review(next)
    await page.route('**/vault/review', async route => {
      const result = await route.fetch()
      const ticket = await result.json()
      await route.fulfill({ response: result, json: { ...ticket, expiresAt: Date.now() - 1 } })
    }, { times: 1 })
    const expired = page.waitForResponse('**/me/confirmations/cancel')
    await field(dialog, '当前登录密码').fill(password)
    await button(dialog, '验证身份').click()
    await page.getByText(/复核已失效，请重新选择凭据文件/).waitFor()
    assert.equal((await expired).status(), 200)
    assert.deepEqual(calls.splice(0), ['preview', 'authenticator', 'review'])
    await button(page, '从文件轮换').click()
    await review(next)
    await apply(page, password)
    await text(page, '轮换凭据成功 · ' + name + ' · v2').waitFor()
    await text(page, 'v2').waitFor()
    await readDetailResponses()
    assert.ok(inspections.length >= 2 && inspections.every(id => id === current.id))
    assert.deepEqual(calls, ['preview', 'authenticator', 'review', 'apply'])
    await redacted()
    assert.ok(!(await Promise.all(responses)).some(Boolean))
    console.log('Vault file creation and rotation, exact UTF-8 bytes, stale reads, cancellation and disclosure checks passed')
  } finally {
    page.off('request', trace)
    page.off('response', response)
    page.off('console', consoleEntry)
  }
}
