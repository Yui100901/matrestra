import assert from 'node:assert/strict'
import { withHost } from './runtime.mjs'
import { acknowledge, api, assign, bootstrap, button, check, choose, enable, field, member, noOverflow, settledDialog, text } from './live.mjs'

export async function checkApproval(browser, tag) {
  await withHost('dist-' + tag, async (url, code, runtime) => {
    const errors = []
    const admin = await browser.newPage()
    const manager = await browser.newPage()
    const editor = await browser.newPage({ viewport: { width: 390, height: 830 } })
    const reviewer = await browser.newPage()
    for (const page of [manager, editor, reviewer]) {
      page.on('pageerror', e => errors.push(e.name))
      page.setDefaultTimeout(15000)
    }
    await bootstrap(admin, url, code)
    await enable(admin, url, 'vault', 'engine', 'ai')
    const m = await member(admin, manager, url, 'manager', '工具管理员')
    const e = await member(admin, editor, url, 'editor', '图编辑者')
    const r = await member(admin, reviewer, url, 'auditor', '独立审批人')
    const common = ['ai.use', 'engine.read']
    await assign(admin, url, m.id, '工具策略', [...common, 'ai.tools'])
    await assign(admin, url, e.id, '草稿编辑', [...common, 'ai.propose', 'engine.edit', 'engine.create'])
    await assign(admin, url, r.id, '草稿审批', [...common, 'ai.approve'])
    const graph = await api(editor, url, 'engine/save', {
      name: '预发布检查',
      draft: {
        nodes: [
          { id: 'start', type: 'engine.start', version: 1, sources: ['MANUAL'], x: 0, y: 0 },
          { id: 'end', type: 'engine.end', version: 1, sources: [], x: 180, y: 0 },
        ], edges: [{ from: 'start', to: 'end' }],
      },
    })
    const target = { id: graph.id }
    const tool = 'graph.save_draft'
    const before = await api(editor, url, 'ai/tools')
    assert.deepEqual(before.installed, [])
    await manager.goto(url + '/console/ai')
    await choose(manager, '发起成员', '图编辑者 · ' + e.id.slice(-6))
    await choose(manager, '授权执行图', '预发布检查 · 修订 1')
    await button(manager, '启用草稿工具').click()
    await acknowledge(manager, '/ai/tools/review')
    await text(manager, '草稿工具已启用 · 策略修订 1').waitFor()
    await noOverflow(manager)

    await editor.goto(url + '/console/ai')
    await check(editor, '生成执行图草稿').check()
    await editor.getByText(/生成方式与目标图/).click()
    await choose(editor, '核对目标图', '预发布检查 · 修订 1')
    await field(editor, '本轮问题').fill('并行等待，汇合后结束')
    await button(editor, '生成并检查').click()
    const [submission] = await Promise.all([
      editor.waitForResponse(r => r.url().endsWith('/ai/proposals/submit')),
      button(editor, '提交保存提案').click(),
    ])
    assert.equal(submission.status(), 200)
    assert.deepEqual(Object.keys(submission.request().postDataJSON()).sort(), ['tool', 'turnId'])
    await text(editor, '保存命令未发出').waitFor()
    await noOverflow(editor)
    const queue = await api(editor, url, 'ai/proposals')
    assert.equal(queue.items.length, 1)
    const { id, turnId } = queue.items[0]
    assert.equal(await button(editor, '批准提案').count(), 0)
    await api(manager, url, 'ai/proposals/detail', { id }, 403)
    await assign(admin, url, m.id, '兼任审批人', [...common, 'ai.approve'])
    assert.equal((await api(manager, url, 'ai/proposals/reviews', { summaryOnly: true })).total, 0)
    await manager.goto(url + '/console/ai?proposal=' + id)
    await text(manager, '保存命令未发出').waitFor()
    for (const label of ['批准提案', '驳回提案']) assert.equal(await button(manager, label).count(), 0)
    for (const action of ['approve', 'reject']) {
      const decision = { id, action, revision: 1 }
      await api(manager, url, 'ai/proposals/review', { decision }, 403)
      await api(manager, url, 'ai/proposals/apply', { decision, token: '' }, 403)
    }
    await manager.goto(url + '/console/ai?section=tools')
    await api(reviewer, url, 'ai/proposals/submit', { tool, turnId }, 403)
    await api(editor, url, 'ai/proposals/submit', { tool, turnId, draft: {}, graphId: graph.id }, 400)
    await api(editor, url, 'ai/proposals/submit', { tool: 'graph.publish', turnId }, 400)
    await api(editor, url, 'ai/proposals/apply', { decision: { id, revision: 1, action: 'execute', source: 'WEBHOOK' }, token: '' }, 400)

    await reviewer.goto(url + '/console/ai')
    await button(reviewer, '查看提案').click()
    await button(reviewer, '批准提案').waitFor()
    await reviewer.goto(url + '/console/tasks?view=reviews')
    await reviewer.getByRole('link', { name: '前往审批' }).click()
    assert.ok(new URL(reviewer.url()).searchParams.get('proposal'))
    await button(reviewer, '批准提案').click()
    const preview = await settledDialog(reviewer)
    await button(preview, '取消').click()
    await preview.waitFor({ state: 'hidden' })
    assert.equal((await api(reviewer, url, 'ai/proposals/detail', { id })).proposal.state, 'pending')
    await button(reviewer, '批准提案').click()
    await acknowledge(reviewer, '/ai/proposals/review')
    await text(reviewer, '已批准，等待发起人保存').first().waitFor()
    assert.equal(await button(reviewer, '保存未发布草稿').count(), 0)
    assert.equal((await api(reviewer, url, 'engine/detail', target)).revision, 1)
    // Grant changes refresh open workspaces. Reopen this exact operation
    // in the original browser session, without proposing it a second time.
    await editor.goto(url + '/console/ai?section=reviews')
    await field(editor, '操作编号').fill(id)
    await button(editor, '查询原回执').click()
    await button(editor, '保存未发布草稿').click()
    await noOverflow(editor)

    // Let the real handler commit, then drop the response. The UI must query
    // the original operation, never replay the mutation or use a new id.
    let submits = 0
    await editor.route('**/api/v1/ai/proposals/apply', async route => {
      submits++
      const response = await route.fetch({ maxRetries: 0 })
      assert.equal(response.status(), 200)
      await route.abort('failed')
    })
    await acknowledge(editor, '/ai/proposals/review')
    await text(editor, '已保存未发布草稿 · 修订 2').waitFor()
    await editor.getByText('已按操作编号重新查询', { exact: false }).waitFor()
    await noOverflow(editor)
    assert.equal(submits, 1)
    assert.equal(await button(editor, '保存未发布草稿').count(), 0)
    await button(manager, '关闭草稿工具').click()
    await acknowledge(manager, '/ai/tools/review')
    await text(manager, '草稿工具已关闭 · 策略修订 2').waitFor()
    await runtime.restart()
    await editor.reload()
    await field(editor, '操作编号').fill(id)
    await button(editor, '查询原回执').click()
    await text(editor, '已保存未发布草稿 · 修订 2').waitFor()
    const detail = await api(editor, url, 'ai/proposals/detail', { id })
    assert.equal(detail.proposal.receipt.operationId, id)
    assert.equal(detail.proposal.receipt.state, 'committed')
    assert.deepEqual(detail.proposal.actions, [])
    const after = await api(editor, url, 'engine/detail', target)
    assert.equal(after.revision, 2)
    assert.equal(after.latest, 0)
    assert.deepEqual(after.versions, [])
    assert.deepEqual(after.draft, detail.report.draft)
    assert.deepEqual(await api(editor, url, 'engine/history', target), [])
    assert.equal(submits, 1)
    assert.equal(after.replaced.operationId, id)
    assert.equal(after.replaced.revision, 1)
    assert.equal((await api(reviewer, url, 'engine/detail', target)).replaced, undefined)
    const stop = await api(admin, url, 'modules/ai/preview', { enable: false })
    await api(admin, url, 'modules/apply', { token: stop.token })
    await editor.goto(url + '/console/engine?graph=' + graph.id)
    await button(editor, '更多工具').click()
    const restore = editor.getByRole('menuitem', { name: '取回替换前草稿', exact: true })
    await restore.click()
    await text(editor, '已取回修订 1 到当前画布。核对后保存草稿才会写入新修订。').waitFor()
    assert.equal((await api(editor, url, 'engine/detail', target)).revision, 2)
    await button(editor, '保存草稿').click()
    await text(editor, '草稿已保存 · 修订 3').waitFor()
    const restored = await api(editor, url, 'engine/detail', target)
    assert.deepEqual(restored.draft, after.replaced.draft)
    assert.equal(restored.replaced, undefined)
    assert.equal(restored.latest, 0)
    assert.deepEqual(await api(editor, url, 'engine/history', target), [])
    await button(editor, '更多工具').click()
    await editor.getByRole('menuitem', { name: '追加模板', exact: true }).waitFor()
    assert.equal(await restore.count(), 0)
    await editor.keyboard.press('Escape')
    assert.deepEqual(errors, [])
    await noOverflow(editor)
    await Promise.all([admin, manager, reviewer, editor].map(p => p.close()))
    console.log(tag, 'independent approval, lost response, restart receipt and manual recovery passed')
  }, run => run('setup-code'), tag)
}
