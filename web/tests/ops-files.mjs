import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { button, field, noOverflow, text } from './live.mjs'

// Synthetic read receipts let the browser exercise two divergent hosts and
// stale baselines. Never create a file, connect to SSH or dispatch a job.
export async function compareFiles(page, url, first, second) {
  const id = 'ops-read-fixture'
  const targets = [{ node: first.id, name: '参考机' }, { node: second.id, name: '目标机' }]
  const definition = { name: '配置对照', nodes: targets.map(v => v.node), kind: 'read', path: 'app/demo.conf',
    threshold: 1, batches: [2], command: '', content: '', cron: '', missed: '', zone: '', baseline: '' }
  const digest = value => createHash('sha256').update(value).digest('hex')
  const results = ['enabled=true\n', 'enabled=false\n'].map((output, i) => ({
    node: targets[i].node, batch: 1, exit: 0, attempt: 1, status: 'success', output, before: digest(output), after: digest(output),
  }))
  const summary = { id, revision: 4, status: 'success', member: 'fixture', startedAt: Date.now(), name: definition.name, failed: 0, unconfirmed: 0, pending: 0 }
  const paths = ['detail', 'expand', 'preview', 'apply'].map(key => url + '/api/v1/ops/' + key)
  let submitted = 0
  const fileActions = targets.map(({ node }) => ({ node, mode: 'compare', reason: '' }))
  await page.route(paths[0], route => route.fulfill({ json: { targets, definition, results, summary, fileActions, history: [] } }))
  await page.route(paths[1], route => route.fulfill({ json: { targets: [targets[1]], excluded: [] } }))
  await page.route(paths[2], route => route.fulfill({ json: { targets: [{ ...targets[1], before: digest('different') }] } }))
  await page.route(paths[3], route => { submitted++; return route.abort() })
  try {
    await page.goto(url + '/console/ops?run=' + id)
    await field(page, '选择 目标机').check()
    await text(page, '逐行对照 · 新增 1 行 · 移除 1 行').click()
    await page.getByText(/− 1 │ enabled=false\s+\+ 1 │ enabled=true/).waitFor()
    await noOverflow(page)
    await button(page, '向所选服务器分发（1）').click()
    assert.equal(await field(page, '新文件内容').inputValue(), 'enabled=true\n')
    assert.equal(await field(page, '相对文件路径').inputValue(), 'app/demo.conf')
    await button(page, '预检执行').click()
    await text(page, '目标文件自上次对比后已变化，请重新读取和对比。未提交本次写入。').waitFor()
    assert.equal(submitted, 0)
    await button(page, '取消').click()
    results[0].output = '[已脱敏]'
    await page.reload()
    await text(page, '空文件或无法验证原文完整性，仅供对照，不能作为下发内容。').waitFor()
    assert.equal(await field(page, '选择 目标机').count(), 0)
    await field(page, '使用本地参考文件').check()
    await field(page, '导入配置文件').setInputFiles({ name: 'local.json', mimeType: 'application/json', buffer: Buffer.from('invalid') })
    await field(page, '检查 JSON 语法').check()
    await text(page, '请先修正参考文件的 JSON 语法。').waitFor()
    await field(page, '选择 目标机').check()
    assert.ok(await button(page, '向所选服务器分发（1）').isDisabled())
    await field(page, '检查 INI 语法').check()
    await field(page, '新文件内容').fill('[app]\nmode=pilot\nmode=repeat')
    await text(page, '第 3 行与第 2 行在同一节中重复定义了键。').waitFor()
    await field(page, '选择 目标机').check()
    assert.ok(await button(page, '向所选服务器分发（1）').isDisabled())
    await field(page, '新文件内容').fill('[app]\nmode=pilot')
    await text(page, 'INI 语法通过').waitFor()
    await field(page, '检查 JSON 语法').check()
    await field(page, '新文件内容').fill('{"ready":true}')
    await text(page, 'JSON 语法通过').waitFor()
    await field(page, '选择 目标机').check()
    await noOverflow(page)
    await button(page, '向所选服务器分发（1）').click()
    assert.equal(await field(page, '新文件内容').inputValue(), '{"ready":true}')
    await text(page, 'JSON 语法通过').waitFor()
    assert.ok(!await field(page, '新文件内容').isEditable())
    assert.equal(await button(page, '保存方案').count(), 0)
    assert.equal(submitted, 0)
    await button(page, '取消').click()

    definition.kind = 'write'
    Object.assign(results[0], { backup: true, changed: true, before: 'missing', output: '' })
    await page.unroute(paths[2])
    let preview
    await page.route(paths[2], route => {
      preview = route.request().postDataJSON()
      return route.fulfill({ status: 409, json: { code: 'conflict' } })
    })
    await page.reload()
    await text(page, '恢复将移除本次新建的文件。').waitFor()
    await button(page, '预检恢复上一版').click()
    await text(page, '文件、备份或服务器信息已变化，未执行恢复。请核对当前文件和最新分发记录。').waitFor()
    assert.equal(preview.definition.restoreRun, id)
    assert.deepEqual(preview.definition.nodes, [first.id])
    assert.equal(preview.definition.baseline, results[0].after)
    assert.equal(preview.definition.content, '')
    assert.equal(submitted, 0)
    await noOverflow(page)
  } finally {
    for (const path of paths) await page.unroute(path)
  }
}
