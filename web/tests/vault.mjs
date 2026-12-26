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

// The vault administrator has no consumer-module configuration or read permissions.
async function targetTemplates(page, url, manager) {
  const samples = [secret(), secret()]
  for (const [purpose, name, value] of [['delivery', '交付模板', samples[0]], ['integration', '集成模板', samples[1]]]) {
    const change = { action: 'create', purpose, name }
    const { token } = await api(page, url, 'vault/review', { change, value, proof: { password: manager.password } })
    await api(page, url, 'vault/apply', { change, value, token })
  }
  await page.reload()
  const open = () => text(page, '按格式填写目标').click()
  const attach = page.getByRole('dialog', { name: '分配引用', exact: true })
  const cancel = async changed => {
    await button(attach, '取消编辑').click()
    if (changed) {
      const leave = page.getByRole('dialog', { name: '离开前处理未保存的修改' })
      await button(leave, '放弃编辑').click()
      await leave.waitFor({ state: 'hidden' })
    }
    await attach.waitFor({ state: 'hidden' })
  }
  const target = field(page, '目标标识')
  const fill = button(page, '填入目标标识')
  const id = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ'
  const pick = async value => {
    await text(page, value).waitFor()
    await noOverflow(page)
    await fill.click()
    assert.equal(await target.inputValue(), value)
  }
  const delivery = button(page.getByRole('group', { name: '交付模板' }), '分配引用')
  await delivery.click()
  await cancel(false)
  await delivery.click()
  await open()
  await field(page, '来源别名').fill('https://example.org')
  assert.ok(await fill.isDisabled())
  await field(page, '来源别名').fill('origin_2')
  await pick('git.origin_2')
  await choose(page, '任务模板', '构建配置')
  const build = field(page, '构建配置编号')
  await build.waitFor()
  assert.equal(await target.inputValue(), '')
  await build.fill(id)
  await pick('build.' + id)
  await choose(page, '使用方', '连接')
  await open()
  const registry = field(page, '仓库标识')
  await registry.waitFor()
  assert.equal(await target.inputValue(), '')
  await registry.fill('team-a')
  await pick('registry.team-a')
  await cancel(true)
  await button(page.getByRole('group', { name: '集成模板' }), '分配引用').click()
  await open()
  await field(page, '项目编号').fill(id)
  await field(page, '仓库别名').fill('main')
  await pick('hook.' + id + '.main')
  await choose(page, '使用方', '连接')
  await open()
  await field(page, 'SMTP 主机名').fill('127.0.0.1')
  assert.ok(await fill.isDisabled())
  await field(page, 'SMTP 主机名').fill('Mail.Example.ORG')
  await pick('smtp.mail.example.org.465')
  await choose(page, '发信端口', '587 · STARTTLS')
  await pick('smtp.mail.example.org.587')
  await target.fill('manual-target')
  await field(page, 'SMTP 主机名').fill('')
  assert.equal(await target.inputValue(), 'manual-target')
  await cancel(true)
  return samples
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
    await text(editor, '第 1 步核对名称与用途，第 2 步在身份复核窗口中输入密文并加密保存。').waitFor()
    assert.equal(await field(editor, '新凭据内容').count(), 0)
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
    const samples = await targetTemplates(editor, url, manager)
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
    for (const item of [value, rotated, manager.password, user.password, seed, ...samples]) {
      assert.ok(!evidence.some(body => body.includes(item)), 'sensitive data escaped its input')
    }
    assert.deepEqual(problems, [])
    console.log('Authenticator setup, vault cancellation, target templates, role isolation, pinned use, rotation and safe browser projections passed')
  }, run => run('setup-code'), 'resources')
} finally {
  await browser.close()
}
