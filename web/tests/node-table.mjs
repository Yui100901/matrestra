import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { launch, withHost } from './runtime.mjs'
import { api, apply, assign, bootstrap, button, check, choose, enable, field, member, noOverflow, settledDialog, text } from './live.mjs'
import { csvCell, header } from '../src/features/inventory/table.ts'

assert.equal(csvCell('=3-1'), '"\'=3-1"')
assert.equal(csvCell('a,"b"'), '"a,""b"""')
const browser = await launch()
try {
  await withHost('dist-inventory', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: { width: 320, height: 844 } })
    const viewer = await browser.newPage()
    page.setDefaultTimeout(16000)
    const errors = []
    page.on('pageerror', e => errors.push(e.name))
    page.on('response', r => { if (r.status() >= 400) errors.push([new URL(r.url()).pathname, r.status()]) })
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes')
    const editor = await member(admin, page, url, 'registrar', '清单维护')
    const reader = await member(admin, viewer, url, 'viewer', '只读人员')
    await assign(admin, url, editor.id, '批量登记', ['catalog.read', 'catalog.export', 'nodes.import',
      'nodes.types', 'nodes.define', 'nodes.read', 'nodes.create', 'nodes.manage'])
    await assign(admin, url, reader.id, '节点只读', ['nodes.read'])
    const def = await api(page, url, 'nodes/types/publish', { definition: { kind: 'device', name: '灯光',
      schema: { properties: [], actions: [], events: [] } } })
    const first = await api(page, url, 'nodes/save', { change: { action: 'create', name: '走廊灯', typeId: def.id,
      version: 1, endpoints: [{ label: '主地址', transport: 'https', host: 'private.test', port: 443, capabilities: [] }] } })
    await viewer.goto(url + '/console/nodes')
    await button(viewer, '节点详情').waitFor()
    assert.equal(await button(viewer, '导入节点清单').count(), 0)
    await page.goto(url + '/console/nodes')
    await button(page, '导入节点清单').click()
    const exportList = button(page, '导出可改名清单')
    const preview = button(page, '预览导入')
    // Keep the real request pending so the loading state is observable even
    // when SQLite and the browser run on the same machine.
    async function pending(path, current, other) {
      const gate = Promise.withResolvers()
      const pattern = '**/api/v1/nodes/import/' + path
      await page.route(pattern, async route => {
        await gate.promise
        await route.continue()
      }, { times: 1 })
      try {
        await Promise.all([page.waitForRequest(pattern), current.click()])
        assert.equal(await current.getAttribute('aria-busy'), 'true')
        assert.equal(await other.getAttribute('aria-busy'), 'false')
        assert.ok(await current.isDisabled() && await other.isDisabled())
        await current.locator('.anticon-loading[aria-hidden="true"]').waitFor()
        assert.equal(await other.locator('.anticon-loading').count(), 0)
      } finally {
        gate.resolve()
      }
    }
    async function csv(click) {
      const [download] = await Promise.all([page.waitForEvent('download'), click()])
      return readFileSync(await download.path(), 'utf8')
    }
    assert.ok((await csv(() => button(page, '下载中文模板').click())).includes('节点标识'))
    const exported = await csv(() => pending('export', exportList, preview))
    assert.ok(exported.includes(first.id) && !exported.includes('private.test'))
    assert.equal(await exportList.getAttribute('aria-busy'), 'false')
    const pasted = [header, ['A01', '', '', '大厅灯', def.id, 1], ['A02', '', '', '备用灯', def.id, 1],
      ['', first.id, 1, '走廊改名', def.id, 1], ['A03', '', '', '=1+1', def.id, 1]].map(r => r.join('\t')).join('\n')
    await field(page, '来源说明').fill('现场清单')
    await field(page, '粘贴表格').fill(pasted)
    await pending('preview', preview, exportList)
    await text(page, '新增 2 · 改名 1 · 不变 0 · 错误 1').waitFor()
    assert.equal(await preview.getAttribute('aria-busy'), 'false')
    assert.ok(await preview.isEnabled() && await exportList.isEnabled())
    assert.ok(await button(page, '核对选中行（0）').isDisabled())
    await noOverflow(page)
    const errorsCSV = await csv(() => button(page, '下载错误清单').click())
    assert.ok(errorsCSV.includes('节点名称') && !errorsCSV.includes('=1+1'))
    async function filter(value) {
      // A second keyboard open during the previous popup's exit transition
      // can target a disappearing option when the rows change height.
      const input = page.getByRole('combobox', { name: '筛选差异' })
      await input.evaluate(el => el.scrollIntoView({ block: 'center', behavior: 'instant' }))
      await choose(page, '筛选差异', value)
      await page.locator('.ant-select-dropdown:visible').waitFor({ state: 'hidden' })
    }
    const all = n => check(page, '全选当前筛选可写行（' + n + '）')
    await filter('新增')
    await all(2).check()
    await button(page, '核对选中行（2）').click()
    const onlyNew = await settledDialog(page)
    assert.ok((await onlyNew.innerText()).includes('大厅灯'))
    assert.ok(!(await onlyNew.innerText()).includes('走廊改名'))
    await button(onlyNew, '取消').click()
    await page.getByRole('dialog').waitFor({ state: 'hidden' })
    await filter('错误')
    assert.ok(await all(0).isDisabled())
    await text(page, '已选 2 行，当前筛选隐藏 2 行').waitFor()
    await text(page, '查看隐藏的已选行').click()
    await text(page, '备用灯').waitFor()
    await noOverflow(page)
    await button(page, '移除隐藏选择').click()
    assert.ok(await button(page, '核对选中行（0）').isDisabled())
    await filter('改名')
    await button(page, '选择整份清单的可写行（3）').click()
    await all(1).uncheck()
    await text(page, '已选 2 行，当前筛选隐藏 2 行').waitFor()
    await all(1).check()
    await button(page, '核对选中行（3）').click()
    const combined = await settledDialog(page)
    await text(combined, '包含当前筛选隐藏的 2 行，请逐行核对。').waitFor()
    await text(combined, '走廊改名').waitFor()
    await button(combined, '取消').click()
    await page.getByRole('dialog').waitFor({ state: 'hidden' })
    await filter('全部差异')
    await all(3).uncheck()
    await check(page, '选择第2行').check()
    await check(page, '选择第4行').check()
    await button(page, '核对选中行（2）').click()
    await button(await settledDialog(page), '取消').click()
    await page.getByRole('dialog').waitFor({ state: 'hidden' })
    assert.equal((await api(page, url, 'nodes')).length, 1)
    await button(page, '核对选中行（2）').click()
    await noOverflow(page)
    await apply(page, editor.password)
    await text(page, '导入完成 · 已写入 2 行').waitFor()
    await noOverflow(page)
    assert.deepEqual((await api(page, url, 'nodes')).map(v => v.name).sort(), ['大厅灯', '走廊改名'].sort())
    await page.reload()
    await button(page, '导入节点清单').click()
    await page.getByText(/现场清单.*可见 2 行/).waitFor()
    await field(page, '来源说明').fill('第二次核对')
    await field(page, '选择清单文件').setInputFiles({ name: '灯光.csv', mimeType: 'text/csv',
      buffer: Buffer.from('\uFEFF' + pasted.replaceAll('\t', ',')) })
    await button(page, '预览导入').click()
    await text(page, '新增 1 · 改名 0 · 不变 2 · 错误 1').waitFor()
    await filter('不变')
    assert.ok(await all(0).isDisabled())
    await filter('全部差异')
    await all(1).check()
    await field(page, '来源说明').fill('分页核对')
    await button(page, '移除文件').click()
    const many = [header, ...Array.from({ length: 16 }, (_, i) => ['B' + i, '', '', '灯' + i, def.id, 1]),
      ['', first.id, 2, '走廊三', def.id, 1]].map(r => r.join('\t')).join('\n')
    await field(page, '粘贴表格').fill(many)
    await preview.click()
    await text(page, '新增 16 · 改名 1 · 不变 0 · 错误 0').waitFor()
    assert.ok(await button(page, '核对选中行（0）').isDisabled())
    await filter('新增')
    await all(16).check()
    await page.locator('.ant-pagination-next button').click()
    assert.ok(await check(page, '选择第17行').isChecked())
    await check(page, '选择第17行').uncheck()
    await button(page, '核对选中行（15）').click()
    const across = await settledDialog(page)
    assert.equal(await text(across, '灯15').count(), 0)
    assert.equal(await text(across, '走廊三').count(), 0)
    await noOverflow(page)
    assert.deepEqual(errors, [])
    console.log('Node table paste, CSV, formula rejection, scoped export, selection, cancel, history and narrow layout passed')
  }, run => run('setup-code'), 'inventory')
} finally { await browser.close() }
