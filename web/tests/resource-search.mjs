import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { api, assign, bootstrap, enable, member } from './live.mjs'

const browser = await launch()
try {
  for (const tag of ['directory', 'projects', 'complete']) {
    await withHost('dist-' + tag, async (url, code) => {
      const admin = await browser.newPage()
      const page = await browser.newPage()
      const query = (keyword, extra = {}) => api(page, url, 'resources/search', { keyword, ...extra })
      const empty = { total: 0, items: [], partial: false }
      await bootstrap(admin, url, code)
      await api(page, url, 'resources/search', { keyword: '园区' }, 401)
      await enable(admin, url, 'catalog')
      const user = await member(admin, page, url)
      assert.deepEqual(await query('园区'), empty)
      if (tag === 'directory') {
        await assign(admin, url, user.id, '目录读者', ['catalog.read'])
        assert.deepEqual(await query('园区'), empty)
      } else {
        await enable(admin, url, 'projects')
        const binding = await assign(admin, url, user.id, '项目专员', ['projects.create', 'projects.read', 'projects.manage'])
        const project = await api(page, url, 'projects/apply', { change: { action: 'create', name: '园区南楼' } })
        await api(page, url, 'projects/apply', { change: {
          action: 'environment', projectId: project.id, revision: project.revision, name: '开发环境',
        } })
        const results = await query('南楼 开发')
        assert.equal(results.partial, false)
        assert.equal(results.total, 1)
        assert.equal(results.items[0].parentId, project.id)
        assert.equal(results.items[0].kind, 'environment')
        assert.equal((await query('园区', { kind: 'project' })).items[0].id, project.id)
        assert.deepEqual(await query('园区', { kind: 'server' }), empty)
        await api(admin, url, 'iam/bindings/revoke', { id: binding.id, revision: binding.revision })
        assert.deepEqual(await query('园区'), empty)
      }
      await page.close()
      await admin.close()
      console.log(tag, 'resource search requires login, current object grants and enabled sources')
    }, run => run('setup-code'), tag)
  }
} finally {
  await browser.close()
}
