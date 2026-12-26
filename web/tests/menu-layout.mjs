import assert from 'node:assert/strict'
import { button, field, noOverflow } from './live.mjs'

const nav = page => page.getByRole('navigation', { name: '功能导航', exact: true })
const link = (page, name) => nav(page).getByRole('link', { name, exact: true })
const search = page => field(nav(page), '查找菜单')
const visible = page => nav(page).getByRole('link').evaluateAll(links => links.map(v => v.pathname.slice(9)))
const titles = ['资源', '设备运行', '项目与交付', '自动化', '监控与运维', '应用与许可', '空间管理']
const top = ['home', 'tasks', 'calendar', 'catalog', 'nodes', 'vault', 'device-overview', 'batches', 'inbox',
  'projects', 'delivery', 'containers', 'engine', 'scenes', 'ai', 'services', 'logs', 'ops', 'clients', 'products',
  'licenses', 'members', 'roles', 'audit', 'modules']

export async function preferences(page, change, confirm = true) {
  await button(page, '账号菜单').press('Enter')
  const choice = page.getByRole('menuitem', { name: '导航布局', exact: true })
  await choice.waitFor()
  await page.keyboard.press('Tab')
  await page.keyboard.press('End')
  await page.waitForFunction(() => document.activeElement?.textContent === '导航布局')
  await page.keyboard.press('Enter')
  const dialog = page.getByRole('dialog', { name: '导航布局' })
  await change(dialog)
  await button(dialog, confirm ? '应用布局' : '取消').press('Enter')
  await dialog.waitFor({ state: 'hidden' })
  await page.waitForFunction(() => document.activeElement?.getAttribute('aria-label') === '账号菜单')
}

// Run on the existing full-permission host, without adding any test-only
// navigation endpoint. The layout control must not reload or reset a form.
export async function checkLayout(page, url) {
  const compact = dialog => button(dialog, '全部精简').click()
  const restore = dialog => button(dialog, '恢复旧版菜单').click()
  assert.deepEqual(await visible(page), top)
  await preferences(page, restore)
  const classic = await visible(page)
  assert.equal(classic.length, 37)
  await preferences(page, compact, false)
  assert.deepEqual(await visible(page), classic)
  await preferences(page, async dialog => {
    await compact(dialog)
    await dialog.getByRole('checkbox', { name: '资源', exact: true }).uncheck()
  })
  assert.deepEqual(await visible(page), [...top.slice(0, 5), 'node-types', 'node-groups', 'ssh', ...top.slice(5)])
  await preferences(page, compact)
  assert.deepEqual(await visible(page), top)
  assert.deepEqual(await nav(page).getByRole('button').evaluateAll(list => list.map(b => b.textContent).filter(Boolean)), titles)
  await page.reload()
  await link(page, '工作台').waitFor()
  assert.deepEqual(await visible(page), top)
  const peers = {
    节点清单: ['node-types', 'node-groups', 'ssh'],
    设备总览: ['devices', 'telemetry', 'actions'],
    项目工作台: ['settings'],
    成员管理: ['spaces'],
    角色管理: ['grants', 'grant-groups', 'delegation', 'effective'],
  }
  for (const [label, expected] of Object.entries(peers)) {
    const toggle = button(nav(page), label + '的相关入口')
    await toggle.press('Enter')
    assert.equal(await toggle.getAttribute('aria-expanded'), 'true')
    assert.deepEqual((await visible(page)).filter(id => !top.includes(id)), expected)
    await toggle.press('Escape')
    assert.equal(await toggle.getAttribute('aria-expanded'), 'false')
  }
  const calendar = link(page, '计划周历')
  const before = await calendar.boundingBox()
  await link(page, '模块管理').scrollIntoViewIfNeeded()
  assert.equal((await calendar.boundingBox()).y, before.y)
  await button(page, '账号菜单').click()
  for (const name of ['我的引用', '个人安全', '我的权限', '邮件通知']) {
    const label = name === '我的引用' ? '我的凭据引用' : name
    await page.getByRole('menuitem', { name: label, exact: true }).waitFor()
  }
  await page.keyboard.press('Escape')
  const more = button(nav(page), '节点清单的相关入口')
  await more.press('Enter')
  const ssh = link(page, 'SSH 主机连接')
  await ssh.focus()
  await page.keyboard.press('Escape')
  assert.equal(await ssh.count(), 0)
  assert.ok(await more.evaluate(el => el === document.activeElement))
  await page.setViewportSize({ width: 390, height: 844 })
  await button(page, '打开导航').press('Enter')
  await more.press('Enter')
  await ssh.press('Escape')
  assert.ok(await more.evaluate(el => el === document.activeElement))
  await page.setViewportSize({ width: 844, height: 320 })
  const last = link(page, '模块管理')
  await last.focus()
  const box = await last.boundingBox()
  const topField = await search(page).boundingBox()
  assert.ok(box.y >= topField.y + topField.height && box.y + box.height <= 320)
  await page.keyboard.press('Escape')
  await page.getByRole('dialog').waitFor({ state: 'hidden' })
  await page.setViewportSize({ width: 1440, height: 900 })
  await more.press('Space')
  await ssh.press('Enter')
  await page.waitForURL(url + '/console/ssh')
  assert.equal(await ssh.getAttribute('aria-current'), 'page')
  assert.equal(await button(page, '返回工作台').count(), 0)
  await search(page).fill('空间管理')
  await search(page).press('Enter')
  await page.waitForURL(url + '/console/spaces')
  for (const alias of ['我的引用', '我的凭据引用']) {
    await search(page).fill(alias)
    assert.equal(await link(page, '我的引用').getAttribute('href'), '/console/references')
  }
  await search(page).press('Escape')
  await link(page, '角色管理').click()
  await button(page, '新建角色').click()
  const draft = field(page, '角色名称')
  await draft.fill('保留此草稿')
  await button(nav(page), '角色管理的相关入口').press('Enter')
  await link(page, '授权记录').press('Enter')
  await button(page, '继续编辑').click()
  await page.waitForFunction(() => document.activeElement?.textContent === '授权记录')
  await page.setViewportSize({ width: 320, height: 844 })
  await preferences(page, async dialog => {
    await noOverflow(page)
    await restore(dialog)
  })
  assert.equal(await draft.inputValue(), '保留此草稿')
  await button(page, '取消编辑').click()
  await button(page, '打开导航').click()
  assert.deepEqual(await visible(page), classic)
  await page.keyboard.press('Escape')
  await page.getByRole('dialog').waitFor({ state: 'hidden' })
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto(url + '/console/home')
  await link(page, '工作台').waitFor()
  assert.deepEqual(await visible(page), classic)
  console.log('Classic, mixed and compact navigation, aliases, keyboard, active row and 320px rollback passed')
}
