import assert from 'node:assert/strict'
import { button, field, noOverflow, text } from './live.mjs'

async function focused(page, control) {
  await control.waitFor()
  await page.waitForFunction(el => {
    const rect = el.getBoundingClientRect()
    return document.activeElement === el && el.tabIndex === 0 &&
      rect.height > 0 && rect.top >= 0 && rect.bottom <= innerHeight + 1
  }, await control.elementHandle())
}

export async function homeReturn(page, url) {
  const viewport = page.viewportSize()
  await page.setViewportSize({ width: 320, height: 500 })
  const sessions = button(page, '检查登录会话')
  const modules = page.getByRole('link', { name: '查看模块状态', exact: true })
  const home = button(page, '返回工作台')
  await modules.waitFor()
  for (const [control, target] of [[sessions, 'security'], [modules, 'modules']]) {
    await control.scrollIntoViewIfNeeded()
    await control.focus()
    assert.ok(await page.evaluate(() => scrollY > 0))
    await control.press('Enter')
    await page.waitForURL(url + '/console/' + target)
    await home.press('Enter')
    await modules.waitFor()
    await focused(page, control)
  }

  // Do not take focus back when the summary finishes after the user moved on.
  await modules.press('Enter')
  await page.waitForURL(url + '/console/modules')
  await page.getByRole('heading', { level: 1, name: '模块管理', exact: true }).waitFor()
  const { promise, resolve } = Promise.withResolvers()
  const source = '**/api/v1/modules'
  await page.route(source, async route => { await promise; await route.continue() })
  try {
    await Promise.all([page.waitForRequest(source), home.press('Enter')])
    await sessions.focus()
  } finally {
    resolve()
  }
  await modules.waitFor()
  await page.unroute(source)
  assert.ok(await sessions.evaluate(el => el === document.activeElement))

  await button(page, '核对我的权限').press('Enter')
  const filter = field(page, '筛选有效权限')
  await filter.fill('iam.members')
  await filter.press('Control+k')
  const dialog = page.getByRole('dialog', { name: '全局搜索' })
  const query = field(dialog, '查找资源和功能')
  await field(dialog, '搜索类型').selectOption('menu')
  await query.fill('个人安全')
  await text(dialog.locator('[aria-selected=true]'), '个人安全').waitFor()
  await query.press('Enter')
  await page.waitForURL(url + '/console/security')
  await page.goBack()
  await focused(page, filter)
  assert.equal(await filter.inputValue(), 'iam.members')
  await button(page, '返回工作台').press('Enter')
  await focused(page, button(page, '核对我的权限'))
  await noOverflow(page)
  await page.setViewportSize(viewport)
  console.log('Home shortcuts, late metrics and personal filter returned without stealing focus')
}
