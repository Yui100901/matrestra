import assert from 'node:assert/strict'
import { button, field, noOverflow } from './live.mjs'

const nav = page => page.getByRole('navigation', { name: '功能导航', exact: true })
const link = (page, name) => nav(page).getByRole('link', { name, exact: true })
const search = page => field(nav(page), '查找菜单')
const visible = page => nav(page).getByRole('link').evaluateAll(links => links.map(v => v.pathname.slice(9)))
export const domains = [
  ['节点管理', 'nodes', 'node-types', 'node-groups'],
  ['设备管理', 'device-overview', 'devices', 'telemetry', 'actions'],
  ['容器与镜像', 'containers', 'images'],
  ['产品与许可', 'products', 'licenses'],
  ['系统设置', 'settings', 'modules'],
  ['成员与空间', 'members', 'spaces'],
  ['角色与权限', 'roles', 'grants', 'grant-groups', 'delegation', 'effective'],
]
export const pages = (page, label) => page.getByRole('navigation', { name: label + '页内导航', exact: true })
const titles = ['资源', '设备运行', '项目与交付', '自动化', '监控与运维', '应用与许可', '空间管理']
const top = ['home', 'tasks', 'calendar', 'servers', 'nodes', 'catalog', 'vault', 'device-overview', 'batches',
  'projects', 'containers', 'engine', 'scenes', 'ai', 'services', 'logs', 'ops', 'inbox', 'clients', 'products',
  'members', 'roles', 'audit', 'settings']

export async function checkAccountMenu(page, expected) {
  await button(page, '账号菜单').press('Enter')
  await page.getByRole('menuitem', { name: '个人安全', exact: true }).waitFor()
  assert.deepEqual((await page.getByRole('menuitem').allTextContents()).sort(), expected.toSorted())
  await page.keyboard.press('Escape')
  await page.getByRole('menu').waitFor({ state: 'hidden' })
}

