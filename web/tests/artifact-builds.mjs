import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { launch, withHost } from './runtime.mjs'
import { api, box, button, choose, enable, field, settledMenu } from './live.mjs'
import { productLabel } from '../src/api/productPorts.ts'

// Real project, graph save, publication and run form. Stub only the inventory
// and its artifact reads. No start is submitted and no machine is contacted.
const browser = await launch()
try {
  await withHost('dist-complete', async (url, _, runtime) => {
    const page = await browser.newPage({ viewport: { width: 1366, height: 900 } })
    page.setDefaultTimeout(12000)
    const errors = []
    page.on('pageerror', err => errors.push(err.message))
    const click = name => button(page, name).click()
    const login = readFileSync(join(runtime.root, 'db', 'initial-root-password.txt'), 'utf8').trim()
    await api(page, url, 'login', { space: 'default', handle: 'root', password: login })
    await enable(page, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery', 'containers')
    const { id: projectId } = await api(page, url, 'projects/apply', { change: { action: 'create', name: '历史构建重发' } })
    const name = '构建站点与服务'
    const publicPorts = ['product_app_id', 'product_www_id'].map((name, i) => ({
      name, kind: 'artifact', label: i ? '网站' : '后端', required: true,
    }))
    const draft = {
      nodes: [
        { id: 'entry', type: 'engine.start', version: 1, sources: ['MANUAL'], parameters: publicPorts },
        { id: 'done', type: 'engine.end', version: 1, outputs: publicPorts,
          inputs: publicPorts.map(p => ({ name: p.name, from: 'entry', port: p.name })) },
      ], edges: [{ from: 'entry', to: 'done' }],
    }
    const { id, revision } = await api(page, url, 'engine/save', { name, projectId, draft })
    const { plan } = await api(page, url, 'engine/preview', { id, revision, name, draft })
    await api(page, url, 'engine/publish', { id, revision, digest: plan.digest })
    const targets = ['app', 'site'].map((service, i) => ({ projectId, id: (i ? 'B' : 'A').repeat(26), revision: 1,
      name: service, service, stage: 'test', path: '/srv/' + service, machine: { target: 'machine' + i, environment: 'test' } }))
    const parts = [{ name: 'app', kind: 'file', path: 'dist/app' }, { name: 'www', kind: 'directory', path: 'dist/public' }]
    const run = { name: 'Release_2026', createdAt: 1700000000000, runId: 'C'.repeat(26), version: 17 }
    const ambiguous = { ...run, runId: 'H'.repeat(26), name: 'Partial' }
    const results = parts.map((product, i) => ({ projectId, runId: run.runId, product, id: (i ? 'D' : 'E').repeat(26),
      version: 17, step: 'build', platform: 'linux/amd64', digest: (i ? 'd' : 'e').repeat(64), createdAt: run.createdAt,
      bytes: 3000, graphId: 'G'.repeat(26), pins: [] }))
    const route = (path, handler) => page.route(url + '/api/v1/' + path, r => r.fulfill({ json: handler(r.request().postDataJSON()) }))
    await route('delivery/targets', () => ({ targets, services: [], canDeploy: true }))
    await route('delivery/products', () => ({ items: [...parts, { name: 'docker_app', kind: 'image', path: '' }].map(product => ({ projectId, product, revision: 1 })) }))
    await route('delivery/artifacts', input => ({ items: results.filter(v => !input.id || input.id === v.id), more: false }))
    const searches = []
    await route('delivery/artifacts/builds', input => {
      searches.push(input)
      if (input.search === 'Partial' || input.runId === ambiguous.runId) {
        const copies = ['I', 'J'].map(c => ({ ...results[0], runId: ambiguous.runId, id: c.repeat(26) }))
        return { items: [ambiguous], more: false, artifacts: input.runId ? copies : [] }
      }
      return { items: [run], more: false, artifacts: input.runId ? results : [] }
    })
    const direct = url + '/console/projects?project=' + projectId
    await page.goto(direct)
    const skip = button(page, '跳过并进入工作台')
    const create = page.getByRole('button', { name: /新建执行链$/ })
    await skip.or(create).first().waitFor()
    if (await skip.isVisible()) {
      await skip.click()
      await page.waitForURL('**/console/home')
      await page.goto(direct)
    }
    await create.click()
    await page.getByRole('group', { name: '执行链预设' }).getByText('部署已有产物', { exact: true }).click()
    await choose(page, '执行链部署服务', 'app · 测试 · machine0 · /srv/app')
    const firstProduct = box(page, '首项项目产物')
    await firstProduct.press('Enter')
    const options = await settledMenu(page, firstProduct, '首项项目产物')
    await options.getByText(productLabel(parts[0]), { exact: true }).last().waitFor()
    assert.equal(await options.getByText(/docker_app/).count(), 0)
    await firstProduct.press('Escape')
    await choose(page, '首项项目产物', productLabel(parts[0]))
    await click('再部署一项产物')
    await choose(page, '项目产物 2', productLabel(parts[1]))
    await choose(page, '部署服务 2', 'site · 测试 · machine1 · /srv/site')
    await choose(page, '自动化触发来源', '上游完成')
    await page.keyboard.press('Escape')
    await click('创建并预检发布')
    await click('确认发布')
    await page.getByText('按构建记录填入产物', { exact: true }).click()
    const search = field(page, '查找构建名称或运行 ID')
    const partial = page.waitForResponse(r => r.url().endsWith('/delivery/artifacts/builds') && r.request().postDataJSON().search === 'Partial')
    await search.fill('Partial')
    await partial
    const build = box(page, '来源构建')
    await build.press('Enter')
    const partialMenu = await settledMenu(page, build, '来源构建')
    await partialMenu.locator('.ant-select-item-option:visible').filter({ hasText: ambiguous.runId }).first().waitFor()
    await build.press('Enter')
    await click('填入产物版本')
    await page.getByText(/有多个候选，请选择具体版本/).waitFor()
    await page.getByText(/缺少可用版本，请补选/).waitFor()
    assert.equal(await button(page, '手动启动').isDisabled(), true)
    const searched = page.waitForResponse(r => r.url().endsWith('/delivery/artifacts/builds') && r.request().postDataJSON().search === 'Release')
    await search.fill('Release')
    await searched
    const select = box(page, '来源构建')
    await select.press('Enter')
    const menu = await settledMenu(page, select, '来源构建')
    await menu.locator('.ant-select-item-option:visible').filter({ hasText: run.runId }).first().waitFor()
    await select.press('Enter')
    await click('填入产物版本')
    await page.getByText(/已按构建记录填入 2 项/).waitFor()
    assert.ok(searches.some(v => v.projectId === projectId && v.runId === run.runId && v.products.length === 2))
    await click('手动启动')
    const review = page.getByRole('dialog', { name: '核对手动运行' })
    await review.waitFor()
    for (const item of results) await review.getByTitle(item.digest, { exact: true }).first().waitFor()
    assert.equal(await button(review, '确认启动').isEnabled(), true)
    await button(review, '取消').click()
    await page.getByRole('tab', { name: '触发规则' }).click()
    await click('按上游结果运行')
    await page.getByText(/该入口接收产物，仅在上游成功时运行/).waitFor()
    assert.equal(await page.getByRole('combobox', { name: '上游运行结果' }).isDisabled(), true)
    const response = page.waitForResponse(r => r.url().endsWith('/engine/version') && r.request().postDataJSON().id === id)
    await choose(page, '选择项目父图', name + ' · v1')
    await response
    await choose(page, '接收上游产物', '历史产物')
    await choose(page, '选择上游产物', 'done → 后端')
    await choose(page, '再传一个产物', '部署产物 2')
    await choose(page, '选择上游产物 2', 'done → 网站')
    const trial = page.waitForResponse(r => r.url().endsWith('/engine/rules/trial'))
    await click('无副作用试算')
    const spec = (await trial).request().postDataJSON()
    assert.equal(spec.artifact, undefined)
    assert.deepEqual(spec.artifacts.map(m => [m.parameter, m.output]), [['artifact', 'product_app_id'], ['artifact_2', 'product_www_id']])
    await page.getByText(/试算通过/).waitFor()
    await click('保存规则')
    await button(page, '启用规则').waitFor()
    await page.getByText('上游产物 done.product_www_id → artifact_2', { exact: true }).waitFor()
    assert.deepEqual(errors, [])
    await page.close()
    console.log('Desktop multi-product publication, build lookup, filled original digests and review passed')
  }, undefined, 'complete')
} finally {
  await browser.close()
}
