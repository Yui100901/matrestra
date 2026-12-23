import assert from 'node:assert/strict'
import { performance } from 'node:perf_hooks'

const button = (page, name) => page.getByRole('button', { name, exact: true })
const text = (page, label) => page.getByText(label, { exact: true })
async function link(page, label) {
  const nav = button(page, '打开导航')
  if (await nav.isVisible()) await nav.click()
  await page.getByRole('link', { name: label }).click()
}

async function roles(page, url) {
  await page.goto(url + '/console/roles?fault=conflict')
  const search = page.getByRole('textbox', { name: '搜索权限' })
  await search.fill('日志')
  const group = page.getByRole('checkbox', { name: '项目协作' })
  assert.ok(await group.evaluate(el => el.indeterminate))
  assert.ok(await group.isDisabled(), 'search cannot grant hidden permissions')
  await search.fill('')
  const leaf = page.getByRole('checkbox', { name: '导出日志' })
  await leaf.focus()
  await page.keyboard.press('Space')
  assert.ok(await leaf.isChecked())
  const select = (label, ...keys) => {
    const box = page.getByRole('combobox', { name: label })
    return keys.reduce(async (prior, key) => { await prior; await box.press(key) }, box.focus())
  }
  await select('项目', 'Enter', 'ArrowDown', 'Enter')
  const submit = button(page, '预览授权')
  assert.ok(await submit.isDisabled(), 'stale scope')
  assert.ok(await page.getByRole('combobox', { name: '节点' }).isDisabled())
  await select('环境', 'Enter', 'Enter')
  await select('节点', 'Enter', 'Enter')
  await submit.press('Enter')
  const dialog = page.getByRole('dialog')
  await text(dialog, '青山计划 / 测试环境 / B-TST-01').waitFor()
  await text(dialog, '高风险授权，请复核权限和目标节点').waitFor()
  await page.keyboard.press('Escape')
  await dialog.waitFor({ state: 'hidden' })
  await page.waitForFunction(() => document.activeElement?.textContent === '预览授权')
  await page.keyboard.press('Enter')
  await button(dialog, '确认授权').press('Enter')
  await text(page, '修订已变化，已保留输入，请核对后重试').waitFor()
  assert.ok(await leaf.isChecked())
  await text(page, '交付协作员 · 修订 7').waitFor()
  await submit.press('Enter')
  await button(dialog, '确认授权').press('Enter')
  await text(page, '交付协作员 · 修订 8').waitFor()
}

export async function licenses(page, url, live = false) {
  await page.goto(url + '/console/licenses?fault=conflict' + (live ? '&access=live' : ''))
  const search = page.getByRole('textbox', { name: '搜索许可' })
  await text(page, '共 2000 项').waitFor()
  assert.equal(await page.locator('tbody tr').count(), 10)
  const start = performance.now()
  await search.fill('LAB-LIC-12000')
  await text(page, 'LAB-LIC-12000').waitFor()
  console.log('Filtered 2,000 rows to the last item in', Math.round(performance.now() - start), 'ms')
  await search.fill('LAB-LIC-10001')
  await text(page, 'LAB-LIC-10001').waitFor()
  await button(page, '续期').tap()
  const dialog = page.getByRole('dialog')
  await text(dialog, '2026-09-18').waitFor()
  const date = dialog.locator('#until')
  const submit = button(dialog, '确认续期')
  for (const invalid of ['2026-09-18', '2026-08-01', '2027-02-29', '']) {
    await date.fill(invalid)
    await text(dialog, '新截止日须晚于当前截止日和样板日期').waitFor()
    assert.ok(await submit.isDisabled())
  }
  await date.fill('2027-04-11')
  await submit.tap()
  await text(dialog, '修订已变化，本次未续期，请核对后重试').waitFor()
  assert.equal(await date.inputValue(), '2027-04-11')
  await text(page.locator('tbody'), '2026-09-18').waitFor()
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true)
  await submit.tap()
  await dialog.waitFor({ state: 'hidden' })
  await text(page.locator('tbody'), '2027-04-11').waitFor()
  await text(page.locator('tbody'), '有效').waitFor()
  await button(page, '续期').tap()
  await text(dialog, '2027-04-11').waitFor()
  await button(dialog, '取消').tap()
}

export async function graph(page, url, live = false) {
  await page.goto(url + '/console/graph' + (live ? '?access=live' : ''))
  if (live) await text(page, '已保存').waitFor()
  await button(page, '放大画布').click()
  await text(page, '110%').waitFor()
  await button(page, '还原画布').click()
  await page.getByRole('button', { name: /通知值班组/ }).click()
  const name = page.locator('#node-name')
  assert.equal(await name.inputValue(), '通知值班组')
  await name.fill('')
  assert.ok(await button(page, '保存执行图').isDisabled())
  await name.fill('验证通知')
  await link(page, '角色权限')
  await button(page, '继续编辑').click()
  assert.equal(await name.inputValue(), '验证通知')
  await button(page, '保存执行图').click()
  await text(page, '已保存').waitFor()
  await link(page, '软件许可')
  await text(page, '共 2000 项').waitFor()
  await link(page, '执行图')
  await text(page, '验证通知').waitFor()
}

export async function flows(page, url) {
  await page.setViewportSize({ width: 320, height: 740 })
  await roles(page, url)
  console.log('U1 keyboard grant, scope cascade, stale revision and focus passed')
  const touch = await page.context().browser().newPage({
    hasTouch: true, viewport: { width: 320, height: 740 }, reducedMotion: 'reduce',
  })
  try {
    const errors = []
    touch.on('pageerror', error => errors.push(error.message))
    touch.on('response', response => { if (response.status() >= 400) errors.push(response.status()) })
    await licenses(touch, url)
    assert.ok(await touch.evaluate(() => navigator.maxTouchPoints > 0))
    assert.deepEqual(errors, [])
  } finally {
    await touch.close()
  }
  console.log('U2 touch renewal, invalid dates and revision conflict passed')
  await page.setViewportSize({ width: 1280, height: 820 })
  await graph(page, url)
  console.log('U3 graph properties, zoom, dirty navigation and persistence passed')
}
