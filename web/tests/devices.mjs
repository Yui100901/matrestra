import assert from 'node:assert/strict'
import { generateKeyPairSync } from 'node:crypto'
import { readFileSync, unlinkSync } from 'node:fs'
import { join } from 'node:path'
import { launch, withHost } from './runtime.mjs'
import { acknowledge, api, assign, bootstrap, box, button, check, enable, field, member, noOverflow, settledDialog, text, verify, identifier, verifyCopy } from './live.mjs'
import { authenticatorCode } from './totp.mjs'

const once = ['/api/v1/devices/preview', '/api/v1/devices/review', '/api/v1/devices/preview', '/api/v1/devices/apply']
function deviceRequests(page) {
  const paths = []
  page.on('request', request => {
    const path = new URL(request.url()).pathname
    if (path === '/api/v1/me/authenticator' || request.method() === 'POST' && path.startsWith('/api/v1/devices/')) paths.push(path)
  })
  return paths
}

const browser = await launch()
try {
  await withHost('dist-resources', async (url, code) => {
    const admin = await browser.newPage()
    const editor = await browser.newPage({ viewport: { width: 320, height: 850 } })
    const viewer = await browser.newPage()
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'identity')
    const writer = await member(admin, editor, url, 'registrar', '登记人员')
    const reader = await member(admin, viewer, url, 'observer', '值班人员')
    await assign(admin, url, writer.id, '接入管理', ['identity.read', 'identity.enroll', 'identity.ban', 'identity.revoke',
      'nodes.types', 'nodes.define', 'nodes.create'])
    await assign(admin, url, reader.id, '接入只读', ['identity.read'])
    await viewer.goto(url + '/console/devices')
    await text(viewer, '请向管理员申请节点登记或导入权限，或请管理员代为登记。').waitFor()
    await text(viewer, '签发注册码需申请对应设备的接入登记权限。').waitFor()
    assert.equal(await viewer.getByRole('link', { name: /登记设备节点|导入设备节点|创建设备类型/ }).count(), 0)
    await editor.goto(url + '/console/devices')
    await editor.getByRole('link', { name: '登记设备节点' }).click()
    await text(editor, '正在登记设备节点。').waitFor()
    await noOverflow(editor)
    const definition = await api(editor, url, 'nodes/types/publish', {
      definition: { name: '设备甲', kind: 'device', schema: { properties: [], events: [], actions: [] } },
    })
    const node = await api(editor, url, 'nodes/save', {
      change: { action: 'create', name: '温控设备', typeId: definition.id, version: 1, endpoints: [] },
    })
    const errors = []
    for (const page of [editor, viewer]) {
      page.on('pageerror', e => errors.push(e.name))
      await page.goto(url + '/console/devices')
      await identifier(page, node.id).waitFor()
      assert.ok(!(await page.locator('main').innerText()).includes(node.id))
      await verifyCopy(page, '复制节点标识', node.id)
      await button(page, '接入详情').click()
    }
    assert.equal(await button(viewer, '签发注册码').count(), 0)
    await text(editor, '待签发注册码').waitFor()
    await text(viewer, '待登记，请联系具备签发权限的成员').waitFor()
    await text(editor, '安装包未提供属性观测').waitFor()
    // The list may arrive after the user has started editing the filters.
    // Hold the real response until the combobox has keyboard focus.
    const gate = Promise.withResolvers()
    await viewer.route('**/api/v1/devices', async route => {
      const response = await route.fetch()
      await gate.promise
      await route.fulfill({ response })
    }, { times: 1 })
    await viewer.goBack()
    await field(viewer, '搜索设备').fill('温控')
    const status = box(viewer, '身份状态')
    await status.press('Enter')
    const option = viewer.locator('.ant-select-dropdown:visible').getByText('未登记', { exact: true })
    await option.waitFor()
    gate.resolve()
    await button(viewer, '接入详情').waitFor()
    await viewer.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
    assert.equal(await status.getAttribute('aria-expanded'), 'true', 'late rows stole focus from the filter')
    await option.click()
    await button(viewer, '接入详情').click()
    await text(viewer, '会话代次').waitFor()
    await button(viewer, '返回设备接入').click()
    await button(viewer, '接入详情').waitFor()
    await viewer.locator('[data-list-row]:focus').waitFor()
    assert.equal(await field(viewer, '搜索设备').inputValue(), '温控')
    await viewer.getByTitle('未登记', { exact: true }).waitFor()
    const pub = generateKeyPairSync('ed25519').publicKey.export({ format: 'jwk' }).x
    const change = { nodeId: node.id, nodeRevision: 1, revision: 0, action: 'enroll', publicKey: pub, minutes: 10, manual: true }
    await api(viewer, url, 'devices/preview', change, 403)
    await button(editor, '签发注册码').click()
    await field(editor, '设备公钥').fill(pub)
    await check(editor, '持有证明后由另一人批准').check()
    await noOverflow(editor)
    await button(editor, '预览接入影响').click()
    const dialog = await verify(editor, writer.password)
    await button(dialog, '确认执行').click()
    const receipt = editor.getByLabel('注册码内容')
    await receipt.waitFor()
    await noOverflow(editor)
    const secret = await receipt.innerText()
    assert.ok(secret.length >= 50, 'expected one-time credential')
    await editor.context().setOffline(true)
    await text(editor, '当前网络已断开').waitFor()
    await receipt.waitFor({ state: 'detached' })
    await editor.context().setOffline(false)
    await button(editor, '重试连接').click()
    await receipt.waitFor()
    assert.ok(await receipt.innerText() === secret, 'reconnect must not issue a second credential')
    await button(editor, '已保存并关闭').click()
    await text(editor, '等待设备使用注册码证明身份').waitFor()
    await receipt.waitFor({ state: 'detached' })
    await text(editor, '待设备证明').waitFor()
    const after = await api(viewer, url, 'devices')
    assert.equal(after[0].manual, true)
    assert.ok(after[0].id)
    await identifier(editor, after[0].id).waitFor()
    await verifyCopy(editor, '复制设备标识', after[0].id)
    assert.equal(after[0].online, false)
    assert.ok(!JSON.stringify(after).includes(secret))
    for (const page of [editor, viewer]) {
      const retained = await page.evaluate(() => JSON.stringify([location.href, localStorage, sessionStorage, document.documentElement.outerHTML]))
      assert.ok(!retained.includes(secret) && !retained.includes(pub), 'credential retained')
    }
    const factor = await api(editor, url, 'me/authenticator/begin', { password: writer.password })
    await api(editor, url, 'me/authenticator/enable', { code: authenticatorCode(factor.secret) })
    const posts = deviceRequests(editor)
    await button(editor, '封禁设备').click()
    const cancel = await settledDialog(editor)
    await text(cancel, '温控设备').waitFor()
    await cancel.getByText(/作废注册码并阻止重新登记/).waitFor()
    await noOverflow(editor)
    await button(cancel, '取消').click()
    await cancel.waitFor({ state: 'hidden' })
    assert.deepEqual(posts.splice(0), ['/api/v1/devices/preview'])
    assert.equal((await api(viewer, url, 'devices'))[0].revision, after[0].revision)
    await button(editor, '封禁设备').click()
    await acknowledge(editor, '/devices/review')
    assert.deepEqual(posts.splice(0), once)
    await text(editor, '已封禁').waitFor()
    assert.equal(await button(editor, '签发注册码').count(), 0)
    await button(editor, '解除封禁').click()
    await acknowledge(editor, '/devices/review')
    assert.deepEqual(posts.splice(0), once)
    await text(editor, '已撤销').waitFor()
    await button(editor, '签发注册码').click()
    await field(editor, '设备公钥').fill(generateKeyPairSync('ed25519').publicKey.export({ format: 'jwk' }).x)
    await button(editor, '预览接入影响').click()
    const renew = await settledDialog(editor)
    await field(renew, '动态码').waitFor()
    await field(renew, '当前登录密码').waitFor()
    await button(renew, '取消').click()
    await renew.waitFor({ state: 'hidden' })
    await button(editor, '取消').click()
    assert.deepEqual(posts, ['/api/v1/devices/preview', '/api/v1/me/authenticator'])
    await noOverflow(editor)
    assert.deepEqual(errors, [])
    console.log('Device admission, restricted viewer, single display, ban, unban and 320 px management passed')
  }, run => run('setup-code'), 'resources')
  await withHost('dist-resources', async (url, _, runtime) => {
    const root = await browser.newPage()
    const file = join(runtime.root, 'db', 'initial-root-password.txt')
    const password = readFileSync(file, 'utf8').trim()
    unlinkSync(file)
    await api(root, url, 'login', { space: 'default', handle: 'root', password })
    await api(root, url, 'me/password/skip', {})
    await enable(root, url, 'catalog', 'nodes', 'identity')
    assert.ok((await api(root, url, 'me')).member.installationRoot)
    const definition = await api(root, url, 'nodes/types/publish', {
      definition: { name: '安装区类型', kind: 'device', schema: { properties: [], events: [], actions: [] } },
    })
    const node = await api(root, url, 'nodes/save', {
      change: { action: 'create', name: '安装区传感器', typeId: definition.id, version: 1, endpoints: [] },
    })
    const publicKey = generateKeyPairSync('ed25519').publicKey.export({ format: 'jwk' }).x
    const change = { action: 'enroll', nodeId: node.id, nodeRevision: node.revision, publicKey, minutes: 10 }
    await api(root, url, 'devices/review', { change }, 403)
    await root.goto(url + '/console/devices?node=' + node.id)
    await button(root, '签发注册码').click()
    await field(root, '设备公钥').fill(publicKey)
    await button(root, '预览接入影响').click()
    const review = await verify(root, password)
    await button(review, '确认执行').click()
    await button(root, '已保存并关闭').click()
    await text(root, '待设备证明').waitFor()

    const factor = await api(root, url, 'me/authenticator/begin', { password })
    await api(root, url, 'me/authenticator/enable', { code: authenticatorCode(factor.secret) })
    const requests = deviceRequests(root)
    await button(root, '撤销身份').click()
    await root.getByRole('dialog').getByText(/作废注册码并解除节点引用/).waitFor()
    await acknowledge(root, '/devices/review')
    await text(root, '已撤销').waitFor()
    assert.deepEqual(requests, once)

    await root.goto('about:blank')
    const west = await api(root, url, 'spaces', { name: '西区', slug: 'west' })
    await api(root, url, 'me/switch', { id: west.id })
    await api(root, url, 'devices/preview', change, 403)
    await api(root, url, 'devices/review', { change }, 403)
    await api(root, url, 'devices/apply', { change }, 403)
    assert.deepEqual(await api(root, url, 'devices'), [])
    console.log('Installation root device issuance, revocation with MFA and cross-space isolation passed')
  }, undefined, 'resources')
} finally {
  await browser.close()
}
