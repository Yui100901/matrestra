import assert from 'node:assert/strict'
import { createHmac } from 'node:crypto'
import { readdirSync, readFileSync } from 'node:fs'
import { launch, withHost } from './runtime.mjs'
import { api, apply, assign, bootstrap, button, choose, enable, field, member, noOverflow, secret, text, verify } from './live.mjs'

// Independent RFC 6238 test client for the temporary account only.
function authenticatorCode(seed) {
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'
  assert.ok(/^[A-Z2-7]{32}$/.test(seed), 'unexpected enrollment format')
  const bits = Array.from(seed, char => alphabet.indexOf(char).toString(2).padStart(5, '0')).join('')
  const key = Buffer.from(bits.match(/.{8}/g).map(group => parseInt(group, 2)))
  const timestamp = Buffer.alloc(8)
  timestamp.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000)))
  const mac = createHmac('sha1', key).update(timestamp).digest()
  return String((mac.readUInt32BE(mac[19] & 15) & 0x7fffffff) % 1000000).padStart(6, '0')
}

for (const dir of ['dist', 'dist-resources']) {
  const path = dir + '/assets/'
  const available = readdirSync(path).some(file => readFileSync(path + file).includes('仅在服务器本地执行') ||
    readFileSync(path + file).includes('新凭据内容'))
  assert.equal(available, dir === 'dist-resources')
}
const browser = await launch()
try {
  await withHost('dist-resources', async (url, code) => {
    const admin = await browser.newPage()
    const editor = await browser.newPage({ viewport: { width: 320, height: 840 } })
    const caller = await browser.newPage({ viewport: { width: 390, height: 840 } })
    const problems = []
    const responses = []
    const value = secret()
    const rotated = secret()
    await bootstrap(admin, url, code)
    await enable(admin, url, 'vault')
    const manager = await member(admin, editor, url, 'keys', '凭据管理员')
    const user = await member(admin, caller, url)
    await assign(admin, url, manager.id, '保管', ['vault.manage'])
    await assign(admin, url, user.id, '使用', ['vault.use'])
    for (const page of [caller, editor]) {
      page.setDefaultTimeout(25000)
      page.on('pageerror', e => problems.push(e.name))
      page.on('response', r => {
        if (r.url().includes('/api/v1/vault')) responses.push(r.text().catch(() => { problems.push('response interrupted'); return '' }))
      })
    }
    await caller.goto(url + '/console/references')
    await text(caller, '请联系凭据管理员为你的账号分配目标和用途，再刷新引用。无需传递凭据原文。').waitFor()
    assert.equal(await caller.getByRole('link', { name: '前往凭据管理' }).count(), 0)
    await caller.goto(url + '/console/vault')
    await text(caller, '没有访问权限').waitFor()
    await api(caller, url, 'vault', undefined, 403)
    await editor.goto(url + '/console/vault')
    const dialog = editor.getByRole('dialog')
    await button(editor, '新建凭据').click()
    const name = '合成连接'
    const create = editor.getByRole('dialog', { name: '新建凭据', exact: true })
    assert.ok(await button(create, '核对影响').isDisabled())
    await field(create, '凭据名称').fill(name)
    await noOverflow(editor)
    await button(create, '取消编辑').press('Enter')
    const leave = editor.getByRole('dialog', { name: '离开前处理未保存的修改' })
    await button(leave, '继续编辑').click()
    await leave.waitFor({ state: 'hidden' })
    assert.equal(await field(create, '凭据名称').inputValue(), name)
    await button(create, '核对影响').click()
    await field(dialog, '新凭据内容').fill(value)
    await verify(editor, manager.password)
    await noOverflow(editor)
    const cancelled = editor.waitForResponse(r => r.url().endsWith('/me/confirmations/cancel'))
    await button(dialog, '取消').click()
    assert.equal((await cancelled).status(), 200)
    await editor.getByRole('dialog', { name: '新建凭据 · 核对影响' }).waitFor({ state: 'hidden' })
    await create.waitFor()
    assert.equal(await field(create, '凭据名称').inputValue(), name)
    assert.equal(await field(editor, '新凭据内容').count(), 0)
    assert.deepEqual(await api(editor, url, 'vault'), [])
    await button(editor, '核对影响').click()
    assert.equal(await field(dialog, '新凭据内容').inputValue(), '')
    await field(dialog, '新凭据内容').fill(value)
    await apply(editor, manager.password)
    const row = editor.getByRole('group', { name, exact: true })
    await button(row, '分配引用').click()
    await choose(editor, '使用人', user.displayName + ' · ' + user.id)
    await field(editor, '目标标识').fill('node-A')
    await button(editor, '核对影响').click()
    await apply(editor, manager.password)
    await text(editor, '分配引用成功 · 合成连接 · v1').waitFor()
    await noOverflow(editor)
    await caller.goto(url + '/console/references')
    await button(caller, '检查引用').click()
    await text(caller, '本地检查通过 · node-A · v1').waitFor()
    await noOverflow(caller)
    await button(row, '轮换').click()
    await dialog.getByText('连接 · node-A · 协作成员', { exact: false }).waitFor()
    await field(dialog, '新凭据内容').fill(rotated)
    await apply(editor, manager.password)
    await text(editor, '轮换凭据成功 · 合成连接 · v2').waitFor()
    await button(caller, '检查引用').click()
    await text(caller, '已轮换').waitFor()
    assert.ok(await button(caller, '检查引用').isDisabled())
    await button(row, '暂停').click()
    await apply(editor, manager.password)
    await text(row, '已暂停').waitFor()
    await button(row, '查看影响').click()
    await text(editor, '已轮换').waitFor()
    await editor.goto(url + '/console/security')
    await button(editor, '绑定验证器').click()
    await field(dialog, '验证登录密码').fill(manager.password)
    await button(dialog, '获取配对密钥').click()
    await dialog.locator('code').waitFor()
    await button(dialog, '取消').click()
    await dialog.waitFor({ state: 'hidden' })
    await button(editor, '绑定验证器').click()
    await field(dialog, '验证登录密码').fill(manager.password)
    await button(dialog, '获取配对密钥').click()
    const seed = await dialog.locator('code').innerText()
    await field(dialog, '动态码').fill(authenticatorCode(seed))
    await button(dialog, '确认绑定').click()
    await dialog.waitFor({ state: 'hidden' })
    await button(editor, '停用验证器').waitFor()
    await noOverflow(editor)
    await editor.goto(url + '/console/vault')
    await button(row, '轮换').click()
    await field(dialog, '动态码').waitFor()
    await field(dialog, '新凭据内容').fill(value)
    await field(dialog, '当前登录密码').fill(manager.password)
    assert.ok(await button(dialog, '验证身份').isDisabled())
    await button(dialog, '取消').click()
    await dialog.waitFor({ state: 'hidden' })
    const evidence = await Promise.all(responses)
    for (const page of [caller, editor]) evidence.push(await page.evaluate(() =>
      JSON.stringify([document.documentElement.outerHTML, location.href, localStorage, sessionStorage])))
    for (const item of [value, rotated, manager.password, user.password, seed]) {
      assert.ok(!evidence.some(body => body.includes(item)), 'sensitive data escaped its input')
    }
    assert.deepEqual(problems, [])
    console.log('Authenticator setup, vault cancellation, role isolation, pinned use, rotation and safe browser projections passed')
  }, run => run('setup-code'), 'resources')
} finally {
  await browser.close()
}
