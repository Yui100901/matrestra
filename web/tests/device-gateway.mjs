import assert from 'node:assert/strict'
import { once } from 'node:events'
import { createServer } from 'node:https'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { certificate, launch, openssl, withHost } from './runtime.mjs'
import { api, button, enable, field, noOverflow } from './live.mjs'

const browser = await launch()
try {
  await withHost(process.env.MATRESTRA_WEB_DIST || 'dist-complete', async (url, _, { root }) => {
    const cert = certificate(root)
    openssl(root, ['req', '-x509', '-newkey', 'ed25519', '-nodes', '-days', '1', '-subj', '/CN=device-gateway-client',
      '-addext', 'extendedKeyUsage=clientAuth', '-keyout', 'client.key', '-out', 'client.pem'])
    const messages = []
    const gateway = createServer({ cert, key: readFileSync(join(root, 'server.key')), ca: readFileSync(join(root, 'client.pem')),
      minVersion: 'TLSv1.3', requestCert: true, rejectUnauthorized: true }, (req, res) => {
      messages.push([req.method, req.url, req.socket.authorized])
      res.writeHead(204); res.end()
    })
    gateway.listen(0, '127.0.0.1')
    await once(gateway, 'listening')
    try {
      const page = await browser.newPage({ viewport: { width: 320, height: 840 } })
      page.setDefaultTimeout(12000)
      const errors = []
      page.on('pageerror', e => errors.push(e.message))
      const password = readFileSync(join(root, 'db', 'initial-root-password.txt'), 'utf8').trim()
      await api(page, url, 'login', { space: 'default', handle: 'root', password })
      await enable(page, url, 'catalog', 'nodes', 'identity', 'actions', 'batches')
      await page.goto(url + '/console/actions')
      const open = page.getByRole('button', { name: /设备网关$/ })
      const skip = button(page, '跳过并进入工作台')
      await skip.or(open).first().waitFor()
      if (await skip.isVisible()) {
        await skip.click()
        await page.waitForURL('**/console/home')
        await page.goto(url + '/console/actions')
      }
      await open.click()
      const dialog = page.getByRole('dialog', { name: /设备网关/ })
      const click = name => button(dialog, name).click()
      await click('添加网关')
      const address = '127.0.0.1:' + gateway.address().port
      await field(dialog, '网关地址').fill(address)
      await field(dialog, '网关凭据名称').fill('站点 A')
      const upload = (label, file) => field(dialog, label).setInputFiles(join(root, file))
      await upload('网关 CA 证书', 'server.pem')
      await upload('客户端证书', 'client.pem')
      await upload('客户端私钥', 'server.key')
      await click('测试连接')
      await dialog.getByText(/客户端证书与私钥不匹配/).waitFor()
      assert.equal(messages.length, 0)
      await upload('客户端私钥', 'client.key')
      await click('测试连接')
      await dialog.getByText(/双向 TLS 验证成功/).waitFor()
      assert.equal((await api(page, url, 'actions/gateways')).items.length, 0)
      await click('验证并启用')
      await dialog.getByText('https://' + address, { exact: true }).waitFor()
      await noOverflow(page)
      const list = await api(page, url, 'actions/gateways')
      assert.equal(list.items[0].trustId, list.trusts[0].id)
      assert.doesNotMatch(JSON.stringify(list), /PRIVATE KEY|CERTIFICATE|privateKey/)
      assert.deepEqual(messages, [['OPTIONS', '*', true], ['OPTIONS', '*', true]])
      await page.goto(url + '/console/batches?view=compose')
      await open.click()
      await click('撤销网关')
      await button(page.getByRole('dialog', { name: '撤销网关', exact: true }), '确认执行').click()
      await dialog.getByText('已撤销', { exact: true }).waitFor()
      await dialog.getByText(/空间凭据 · 1/).click()
      await click('删除凭据')
      await button(page.getByRole('dialog', { name: '删除未使用的凭据' }), '确认执行').click()
      await dialog.getByText('已删除未使用的凭据。').waitFor()
      assert.equal((await api(page, url, 'actions/gateways')).trusts.length, 0)
      assert.deepEqual(errors, [])
      console.log('Device gateway mTLS probe, credentials, action and batch console, revocation and forgetting passed')
    } finally {
      gateway.close()
      await once(gateway, 'close')
    }
  }, undefined, 'complete')
} finally {
  await browser.close()
}
