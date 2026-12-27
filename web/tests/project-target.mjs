import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { acknowledge, api, assign, bootstrap, button, choose, enable, field, identifier, member, noOverflow, settledDialog, text } from './live.mjs'

const browser = await launch()
try {
  for (const tag of ['delivery', 'complete']) {
    await withHost('dist-' + tag, async (url, code) => {
      const admin = await browser.newPage()
      const context = await browser.newContext({ viewport: { width: 1440, height: 960 } })
      const page = await context.newPage()
      page.setDefaultTimeout(10000)
      const errors = []
      page.on('pageerror', e => errors.push(e.name))
      await bootstrap(admin, url, code)
      await enable(admin, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery',
        ...(tag === 'complete' ? ['scenes', 'containers'] : []))
      const user = await member(admin, page, url)
      const access = await assign(admin, url, user.id, '跨模块维护', ['projects.create', 'projects.read',
        'projects.manage', 'projects.settings', 'delivery.read', ...(tag === 'complete' ? ['scenes.read', 'containers.read', 'delivery.artifacts'] : [])])
      const create = name => api(page, url, 'projects/apply', { change: { action: 'create', name } })
      await create('甲项目')
      await create('乙项目')
      const [first, other] = (await api(page, url, 'projects/search', {})).items
      const projects = url + '/console/projects'
      const visit = async name => {
        await field(page, '查找菜单').fill(name)
        await page.getByRole('navigation', { name: '功能导航' }).getByRole('link', { name, exact: true }).click()
      }
      async function at(tab, expected) {
        const main = tab.locator('main')
        await identifier(main, expected.id).first().waitFor()
        await main.getByText(expected.name, { exact: false }).filter({ visible: true }).first().waitFor()
        assert.deepEqual(new URL(tab.url()).searchParams.getAll('project'), [expected.id], new URL(tab.url()).pathname)
      }
      await api(page, url, 'projects/apply', { change: {
        action: 'environment', projectId: other.id, revision: other.revision, name: '项目联调区',
      } })
      const reads = []
      const record = req => {
        const path = new URL(req.url()).pathname.slice('/api/v1/'.length)
        if (['projects/settings', 'delivery/overview', 'delivery/repositories', 'containers'].includes(path)) {
          reads.push([path, req.postDataJSON()])
        }
      }
      page.on('request', record)
      const sections = page.getByRole('navigation', { name: '项目分区' })
      const section = name => sections.getByRole('link', { name, exact: true })
      const target = projects + '?project=' + other.id
      await page.goto(target + '&tab=environments')
      await text(page, '项目联调区').waitFor()
      assert.deepEqual(reads, [])
      await choose(page, '当前环境', '项目联调区')
      const env = new URL(page.url()).searchParams.get('environment')
      assert.ok(env)
      await section('环境变量').click()
      await text(page, other.name + ' / 项目联调区').waitFor()
      assert.deepEqual(reads, [['projects/settings', { projectId: other.id, environment: env }]])
      assert.equal(await button(page, '新增变量').count(), 0)
      await section('关联资源').click()
      await text(page, '暂无可见的资源引用').waitFor()
      assert.equal(reads.length, 1)
      await section('仓库').click()
      await page.getByRole('heading', { name: '代码来源', exact: true }).waitFor()
      assert.ok(reads.some(([name, body]) => name === 'delivery/repositories' && body.id === other.id))
      await section('构建').click()
      await page.getByRole('heading', { name: 'Shell 构建', exact: true }).waitFor()
      const copied = new URL(page.url())
      assert.equal(copied.pathname, '/console/projects')
      assert.equal(copied.searchParams.get('environment'), env)
      assert.equal(copied.searchParams.get('panel'), 'builds')
      await page.reload()
      await page.getByRole('heading', { name: 'Shell 构建', exact: true }).waitFor()
      if (tag === 'complete') {
        await page.setViewportSize({ width: 320, height: 720 })
        await section('产物与部署').click()
        await page.getByRole('tab', { name: '跨机部署' }).click()
        await field(page, '按部署编号查询详情').fill('missing-operation')
        await button(page, '查询详情').click()
        await page.getByRole('dialog').waitFor()
        const lookup = new URL(page.url()).searchParams
        assert.equal(lookup.get('tab'), 'delivery')
        assert.equal(lookup.get('environment'), env)
        assert.equal(lookup.get('deployment'), 'missing-operation')
        await page.keyboard.press('Escape')
        await page.getByRole('dialog').waitFor({ state: 'hidden' })
        await section('容器').click()
        await page.getByRole('heading', { name: '项目记录', exact: true }).waitFor()
        assert.ok(reads.some(([name, body]) => name === 'containers' && body.projectId === other.id))
        assert.equal(new URL(page.url()).searchParams.get('environment'), env)
        assert.equal(new URL(page.url()).searchParams.has('panel'), false)
        await noOverflow(page)
        await page.setViewportSize({ width: 1440, height: 960 })
        const records = reads.length
        await page.goto(page.url() + '&operation=one&operation=two')
        await page.getByText(/当前记录不可用/).waitFor()
        assert.equal(reads.length, records)
        await button(page, '重新加载项目记录').click()
        await page.getByRole('heading', { name: '项目记录', exact: true }).waitFor()
        assert.equal(new URL(page.url()).searchParams.has('operation'), false)
      } else assert.equal(await section('容器').count(), 0)
      const count = reads.length
      await page.goto(target + '&tab=settings&environment=missing')
      await page.getByText(/链接中的环境不存在/).waitFor()
      await page.goto(target + '&tab=settings&tab=delivery')
      await page.getByText(/此项目分区不可用/).waitFor()
      assert.equal(reads.length, count)
      page.off('request', record)
      await page.goto(projects)
      await identifier(page, first.id).waitFor()
      assert.equal(new URL(page.url()).searchParams.has('project'), false)
      await button(page, other.name).click()
      await at(page, other)
      const copy = await page.context().newPage()
      for (const name of ['仓库', '环境变量', ...(tag === 'complete' ? ['场景与操作', '容器管理', '镜像管理'] : []), '项目管理']) {
        if (name === '环境变量') {
          await section(name).click()
          await text(page, other.name + ' / 项目默认').waitFor()
          // A copied link must verify the project before displaying any of its details.
          const release = Promise.withResolvers()
          await copy.route('**/api/v1/projects/detail', async route => {
            await release.promise
            await route.continue()
          }, { times: 1 })
          const pending = copy.waitForRequest('**/api/v1/projects/detail')
          try {
            await copy.goto(page.url())
            await pending
            assert.equal(await text(copy.locator('main'), other.id).count(), 0)
            assert.equal(await identifier(copy.locator('main'), other.id).count(), 0)
            assert.equal(await copy.getByRole('navigation', { name: '项目分区' }).count(), 0)
          } finally { release.resolve() }
          await at(copy, other)
        } else if (name === '仓库') {
          await section(name).click()
          await page.getByRole('heading', { name: '代码来源', exact: true }).waitFor()
        } else {
          await visit(name)
          if (name === '项目管理') await button(page, other.name).click()
        }
        await at(page, other)
        await copy.goto(page.url())
        await at(copy, other)
        await page.reload()
        await at(page, other)
      }
      await copy.close()
      await button(page, '重命名').click()
      const edit = await settledDialog(page)
      assert.equal(await field(edit, '项目名称').inputValue(), other.name)
      await button(edit, '取消').click()
      await section('仓库').click()
      await at(page, other)
      await button(page, '返回项目列表').click()
      await button(page, first.name).click()
      await at(page, first)
      await page.goBack()
      await button(page, other.name).waitFor()
      assert.equal(new URL(page.url()).searchParams.has('project'), false)
      await page.goForward()
      await at(page, first)
      await page.goto(url + '/console/delivery?project=' + other.id + '&environment=' + env + '&panel=builds')
      await page.getByText(/当前环境为「项目联调区」/).waitFor()
      await page.getByRole('heading', { name: 'Shell 构建', exact: true }).waitFor()
      await page.goto(url + '/console/delivery?project=' + other.id + '&build=stale&deployment=old&environment=old')
      await at(page, other)
      await page.getByText(/链接中的环境不存在/).waitFor()
      await button(page, '返回项目列表').click()
      await button(page, first.name).click()
      await at(page, first)
      for (const key of ['build', 'deployment', 'environment']) assert.ok(!new URL(page.url()).searchParams.has(key))
      const reselect = async () => {
        await page.getByText(/请重新选择项目/).first().waitFor()
        assert.equal(await button(page, '预览删除').count(), 0)
        assert.equal(await text(page, first.id).count(), 0)
        // The collection may identify a readable project on its own card.
        // No identifier or action may appear in a substituted detail.
        for (const node of await identifier(page, first.id).all()) {
          assert.ok(await node.evaluate(el => !!el.closest('article[data-list-row]')))
        }
        assert.equal(await button(page, '重命名').count(), 0)
      }
      await page.goto(projects + '?project=' + first.id + '&project=' + other.id)
      await reselect()
      await page.goto(url + '/console/delivery?project=' + first.id + '&project=' + other.id)
      await reselect()
      await page.reload()
      await reselect()
      await visit('项目管理')
      await button(page, other.name).click()
      await at(page, other)
      await button(page, '预览删除').click()
      await page.getByRole('dialog').getByText(other.name, { exact: false }).waitFor()
      await acknowledge(page, '/projects/review')
      await text(page, '已删除项目，共享资源已保留').waitFor()
      await page.reload()
      await reselect()
      await page.goto(projects + '?project=' + other.id)
      await reselect()
      const last = await create('丙项目')
      await assign(admin, url, user.id, '保留首项', ['projects.read', 'projects.manage'],
        { project: first.id, environment: 'workspace', node: 'workspace', object: first.id })
      await page.goto(projects + '?project=' + last.id)
      await at(page, last)
      await button(page, '预览删除').waitFor()
      await api(admin, url, 'iam/bindings/revoke', { id: access.id, revision: access.revision })
      await reselect()
      await page.reload()
      await reselect()
      await button(page, '返回项目列表').click()
      await button(page, first.name).click()
      await at(page, first)
      assert.deepEqual(errors, [])
      await context.close()
      await admin.close()
      console.log(tag, 'project identity across visits, copies, reloads, history, deletion and revocation passed')
    }, run => run('setup-code'), tag)
  }
} finally {
  await browser.close()
}
