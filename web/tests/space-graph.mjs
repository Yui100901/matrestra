import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, enable, member, noOverflow, text } from './live.mjs'
const browser = await launch()
try {
  await withHost('dist-engine', async (url, code) => {
    const admin = await browser.newPage({ viewport: { width: 1440, height: 900 } })
    const page = await browser.newPage({ viewport: { width: 1440, height: 900 } })
    page.setDefaultTimeout(19000)
    const errors = []
    page.on('pageerror', e => errors.push(e.name))
    await bootstrap(admin, url, code)
    await enable(admin, url, 'engine')
    const u = await member(admin, page, url, 'operator', '执行者')
    await assign(admin, url, u.id, '设计与执行', ['engine.create', 'engine.read', 'engine.edit', 'engine.publish', 'engine.run', 'engine.rules', 'engine.invoke'])
    const steps = { name: '复核流程', draft: { nodes: [
        { id: 'entry', type: 'engine.start', version: 1, sources: ['MANUAL'] },
        { id: 'wait', type: 'engine.wait', version: 1, inputs: [{ name: 'seconds', value: '300' }] },
        { id: 'end', type: 'engine.end', version: 1 },
      ], edges: [{ from: 'entry', to: 'wait' }, { from: 'wait', to: 'end' }] } }
    const saved = await api(page, url, 'engine/save', steps)
    const revision = { id: saved.id, revision: saved.revision }
    const preview = await api(page, url, 'engine/preview', { ...steps, ...revision })
    await api(page, url, 'engine/publish', { ...revision, digest: preview.plan.digest })
    const active = await api(page, url, 'engine/start', { id: saved.id, version: 1, entry: 'entry', key: 'check-review', inputs: [] })
    const detail = await api(page, url, 'engine/progress', { id: active.id })
    const path = url + '/console/engine?graph=' + saved.id + '&run=' + active.id
    await page.goto(path)
    await text(page, '运行结果 · 执行中').waitFor()
    assert.equal(await button(page, '关闭已核对的运行').count(), 0)
    let checked = false
    // Simulate stale UI information only; the host owns the actual waiting run and must deny closure.
    await page.route('**/api/v1/engine/progress', route => route.fulfill({ json: {
      ...detail, run: { ...detail.run, status: 'review' }, canAbandon: checked,
      attempts: [{ node: 'wait', iteration: 0, generation: 1, status: 'review', checked, operation: 'review-operation' }],
    } }))
    await page.reload()
    await text(page, '仍有待核对的外部结果').waitFor()
    assert.equal(await button(page, '关闭已核对的运行').count(), 0)
    checked = true
    await button(page, '刷新运行').click()
    await button(page, '关闭已核对的运行').click()
    await button(page,'确认关闭运行').waitFor()
    await page.getByText(/仅将这次运行标为已取消/).waitFor()
    await noOverflow(page)
    const [response] = await Promise.all([page.waitForResponse('**/api/v1/engine/abandon'), button(page,'确认关闭运行').click()])
    assert.equal(response.status(), 409)
    const actual = await api(page, url, 'engine/progress', { id: active.id })
    assert.equal(actual.run.status, 'running')
    assert.deepEqual(errors, [])
    console.log('Desktop graph review and server recheck passed')
  }, run => run('setup-code'), 'engine')
} finally { await browser.close() }
