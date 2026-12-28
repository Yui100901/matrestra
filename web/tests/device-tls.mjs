import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { get } from 'node:https'
import { join } from 'node:path'
import { addresses, certificate, launch, withHost } from './runtime.mjs'
import { api, button, enable, field, noOverflow, settledDialog, text } from './live.mjs'

const browser = await launch()
try {
  await withHost('dist-sensors', async (url, _, runtime) => {
    const page = await browser.newPage({ viewport: { width: 320, height: 800 } })
    page.setDefaultTimeout(15000)
    const errors = []
    page.on('pageerror', e => errors.push(e.name))
    const password = readFileSync(join(runtime.root, 'db', 'initial-root-password.txt'), 'utf8').trim()
    await api(page, url, 'login', { space: 'default', handle: 'root', password })
    await api(page, url, 'me/password/skip', {})
    await enable(page, url, 'catalog', 'nodes', 'identity', 'https')
    const [listen] = await addresses(1)
    const ca = certificate(runtime.root)
    await page.goto(url + '/console/devices')
    await button(page, 'HTTPS / WSS 接入').click()
    const dialog = await settledDialog(page)
    await button(dialog, '配置监听与证书').click()
    const address = field(dialog, '设备监听地址')
    await address.fill(new URL(url).host)
    await field(dialog, '设备证书文件').setInputFiles(join(runtime.root, 'server.pem'))
    await field(dialog, '设备私钥文件').setInputFiles(join(runtime.root, 'server.key'))
    await button(dialog, '检查证书与监听').click()
    await text(dialog, '当前配置与监听保持不变。').waitFor()
    await address.fill(listen)
    const [trial] = await Promise.all([
      page.waitForResponse('**/device-tls/test'),
      button(dialog, '检查证书与监听').click(),
    ])
    const out = await trial.json()
    assert.equal(out.trial, 'verified')
    assert.equal(out.candidate.serverName, '127.0.0.1')
    assert.ok(!JSON.stringify(out).includes('PRIVATE KEY'))
    await noOverflow(page)
    const [apply] = await Promise.all([
      page.waitForResponse('**/device-tls/apply'),
      button(dialog, '确认切换设备监听').click(),
    ])
    assert.deepEqual(Object.keys(apply.request().postDataJSON()).sort(), ['revision', 'token'])
    await text(dialog, '正在监听').waitFor()
    const status = await new Promise((resolve, reject) => {
      get('https://' + listen + '/api/v1/device-tls', { ca, agent: false }, res => {
        res.resume()
        resolve(res.statusCode)
      }).on('error', reject)
    })
    assert.equal(status, 404)
    await button(dialog, '回退至上一版').click()
    await button(dialog, '检查证书与监听').click()
    await button(dialog, '确认切换设备监听').click()
    await text(dialog, '未监听').waitFor()
    assert.equal((await api(page, url, 'device-tls')).revision, 2)
    assert.deepEqual(errors, [])
    console.log('Device TLS registration, port conflict, private PEM handling, isolated listener and rollback passed')
  }, undefined, 'sensors')
} finally {
  await browser.close()
}
