import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { createServer } from 'node:net'
import { join } from 'node:path'
import { launch, withHost } from './runtime.mjs'
import { api, button, enable, field, noOverflow, settledDialog, text } from './live.mjs'

const browser = await launch()
const reject = createServer(socket => socket.destroy())
try {
  await new Promise(resolve => reject.listen(0, '127.0.0.1', resolve))
  await withHost('dist-mqtt', async (url, _, runtime) => {
    const page = await browser.newPage({ viewport: { width: 320, height: 780 } })
    page.setDefaultTimeout(12000)
    const errors = []
    page.on('pageerror', e => errors.push(e.name))
    const password = readFileSync(join(runtime.root, 'db', 'initial-root-password.txt'), 'utf8').trim()
    await api(page, url, 'login', { space: 'default', handle: 'root', password })
    await api(page, url, 'me/password/skip', {})
    await enable(page, url, 'catalog', 'nodes', 'identity', 'mqtt')
    await page.goto(url + '/console/devices')
    await button(page, 'MQTT 接入').click()
    const dialog = await settledDialog(page)
    await button(dialog, '配置消息代理').click()
    const test = button(dialog, '试连并核对影响')
    const target = field(dialog, 'MQTT 代理地址')
    await target.fill('mqtt://127.0.0.1:1883')
    await field(dialog, 'MQTT 账号').fill('fixture')
    await field(dialog, 'MQTT 密码').fill('fixture-secret')
    assert.ok(await test.isDisabled())
    await target.fill('mqtts://127.0.0.1:' + reject.address().port)
    const response = page.waitForResponse('**/api/v1/mqtt/test')
    await test.click()
    const out = await (await response).json()
    assert.equal(out.trial, 'unreachable')
    assert.equal(out.current.source, 'disabled')
    assert.ok(!JSON.stringify(out).includes('fixture-secret'))
    await text(dialog, '当前连接和配置未切换。').waitFor()
    await noOverflow(page)
    await button(dialog, '取消变更').click()
    await button(dialog, '配置消息代理').click()
    assert.equal(await field(dialog, 'MQTT 密码').inputValue(), '')
    assert.deepEqual(errors, [])
    console.log('Fresh MQTT console, TLS-only validation, failed probe isolation and 320px dialog passed')
  }, undefined, 'mqtt')
} finally {
  reject.close()
  await browser.close()
}
