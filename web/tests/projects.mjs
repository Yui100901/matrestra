import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { api, apply, assign, bootstrap, button, enable, field, member, noOverflow, settledDialog, text } from './live.mjs'

for (const tag of ['projects', 'complete']) {
  const browser = await launch()
  try {
    await withHost('dist-' + tag, async (url, code) => {
      const admin = await browser.newPage()
      const editor = await browser.newPage({ viewport: { width: 320, height: 840 } })
      editor.setDefaultTimeout(15000)
      const errors = []
      editor.on('pageerror', error => errors.push(error.name))
      editor.on('response', r => {
        const path = new URL(r.url()).pathname
        if (r.status() >= 400 || /^\/api\/v1\/(nodes|engine|devices|licenses|vault)(\/|$)/.test(path)) errors.push(path)
      })
      await bootstrap(admin, url, code)
      await enable(admin, url, 'catalog', 'projects')
      const user = await member(admin, editor, url, 'planner', '项目维护人')
      await assign(admin, url, user.id, '项目维护员', ['projects.create', 'projects.read', 'projects.manage', 'projects.link', 'catalog.read'])
      await editor.route('**/api/v1/projects/search', r => r.abort(), { times: 1 })
      await editor.goto(url + '/console/projects')
      await button(editor, '重试').click()
      await button(editor, '创建第一个项目').waitFor()
      const dialog = editor.getByRole('dialog')
      const enter = async (action, label, name) => {
        await button(editor, action).click()
        const form = await settledDialog(editor)
        await field(form, label).fill(name)
        const [response] = await Promise.all([
          editor.waitForResponse(r => r.request().method() === 'POST' && new URL(r.url()).pathname === '/api/v1/projects/apply'),
          button(form, '保存').click(),
        ])
        assert.equal(response.status(), 200, action)
        await form.waitFor({ state: 'hidden' })
      }
      await enter('新建项目', '项目名称', '研发一组')
      await enter('新增环境', '环境名称', '测试环境')
      await text(editor, '测试环境').first().waitFor()
      await enter('编辑环境', '环境名称', '隔离验证')
      await text(editor, '环境修订 2').waitFor()
      const keyword = field(editor, '搜索项目')
      await keyword.fill('没有匹配')
      await keyword.press('Enter')
      await button(editor, '清空条件').click()
      assert.equal(await keyword.inputValue(), '')
      await button(editor, '新增环境').waitFor()
      await editor.reload()
      await text(editor, '隔离验证').first().waitFor()
      await noOverflow(editor)
      const page = await api(editor, url, 'projects/search', {})
      assert.equal(page.items[0].revision, 3)
      if (tag === 'complete') {
        await enable(admin, url, 'nodes')
        const registrar = await browser.newPage()
        const keeper = await member(admin, registrar, url, 'keeper', '资源维护人')
        await assign(admin, url, keeper.id, '节点维护员', ['nodes.types', 'nodes.define', 'nodes.create', 'nodes.read'])
        const definition = await api(registrar, url, 'nodes/types/publish', {
          definition: { name: '项目主机', kind: 'server', schema: { properties: [], events: [], actions: [] } },
        })
        await api(registrar, url, 'nodes/save', { change: { action: 'create', name: '共用主机', typeId: definition.id, version: 1, endpoints: [] } })
        await registrar.close()
        // Enabling nodes and assigning its registrar invalidate the open
        // account snapshot. Re-enter with the new grants before previewing.
        await editor.reload()
        await text(editor, '隔离验证').first().waitFor()
        await field(editor, '查找资源').fill('共用主机')
        await field(editor, '查找资源').press('Enter')
        await button(editor, '预览引用').click()
        await apply(editor, user.password)
        await text(editor, '仅引用').waitFor()
        await button(editor, '预览解绑').click()
        await dialog.getByText(/1 条引用/).waitFor()
        await apply(editor, user.password)
        await text(editor, '暂无可见的资源引用').waitFor()
        assert.equal((await api(editor, url, 'catalog/search', {})).total, 1)
      }
      await button(editor, '预览删除').click()
      await dialog.getByText(/涉及 1 个环境/).waitFor()
      await noOverflow(editor)
      await apply(editor, user.password)
      await text(editor, '已删除项目，共享资源已保留').waitFor()
      assert.equal((await api(editor, url, 'projects/search', {})).total, 0)
      assert.deepEqual(errors, [])
      console.log(tag, 'workspace, revisions, reload, permissions, deletion and narrow layout passed')
    }, run => run('setup-code'), tag)
  } finally { await browser.close() }
}
