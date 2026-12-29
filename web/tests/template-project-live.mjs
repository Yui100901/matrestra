import assert from 'node:assert/strict'
import { launch } from './runtime.mjs'
import { api, button, noOverflow, settledMenu } from './live.mjs'

const { TEST_TEMPLATE_URL: url, TEST_TEMPLATE_LOGIN: password, TEST_TEMPLATE_PROJECT: target,
  TEST_TEMPLATE_CHAIN: chain, TEST_TEMPLATE_ORIGIN: source } = process.env
assert.ok(new URL(url).hostname === '127.0.0.1' && password && target && chain && source)
const browser = await launch()
try {
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } })
  page.setDefaultTimeout(15000)
  const errors = []
  const writes = []
  const responses = []
  page.on('pageerror', e => errors.push(e.name))
  page.on('request', r => {
    const path = new URL(r.url()).pathname
    if (path.endsWith('/engine/detail') && r.postDataJSON()?.id === source) errors.push('source draft fetched')
    if (/\/engine\/(start|publish|save|templates\/append)$/.test(path)) writes.push(path.split('/').at(-1))
  })
  page.on('response', r => {
    const path = new URL(r.url()).pathname
    if (path.includes('/engine/templates/')) {
      responses.push(r.text().then(text => r.status() === 200 && !/private-|oldrepo|product_origin_id|buildOld|shipOld|WEBHOOK|CRON/.test(text)).catch(() => false))
    }
  })
  await api(page, url, 'login', { space: 'east', handle: 'integrator', password })
  await page.goto(url + '/console/projects?project=' + target + '&tab=delivery&panel=chains&chain=' + chain)
  const reuse = page.getByRole('button', { name: /复用项目链$/ })
  await reuse.click()
  const dialog = page.getByRole('dialog', { name: '复用项目链' })
  await dialog.getByRole('combobox', { name: '复用执行链' }).waitFor()

  async function choose(name, match) {
    const select = dialog.getByRole('combobox', { name })
    await select.scrollIntoViewIfNeeded()
    await select.press('Enter')
    const menu = await settledMenu(page, select, String(name))
    const row = menu.locator('.ant-select-item-option:visible:not(.ant-select-item-option-disabled)').filter({ hasText: match })
    await row.first().click()
  }
  // Local reuse stays a reversible editor operation. An unsaved canvas
  // must not become the base of a server-side append.
  await choose('复用执行链', '门户发布')
  await button(dialog, '追加到画布').click()
  await page.getByRole('heading', { name: /有未保存修改/ }).waitFor()
  await reuse.click()
  const cross = dialog.getByText('其他项目', { exact: true })
  await cross.click()
  await dialog.getByText(/请先保存目标草稿/).waitFor()
  assert.ok(await button(dialog, '预览变更').isDisabled())
  assert.equal(responses.length, 0)
  await button(dialog, '取消').click()
  await button(page, '撤销').click()
  await page.getByRole('heading', { name: /有未保存修改/ }).waitFor({ state: 'hidden' })
  await reuse.click()
  await cross.click()
  await choose('来源项目', 'demo')
  await choose('来源执行链或预设', '站点发布预设')
  await choose('来源入口', '入口 2')
  await dialog.getByRole('combobox', { name: '选择部署产物 artifact' }).waitFor()
  await button(dialog, '刷新并清空选择').click()
  await dialog.getByRole('combobox', { name: '来源入口' }).waitFor({ state: 'hidden' })
  await choose('来源项目', 'demo')
  await choose('来源执行链或预设', '站点发布预设')
  await choose('来源入口', '入口 1')
  const preview = button(dialog, '预览变更')
  assert.ok(await preview.isDisabled())
  await dialog.getByText('待绑定 5 项', { exact: true }).waitFor()
  const locate = button(dialog, '定位待绑定项')
  await locate.click()
  const pending = dialog.getByRole('group', { name: /^步骤 / }).first()
  assert.ok(await pending.evaluate(e => e.contains(document.activeElement)))
  assert.ok(await dialog.getByRole('combobox', { name: /构建产物/ }).isDisabled())
  assert.deepEqual(writes, [])
  await choose(/构建配置与服务器/, '门户构建')
  await dialog.getByText('待绑定 4 项', { exact: true }).waitFor()
  assert.ok(await dialog.getByRole('combobox', { name: /构建产物/ }).isEnabled())
  await choose('选择仓库提交 repository', 'app')
  await choose(/部署服务与服务器/, '门户实例')
  await choose(/构建产物/, 'portal')
  await choose(/变量集合/, '门户变量')
  await dialog.getByText('已完成全部绑定', { exact: true }).waitFor()
  assert.equal(await locate.count(), 0)
  await preview.click()
  const apply = button(dialog, '确认追加并保存草稿')
  await apply.waitFor()
  for (const text of ['门户构建', '门户实例', '门户变量', 'APP_CHANNEL', '仓库锁定版本', '新增 4 个节点']) {
    assert.ok((await dialog.textContent()).includes(text), text)
  }
  await noOverflow(page)
  await button(dialog, '返回修改绑定').click()
  assert.deepEqual(writes, [])
  await preview.click()
  await apply.click()
  await dialog.waitFor({ state: 'hidden' })
  await page.getByText(/已保存草稿修订 2/).waitFor()
  assert.deepEqual(writes, ['append'])
  assert.ok(responses.length >= 4 && (await Promise.all(responses)).every(Boolean))
  await page.reload()
  await page.getByRole('heading', { name: /执行图 · 草稿修订 2/ }).waitFor()
  await reuse.click()
  await dialog.getByRole('combobox', { name: '复用执行链' }).waitFor()
  await button(dialog, '取消').click()
  await noOverflow(page)
  assert.deepEqual(errors, [])
  console.log('Desktop cross-project entry binding, preview, paused draft append, reload and local reuse passed')
} finally {
  await browser.close()
}
