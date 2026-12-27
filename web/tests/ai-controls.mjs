import assert from 'node:assert/strict'
import { withHost } from './runtime.mjs'
import { acknowledge, api, apply, assign, bootstrap, button, choose, enable, member, noOverflow, settledDialog, text } from './live.mjs'

export async function checkControls(browser, tag) {
  await withHost('dist-' + tag, async (url, code) => {
    const errors = []
    const admin = await browser.newPage()
    const manager = await browser.newPage({ viewport: { width: 390, height: 830 } })
    const owner = await browser.newPage({ viewport: { width: 320, height: 740 } })
    const reviewer = await browser.newPage()
    for (const page of [manager, owner, reviewer]) {
      page.setDefaultTimeout(15000)
      page.on('pageerror', e => errors.push(e.name))
    }
    await bootstrap(admin, url, code)
    await enable(admin, url, 'vault', 'engine', 'ai')
    if (tag === 'complete') await enable(admin, url, 'catalog', 'nodes', 'ssh', 'services', 'logs', 'ops')
    const m = await member(admin, manager, url, 'operator', '工具配置人')
    const o = await member(admin, owner, url, 'ownerctl', '运行发起人')
    const r = await member(admin, reviewer, url, 'reviewer', '独立复核人')
    const base = ['ai.use', 'engine.read']
    await assign(admin, url, m.id, '受限策略', [...base, 'ai.configure'])
    await assign(admin, url, o.id, '发起运行', [...base, 'ai.request', 'engine.edit', 'engine.create', 'engine.publish'])
    const execution = await assign(admin, url, o.id, '执行授权', ['engine.read', 'engine.run'])
    await assign(admin, url, r.id, '受限复核', [...base, 'ai.review'])
    const draft = {
      nodes: [
        { id: 'start', type: 'engine.start', version: 1, sources: ['MANUAL'], x: 0, y: 0 },
        { id: 'end', type: 'engine.end', version: 1, sources: [], x: 200, y: 0 },
      ], edges: [{ from: 'start', to: 'end' }],
    }
    const graph = await api(owner, url, 'engine/save', { name: '受限计算', draft })
    const { plan } = await api(owner, url, 'engine/preview', { id: graph.id, revision: graph.revision, name: graph.name, draft })
    await api(owner, url, 'engine/publish', { id: graph.id, revision: graph.revision, digest: plan.digest })
    const current = (await api(owner, url, 'engine'))[0]
    const config = await api(manager, url, 'ai/controls')
    assert.equal(config.tools.length, tag === 'complete' ? 3 : 1)
    assert.deepEqual(config.grants, [])
    await api(owner, url, 'ai/controls/propose', { key: 'a'.repeat(18), command: 'arbitrary' }, 400)
    await manager.goto(url + '/console/ai')
    await choose(manager, '授权成员', '运行发起人 · ' + o.id.slice(-6))
    await choose(manager, '授权目标', '受限计算 · 修订 ' + current.revision)
    await button(manager, '启用受限工具').click()
    await apply(manager, m.password)
    await text(manager, '已启用受限工具').waitFor()
    await noOverflow(manager)
    await owner.goto(url + '/console/ai')
    await button(owner, '提案与复核').click()
    await text(owner, '预览受限操作').click()
    await noOverflow(owner)
    const [submission] = await Promise.all([
      owner.waitForResponse(r => r.url().endsWith('/ai/controls/propose')),
      button(owner, '提交独立复核').click(),
    ])
    assert.equal(submission.status(), 200)
    assert.deepEqual(Object.keys(submission.request().postDataJSON()).sort(), ['key', 'policy'])
    await text(owner, '等待独立复核').waitFor()
    assert.equal(await button(owner, '通过独立复核').count(), 0)
    assert.equal((await api(owner, url, 'engine/history', { id: graph.id })).length, 0)
    await reviewer.goto(url + '/console/ai')
    await button(reviewer, '通过独立复核').waitFor()
    await reviewer.goto(url + '/console/tasks')
    await reviewer.getByRole('button', { name: /待我审批.*1/ }).click()
    await reviewer.getByRole('link', { name: '前往审批' }).click()
    assert.ok(new URL(reviewer.url()).searchParams.get('control'))
    await button(reviewer, '通过独立复核').click()
    await apply(reviewer, r.password)
    await text(reviewer, '复核通过，等待本人执行').waitFor()
    assert.equal(await button(reviewer, '执行已复核操作').count(), 0)
    await button(owner, '刷新受限提案').click()
    await button(owner, '执行已复核操作').click()
    const preview = await settledDialog(owner)
    await button(preview, '取消').click()
    await preview.waitFor({ state: 'hidden' })
    assert.deepEqual(await api(owner, url, 'engine/history', { id: graph.id }), [])
    await button(owner, '执行已复核操作').click()
    await acknowledge(owner, '/ai/controls/review')
    await button(owner, '核对原回执').click()
    await text(owner, '已核对原回执 · 执行成功').waitFor()
    await noOverflow(owner)
    const results = await api(owner, url, 'engine/history', { id: graph.id })
    assert.equal(results.length, 1)
    await owner.getByRole('link', { name: '查看原运行', exact: true }).click()
    await owner.waitForURL(u => u.searchParams.get('run') === results[0].id && u.searchParams.get('graph') === graph.id)
    // A pending request can lose its basis while the independent reviewer
    // still has the right to reject it. Neither page may offer approval.
    await owner.goto(url + '/console/ai')
    await button(owner, '提案与复核').click()
    await button(owner, '提交独立复核').click()
    await text(owner, '等待独立复核').waitFor()
    await api(admin, url, 'iam/bindings/revoke', { id: execution.id, revision: execution.revision })
    await reviewer.goto(url + '/console/tasks?view=reviews')
    await text(reviewer, '仅可驳回').waitFor()
    assert.equal(await reviewer.getByRole('link', { name: '前往审批' }).count(), 0)
    await reviewer.getByRole('link', { name: '前往驳回' }).click()
    await button(reviewer, '驳回受限提案').waitFor()
    assert.equal(await button(reviewer, '通过独立复核').count(), 0)
    await button(reviewer, '驳回受限提案').click()
    await acknowledge(reviewer, '/ai/controls/review')
    await text(reviewer, '已驳回').waitFor()
    await button(reviewer, '返回任务中心').click()
    await text(reviewer, '当前没有待你处理的审批。').waitFor()
    assert.equal((await api(owner, url, 'engine/history', { id: graph.id })).length, 1)
    await button(manager, '关闭受限工具').click()
    await acknowledge(manager, '/ai/controls/policy/review')
    await text(manager, '已关闭受限工具').waitFor()
    assert.deepEqual((await api(owner, url, 'ai/controls')).grants, [])
    assert.deepEqual(errors, [])
    for (const page of [admin, owner, manager, reviewer]) await page.close()
    console.log(tag, 'restricted policies, independent approval and original run receipt passed')
  }, run => run('setup-code'), tag)
}
