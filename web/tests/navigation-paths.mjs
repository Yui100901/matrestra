import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { button, field, noOverflow, text } from './live.mjs'
import { domains, pages } from './menu-layout.mjs'
import { fixtures, paths } from './navigation-cases.mjs'
import { homeReturn } from './navigation-return.mjs'

const nav = page => page.getByRole('navigation', { name: '功能导航' })
const choice = (page, label) => nav(page).getByRole('link', { name: label, exact: true })
const drawer = page => page.getByRole('dialog', { name: 'Matrestra' })
const compact = page => page.viewportSize().width < 1001

async function rendered(page, label) {
  if (label === '执行图' && new URL(page.url()).searchParams.has('graph')) {
    await page.getByRole('heading', { level: 1, name: /^执行图 · 草稿修订/ }).waitFor()
    assert.equal(await field(page, '执行图名称').inputValue(), '独立演练')
  } else {
    await page.getByRole('heading', { level: 1, name: label, exact: true }).waitFor()
  }
  assert.equal(await page.title(), label + ' · Matrestra')
  await noOverflow(page)
}

// Exercise target selection as well as the location bar. Some legacy
// bookmarks open an editor, a selected row or an embedded detail panel.
async function bookmarkReady(page, { id, label }) {
  if (id === 'projects') {
    await page.getByRole('heading', { level: 1, name: '复测项目', exact: true }).waitFor()
    assert.equal(await page.title(), label + ' · Matrestra')
  } else await rendered(page, label)
  const contents = {
    nodes: '门厅样本', 'node-types': '设备', servers: '服务器分组', 'node-groups': '待独立审批', devices: '门厅样本', actions: '门厅样本',
    projects: '复测项目', scenes: '复测项目', containers: '复测项目', images: '复测项目',
    services: '独立监控', products: '复测产品', licenses: '复测产品', grants: '复测成员', effective: '复测成员',
    'grant-groups': '只读成员组', audit: '门厅样本',
  }
  if (contents[id]) await page.locator('main').getByText(contents[id]).filter({ visible: true }).first().waitFor()
  if (id === 'ops') {
    await text(page, '指定方案当前不可见').waitFor()
    await button(page, '显示全部方案').waitFor()
  }
  if (id === 'modules') {
    const item = page.locator('main [role=group][aria-current=true]')
    await text(item, 'MATRESTRA_GIT_SOURCES').waitFor()
  }
  if (id === 'ai') await page.getByRole('button', { name: '提案与复核', pressed: true }).waitFor()
  if (id === 'telemetry') await page.getByRole('button', { name: '历史样本', pressed: true }).waitFor()
  await noOverflow(page)
}

async function open(page) {
  if (compact(page)) {
    await button(page, '打开导航').press('Enter')
    await drawer(page).waitFor()
  }
  await nav(page).waitFor()
}

