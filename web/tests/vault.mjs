import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { launch, withHost } from './runtime.mjs'
import { api, apply, assign, bootstrap, button, choose, enable, field, member, noOverflow, secret, text, verify } from './live.mjs'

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
    await caller.goto(url + '/console/vault')
    await text(caller, '没有访问权限').waitFor()
    await api(caller, url, 'vault', undefined, 403)
    await editor.goto(url + '/console/vault')
    const dialog = editor.getByRole('dialog')
    await button(editor, '新建凭据').click()
    const name = '合成连接'
    await field(editor, '凭据名称').fill(name)
    await button(editor, '核对影响').click()
    await field(dialog, '新凭据内容').fill(value)
    await verify(editor, manager.password)
    await noOverflow(editor)
    const cancelled = editor.waitForResponse(r => r.url().endsWith('/me/confirmations/cancel'))
    await button(dialog, '取消').click()
    assert.equal((await cancelled).status(), 200)
    await dialog.waitFor({ state: 'hidden' })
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
    const evidence = await Promise.all(responses)
    for (const page of [caller, editor]) evidence.push(await page.evaluate(() =>
      JSON.stringify([document.documentElement.outerHTML, location.href, localStorage, sessionStorage])))
    for (const item of [value, rotated, manager.password, user.password]) {
      assert.ok(!evidence.some(body => body.includes(item)), 'sensitive data escaped its input')
    }
    assert.deepEqual(problems, [])
    console.log('Vault cancellation, role isolation, pinned use, rotation and safe browser projections passed')
  }, run => run('setup-code'), 'resources')
} finally {
  await browser.close()
}
