import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { launch, withHost } from './runtime.mjs'
import { acknowledge, api, assign, bootstrap, button, check, choose, enable, field, member, noOverflow, settledDialog, text } from './live.mjs'

const browser = await launch()
try {
  await withHost('dist-complete', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: { width: 360, height: 840 } })
    page.setDefaultTimeout(10000)
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes')
    const user = await member(admin, page, url)
    await assign(admin, url, user.id, '目录维护', ['nodes.read', 'nodes.types', 'nodes.create', 'nodes.define',
      'catalog.read', 'catalog.define', 'catalog.edit', 'catalog.export'])
    const post = (path, input) => api(page, url, 'catalog/' + path, input)
    const type = await api(page, url, 'nodes/types/publish', { definition: { name: '灯具', kind: 'device',
      schema: { properties: [], actions: [], events: [] } } })
    const lamp = name => api(page, url, 'nodes/save', { change: { action: 'create', typeId: type.id, version: 1, name, endpoints: [] } })
    const left = await lamp('101 室左侧灯')
    const right = await lamp('101 室右侧灯')
    await post('fields', { revision: (await post('search', {})).schema.revision, field: { name: '维护区', type: 'text' } })
    await post('views/save', { name: '双灯', query: { keyword: '101' } })
    await post('views/save', { name: '右灯', query: { keyword: '右侧灯' } })
    await page.goto(url + '/console/catalog')
    await page.getByRole('button', { name: /筛选条件（已选/ }).click()
    const keyword = field(page, '关键词')
    const download = button(page, '导出本页 JSON')
    const all = check(page, '选择本页可编辑项')
    const update = button(page, '更新视图')
    const search = button(page, '搜索')
    const count = n => text(page, '匹配 ' + n + ' 项').waitFor()
    const open = async name => {
      await choose(page, '个人视图', name)
      await button(page, '打开视图').click()
      await text(page, '已打开「' + name + '」 · 条件与视图一致').waitFor()
    }
    const keys = () => page.locator('[data-list-row]').evaluateAll(rows => rows.map(r => r.dataset.listRow))
    async function exported() {
      const file = page.waitForEvent('download')
      await download.click()
      const ids = JSON.parse(readFileSync(await (await file).path(), 'utf8')).map(v => v.id)
      assert.deepEqual(ids, await keys())
      return ids
    }
    await open('双灯')
    await count(2)
    await all.check()
    await keyword.fill('左侧灯')
    assert.ok(await download.isDisabled())
    assert.ok(await all.isDisabled() && !(await all.isChecked()))
    assert.ok(await check(page, '选择' + right.name).isDisabled())
    assert.ok(await button(page, '批量设置属性（0）').isDisabled())
    assert.ok(await update.isDisabled() && await button(page, '保存为视图').isDisabled())
    await page.getByText(/关键词尚未生效/).waitFor()
    await noOverflow(page)
    await keyword.press('Enter')
    await count(1)
    assert.deepEqual(await exported(), [left.id])
    await all.check()
    const changes = []
    page.on('request', req => {
      if (/\/catalog\/(preview|review|apply)$/.test(new URL(req.url()).pathname)) {
        const input = req.postDataJSON()
        changes.push([req.url().split('/').at(-1), (input.change ?? input).targets.map(t => t.id)])
      }
    })
    await button(page, '批量设置属性（1）').click()
    await field(await settledDialog(page), '字段值').fill('一区')
    assert.equal(await button(page, '预览属性变更').count(), 0)
    await text(page.getByRole('dialog'), left.id).waitFor()
    assert.equal(await text(page.getByRole('dialog'), right.id).count(), 0)
    await button(page, '保存属性').click()
    await text(page, '属性已保存 · 变更 1 项').waitFor()
    assert.deepEqual(changes, [['preview', [left.id]], ['apply', [left.id]]])
    await update.click()
    await text(await settledDialog(page), '修改 关键词 · 101 → 左侧灯').waitFor()
    await button(page, '保存视图').click()
    await text(page, '已保存个人视图「双灯」').waitFor()
    assert.equal((await post('views')).find(v => v.name === '双灯').query.keyword, '左侧灯')
    await all.check()
    await open('右灯')
    assert.deepEqual(await exported(), [right.id])
    assert.ok(!await all.isChecked())
    await all.check()
    await keyword.fill('无匹配的灯')
    await search.click()
    await count(0)
    assert.ok(await download.isDisabled())
    await button(page, '清除筛选').click()
    await count(2)
    assert.ok(!await all.isChecked())
    await all.check()

    async function delayResponse(endpoint, start, during) {
      const path = '**/catalog/' + endpoint
      const release = Promise.withResolvers()
      await page.route(path, async route => {
        const response = await route.fetch()
        await release.promise
        await route.fulfill({ response })
      }, { times: 1 })
      const [request] = await Promise.all([page.waitForRequest(path), start()])
      try {
        await during()
      } finally {
        const response = page.waitForResponse(r => r.request() === request)
        release.resolve()
        await response
      }
    }
    const downloads = []
    page.on('download', file => downloads.push(file))
    await delayResponse('export', () => download.click(), () => keyword.fill('右侧灯'))
    // Deliver the older search response only after the newer result is visible.
    await delayResponse('search', () => search.click(), async () => {
      assert.ok(await download.isDisabled())
      assert.equal(await all.count(), 0)
      await keyword.fill('左侧灯')
      await search.click()
      await count(1)
    })
    assert.deepEqual(await exported(), [left.id])
    assert.equal(downloads.length, 1, 'stale export downloaded')
    assert.ok(!await all.isChecked())
    await all.check()
    await page.route('**/catalog/search', route => route.abort(), { times: 1 })
    await keyword.fill('右侧灯')
    await search.click()
    await button(page, '重试').waitFor()
    assert.ok(await download.isDisabled())
    assert.equal(await all.count(), 0)
    await button(page, '重试').click()
    await count(1)
    assert.deepEqual(await exported(), [right.id])
    assert.ok(!await all.isChecked())
    await button(page, '清除筛选').click()
    await count(2)
    await all.check()
    await button(page, '批量设置属性（2）').click()
    await field(await settledDialog(page), '字段值').fill('二区')
    await button(page, '预览属性变更').click()
    for (const id of [left.id, right.id]) await text(page.getByRole('dialog'), id).waitFor()
    assert.equal(await text(page.getByRole('dialog'), '覆盖或清除已有值').count(), 1)
    await acknowledge(page, '/catalog/review')
    await text(page, '属性已保存 · 变更 2 项').waitFor()
    const both = await exported()
    assert.deepEqual(changes.slice(2), ['preview', 'review', 'apply'].map(action => [action, both]))
    assert.ok((await post('search', {})).profiles.every(p => p.values[0].value === '二区'))
    console.log('Catalog drafts, slow and failed searches, saved views, downloads and exact mutation targets passed')
  }, run => run('setup-code'), 'complete')
} finally {
  await browser.close()
}