async function visit(page, url, item) {
  const { id, label, path, personal, bookmark } = item
  await open(page)
  const search = field(nav(page), '查找菜单')
  await search.fill(label)
  const link = choice(page, label)
  assert.equal(await link.getAttribute('href'), path)
  await noOverflow(page)
  await search.press('Enter')
  await drawer(page).waitFor({ state: 'hidden' })
  await rendered(page, label)
  assert.equal(new URL(page.url()).pathname, path)

  // Start a fresh document from a saved deep link, then copy its complete
  // address to another tab. No history state or SPA selection is shared.
  const address = url + bookmark
  await page.goto(address)
  await bookmarkReady(page, item)
  assert.equal(page.url(), address)
  const copy = await page.context().newPage()
  try {
    await copy.goto(page.url())
    await bookmarkReady(copy, item)
    await copy.reload()
    await bookmarkReady(copy, item)
    assert.equal(copy.url(), address)
  } finally {
    await copy.close()
  }

  await open(page)
  const domain = domains.find(([, ...ids]) => ids.includes(id))
  if (personal) assert.equal(await choice(page, label).count(), 0)
  else assert.equal(await choice(page, domain?.[0] ?? label).getAttribute('aria-current'), 'page')
  if (id === 'notifications') assert.equal(await choice(page, '通知与告警').getAttribute('aria-current'), 'page')
  const alternate = id === 'home' ? '任务中心' : '工作台'
  async function confirmLeave() {
    // The legacy kind=device bookmark opens a new, unsaved type editor.
    if (id === 'node-types') await button(page, '放弃并离开').click()
    await rendered(page, alternate)
  }
  await choice(page, alternate).press('Enter')
  await drawer(page).waitFor({ state: 'hidden' })
  await confirmLeave()
  const after = page.url()
  await page.goBack()
  await bookmarkReady(page, item)
  assert.equal(page.url(), address)
  if (id === 'inbox' || id === 'notifications') {
    const selected = pages(page, '通知与告警').locator('[aria-current="page"]')
    assert.deepEqual(await selected.allTextContents(), [id === 'inbox' ? '设备通知' : '运维消息'])
  }
  if (domain) {
    const section = pages(page, domain[0])
    assert.equal(await section.getByRole('link', { name: label, exact: true }).getAttribute('aria-current'), 'page')
    assert.equal(await section.getByRole('link').count(), domain.length - 1)
    const key = domain[0] === '产品与许可' ? 'product' : domain[0] === '容器与镜像' ? 'project' : ''
    if (key) {
      const selected = new URL(address).searchParams.get(key)
      assert.ok(selected)
      for (const link of await section.getByRole('link').all()) {
        const dest = new URL(await link.getAttribute('href'), url)
        assert.deepEqual([...dest.searchParams], [[key, selected]])
      }
    }
  }
  await page.goForward()
  await confirmLeave()
  assert.equal(page.url(), after)
}

const browser = await launch()
try {
  await withHost('dist-complete', async (url, _, runtime) => {
    const admin = await browser.newPage()
    const all = paths(await fixtures(admin, url, runtime))
    const storageState = await admin.context().storageState()
    await admin.close()
    const failures = []
    const subset = process.argv.slice(2)
    const selected = subset.length ? all.filter(p => subset.includes(p.id)) : all
    assert.ok(!subset.length || selected.length === subset.length)
    for (const width of [1440, 390, 320]) {
      const viewport = { width, height: width === 1440 ? 900 : 844 }
      const guest = await browser.newPage({ viewport })
      await guest.goto(url + '/console/status')
      await text(guest, '主服务已就绪').waitFor()
      await noOverflow(guest)
      assert.equal(await button(guest, '账号菜单').count(), 0)
      await open(guest)
      assert.deepEqual(await nav(guest).getByRole('link').allTextContents(), ['服务状态'])
      await noOverflow(guest)
      await guest.close()
      const context = await browser.newContext({ viewport, storageState })
      context.setDefaultTimeout(12000)
      const problems = []
      context.on('page', p => p.on('pageerror', err => problems.push(err.name)))
      context.on('response', res => {
        const path = new URL(res.url()).pathname
        if (path.startsWith('/api/v1/') && res.status() >= 400) problems.push(path + ' ' + res.status())
      })
      const page = await context.newPage()
      await page.goto(url + '/console/home')
      if (width === 320 && selected.some(item => item.id === 'home')) await homeReturn(page, url)
      for (const item of selected) {
        try {
          await visit(page, url, item)
          assert.deepEqual(problems, [])
          console.log('pass', width, item.id)
        } catch (err) {
          failures.push([width, item.id])
          console.error('fail', width, item.id, err.message.slice(0, 340), problems)
          await page.goto(url + '/console/home')
        }
        problems.length = 0
      }
      await context.close()
    }
    assert.deepEqual(failures, [])
    console.log('Legacy names, keyboard, direct URL, copy, refresh, history and public readiness passed')
  }, undefined, 'complete', { devices: true, monitorLoopback: true })
} finally { await browser.close() }