export async function checkLayout(page, url) {
  assert.deepEqual(await visible(page), top)
  // A tab opened before the upgrade can still hold a classic or mixed layout.
  for (const saved of [[], ['resources']]) {
    await page.evaluate(groups => sessionStorage.setItem('matrestra.menu.v1', JSON.stringify(groups)), saved)
    await page.reload()
    await link(page, '工作台').waitFor()
    assert.deepEqual(await visible(page), top)
  }
  assert.deepEqual(await nav(page).getByRole('button').evaluateAll(list => list.map(b => b.textContent).filter(Boolean)), titles)
  await button(nav(page), '收起所有分组').press('Enter')
  assert.deepEqual(await visible(page), top.slice(0, 3))
  await search(page).fill('商业许可')
  await search(page).press('Enter')
  await page.waitForURL(url + '/console/licenses')
  assert.deepEqual(await visible(page), [...top.slice(0, 3), 'clients', 'products'])
  assert.equal(await link(page, '产品与许可').getAttribute('aria-current'), 'page')
  await button(nav(page), '展开所有分组').press('Enter')
  assert.deepEqual(await visible(page), top)
  // Former group names still find authorized tools in their new locations.
  for (const [name, id] of Object.entries({
    日程与任务: 'calendar', 资源与接入: 'devices', 设备与控制: 'scenes',
    项目与运维: 'logs', 应用与许可: 'references', 空间与权限: 'grant-groups',
  })) {
    await search(page).fill(name)
    assert.ok((await visible(page)).includes(id), name)
  }
  await search(page).press('Escape')
  assert.equal(await nav(page).getByRole('button', { name: /的相关入口$/ }).count(), 0)
  for (const [label, ...expected] of domains) {
    const primary = link(page, label)
    await primary.press('Enter')
    await page.waitForURL(url + '/console/' + expected[0])
    const section = pages(page, label)
    assert.deepEqual(await section.getByRole('link').evaluateAll(list => list.map(v => v.pathname.slice(9))), expected)
    const last = section.getByRole('link').last()
    await last.click()
    await page.waitForURL(url + '/console/' + expected.at(-1))
    assert.equal(await last.getAttribute('aria-current'), 'page')
    assert.equal(await primary.getAttribute('aria-current'), 'page')
    await primary.click()
    await page.waitForURL(url + '/console/' + expected[0])
    assert.deepEqual(await visible(page), top)
  }
  const notices = link(page, '通知与告警')
  for (const [query, label, view] of [['SMTP', '发信通道', 'channel'], ['我的邮箱', '我的邮箱', 'email'],
    ['运维消息', '运维消息', 'messages'], ['投递记录', '投递记录', 'history']]) {
    await search(page).fill(query)
    const match = link(page, label)
    assert.equal(await match.getAttribute('href'), '/console/notifications?view=' + view)
    await search(page).press('Enter')
    await page.waitForURL(url + '/console/notifications?view=' + view)
    assert.deepEqual(await pages(page, '通知与告警').locator('[aria-current="page"]').allTextContents(), [label])
  }
  await button(page, '账号菜单').click()
  await page.getByRole('menuitem', { name: '我的邮箱', exact: true }).click()
  await page.waitForURL(url + '/console/notifications?view=email')
  await notices.press('Enter')
  await page.waitForURL(url + '/console/inbox')
  const tabs = pages(page, '通知与告警')
  assert.deepEqual(await tabs.getByRole('link').allTextContents(), ['设备通知', '运维消息', '我的邮箱', '投递记录', '发信通道'])
  for (const [label, suffix] of [
    ['运维消息', '/notifications'], ['我的邮箱', '/notifications?view=email'],
    ['投递记录', '/notifications?view=history'], ['发信通道', '/notifications?view=channel'], ['设备通知', '/inbox'],
  ]) {
    await tabs.getByRole('link', { name: label, exact: true }).click()
    await page.waitForURL(url + '/console' + suffix)
    assert.equal(await notices.getAttribute('aria-current'), 'page')
    assert.deepEqual(await tabs.locator('[aria-current="page"]').allTextContents(), [label])
  }
  const calendar = link(page, '计划周历')
  const before = await calendar.boundingBox()
  await link(page, '系统设置').scrollIntoViewIfNeeded()
  assert.equal((await calendar.boundingBox()).y, before.y)
  await checkAccountMenu(page, ['我的凭据引用', '个人安全', '我的权限', '我的邮箱'])
  await page.setViewportSize({ width: 390, height: 844 })
  await button(page, '打开导航').press('Enter')
  await link(page, '节点管理').press('Enter')
  await page.getByRole('dialog').waitFor({ state: 'hidden' })
  await pages(page, '节点管理').waitFor()
  await noOverflow(page)
  await button(page, '打开导航').press('Enter')
  await link(page, '节点管理').focus()
  await page.setViewportSize({ width: 844, height: 320 })
  const last = link(page, '系统设置')
  await last.focus()
  const box = await last.boundingBox()
  const topField = await search(page).boundingBox()
  assert.ok(box.y >= topField.y + topField.height && box.y + box.height <= 320)
  await page.keyboard.press('Escape')
  await page.getByRole('dialog').waitFor({ state: 'hidden' })
  await page.setViewportSize({ width: 1440, height: 900 })
  const ssh = link(page, '服务器管理')
  await ssh.press('Enter')
  await page.waitForURL(url + '/console/servers')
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
  await link(page, '角色与权限').click()
  await button(page, '新建角色').click()
  const draft = field(page, '角色名称')
  await draft.fill('保留此草稿')
  await pages(page, '角色与权限').getByRole('link', { name: '授权记录', exact: true }).press('Enter')
  await button(page, '继续编辑').click()
  await page.waitForFunction(() => document.activeElement?.textContent === '授权记录')
  await page.keyboard.press('Escape')
  await page.setViewportSize({ width: 320, height: 844 })
  await noOverflow(page)
  assert.equal(await draft.inputValue(), '保留此草稿')
  await button(page, '取消编辑').click()
  await button(page, '打开导航').click()
  await link(page, '工作台').waitFor()
  assert.deepEqual(await visible(page), top)
  await page.keyboard.press('Escape')
  await page.getByRole('dialog').waitFor({ state: 'hidden' })
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto(url + '/console/home')
  await link(page, '工作台').waitFor()
  assert.deepEqual(await visible(page), top)
  console.log('Fixed navigation, account menu, aliases, keyboard, active row and 320px drawer passed')
}
