import assert from 'node:assert/strict'
import { withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, choose, enable, field, member, noOverflow, text } from './live.mjs'
import { addition } from '../src/features/engine/model.ts'

const link = (p, name) => p.getByRole('link', { name, exact: true })
const surface = page => page.getByRole('region', { name: '执行图画布' })
const panel = page => page.getByRole('dialog')
const basePath = '/console/engine'

export async function checkGraphDirectory(browser, tag = 'engine') {
  await withHost('dist-' + tag, async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage()
    const runner = await browser.newPage({ viewport: { width: 320, height: 850 } })
    const errors = []
    for (const tab of [page, runner]) {
      tab.setDefaultTimeout(15000)
      tab.on('pageerror', e => errors.push(e.name))
    }
    await bootstrap(admin, url, code)
    await enable(admin, url, 'engine')
    const author = await member(admin, page, url, 'designer', '编排员')
    await assign(admin, url, author.id, '创建和发布', ['engine.create', 'engine.read', 'engine.edit', 'engine.publish', 'engine.run'])
    const viewer = await member(admin, runner, url, 'runner', '运行员')
    const request = (key, data) => api(page, url, 'engine/' + key, data)
    const draft = addition()
    draft.nodes[0].sources = ['MANUAL']
    draft.nodes[1].x = 2200
    draft.nodes[2].x = 4500
    for (let n = 1; n <= 13; n++) await request('save', { name: '班次 ' + String(n).padStart(2, '0'), draft })
    async function publish(name, previous) {
      const { id, revision } = await request('save', { name, id: previous?.id, revision: previous?.revision, draft })
      const review = await request('preview', { name, id, revision, draft })
      await request('publish', { id, revision, digest: review.plan.digest })
      return { id, revision }
    }
    const first = await publish('班次 14 早班', undefined)
    const old = await request('start', { id: first.id, version: 1, entry: 'start', key: 'first', inputs: [] })
    draft.nodes[1].inputs[1].value = '7'
    const second = await publish('班次 14 晚班', first)
    const id = first.id
    const path = url + basePath
    const overview = path + '?graph=' + id + '&view=overview'
    const events = []
    page.on('request', r => {
      if (r.url().includes('/api/v1/engine')) events.push(new URL(r.url()).pathname.split('/').at(-1))
    })
    const row = page.locator('[data-list-row="' + id + '"]')
    for (const width of [320, 390, 1440]) {
      await page.setViewportSize({ width, height: 850 })
      events.length = 0
      await page.goto(path)
      await text(page, '共 14 个流程').waitFor()
      assert.equal(await surface(page).count(), 0)
      assert.ok(!events.includes('steps') && !events.includes('detail') && !events.includes('history'))
      await field(page, '搜索执行图').fill('班次')
      await page.locator('.ant-pagination-item-2').click()
      await text(row, '最近运行 v1 · 成功').waitFor()
      await noOverflow(page)
      await link(row, '打开执行图').click()
      await text(page, '实例概览').waitFor()
      assert.equal(page.url(), overview)
      assert.equal(await surface(page).count(), 0)
      assert.ok(!events.includes('steps'))
      await button(page, '比较版本').click()
      await choose(page, '对照版本', 'v1 · 修订 1 · 班次 14 早班')
      await choose(page, '目标版本', 'v2 · 修订 2 · 班次 14 晚班')
      await page.locator('summary').filter({ hasText: 'plus' }).click()
      assert.ok((await page.locator('main details[open]').innerText()).includes('"value": "7"'))
      await noOverflow(page)
      await link(page, '查看该次运行').click()
      await text(panel(page), '实际运行 v1 · 草稿修订 1 · 班次 14 早班').waitFor()
      await text(panel(page), 'total = "1"').waitFor()
      assert.equal(await button(page, '手动启动').count(), 0)
      assert.ok(!events.includes('steps'))
      await noOverflow(page)
      await page.goBack()
      await link(page, '编辑画布').click()
      await button(surface(page), '节点 end').waitFor()
      await page.waitForFunction(() => {
        const area = document.querySelector('[aria-label="执行图画布"]').getBoundingClientRect()
        const boxes = [...document.querySelectorAll('button[data-kind]')].map(el => el.getBoundingClientRect())
        return boxes.length === 3 && boxes.every(r => r.left > area.left && r.right < area.right &&
          r.top > area.top && r.bottom < area.bottom - 60)
      })
      await noOverflow(page)
      await page.goBack()
      await text(page, '实例概览').waitFor()
      await button(page, '返回执行图').click()
      await row.waitFor()
      assert.equal(await field(page, '搜索执行图').inputValue(), '班次')
      assert.ok(await row.evaluate(el => el === document.activeElement))
      await choose(page, '筛选执行图', '已发布')
      await text(page, '共 1 个流程').waitFor()
      await link(row, '最近运行').click()
      await text(panel(page), '实际运行 v1 · 草稿修订 1 · 班次 14 早班').waitFor()
      await button(page, '关闭面板').click()
      await panel(page).waitFor({ state: 'hidden' })
      assert.equal(new URL(page.url()).searchParams.has('run'), false)
      await text(page, '实例概览').waitFor()
    }
    await button(page, '重命名').click()
    await field(panel(page), '执行图名称').fill('本地保留')
    const concurrent = await request('save', { ...second, name: '其他窗口', draft })
    await button(panel(page), '保存名称').click()
    await panel(page).getByRole('alert').waitFor()
    assert.equal(await field(panel(page), '执行图名称').inputValue(), '本地保留')
    assert.equal((await request('detail', { id })).revision, concurrent.revision)
    await button(panel(page), '取消').click()
    await button(page, '放弃修改').click()
    await page.getByRole('dialog', { name: '重命名执行图' }).waitFor({ state: 'hidden' })
    const scope = { project: 'engine', environment: 'graph', object: id, node: id }
    await assign(admin, url, viewer.id, '仅运行', ['engine.read', 'engine.run'], scope)
    await runner.goto(overview)
    await text(runner, '实例概览').waitFor()
    assert.equal(await link(runner, '编辑画布').count(), 0)
    assert.equal(await button(runner, '重命名').count(), 0)
    await runner.goto(path + '?graph=' + id + '&view=edit')
    await text(runner, '没有此执行图的编辑权限。').waitFor()
    assert.equal(await surface(runner).count(), 0)
    await runner.goto(overview)
    await button(runner, '运行记录').click()
    await button(runner, '手动启动').click()
    const review = runner.getByRole('dialog', { name: '核对手动运行' })
    await text(review, '班次 14 晚班 · v2 · 草稿修订 2').waitFor()
    await button(review, '取消').click()
    await review.waitFor({ state: 'hidden' })
    assert.equal((await request('history', { id })).length, 1)
    await button(runner, '手动启动').click()
    await button(review, '确认启动').click()
    await text(runner, 'total = "7"').waitFor()
    const runs = await request('history', { id })
    assert.equal(runs.length, 2)
    assert.equal(runs[0].version, 2)
    await runner.goto(path + '?graph=' + id + '&run=' + old.id + '&version=2')
    await text(runner, '运行与指定的执行图或版本不匹配。').waitFor()
    assert.equal(await text(runner, 'total = "1"').count(), 0)
    await runner.goto(overview + '&graph=' + id)
    await runner.getByText(/执行图链接不明确/).waitFor()
    assert.deepEqual(errors, [])
    for (const tab of [admin, page, runner]) await tab.close()
    console.log(tag, 'directory paging, wide canvas, scoped editing, historical v1, manual v2 and cancellation passed')
  }, run => run('setup-code'), tag)
}
