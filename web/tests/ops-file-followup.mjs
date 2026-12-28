import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { launch, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, choose, enable, field, member, noOverflow, text } from './live.mjs'
import { compareFiles } from './ops-files.mjs'

// All receipts and dispatch endpoints are simulated. The desktop browser
// uses an isolated local host for the actual session and object selection.
const browser = await launch()
try {
  await withHost('dist-ops', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: { width: 1366, height: 900 } })
    const errors = []
    page.setDefaultTimeout(15000)
    page.on('pageerror', err => errors.push(err.name))
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'vault', 'ssh', 'services', 'logs', 'ops')
    const user = await member(admin, page, url, 'fileuser', '配置维护')
    await assign(admin, url, user.id, '配置分发', ['nodes.types', 'nodes.define', 'nodes.create', 'nodes.read',
      'ops.read', 'ops.command', 'ops.file_read', 'ops.file_write', 'ops.schedule'])
    const type = await api(page, url, 'nodes/types/publish', {
      definition: { name: '计算资源', kind: 'server', schema: { properties: [], events: [], actions: [] } },
    })
    const create = (name, ip) => api(page, url, 'nodes/save', { change: { action: 'create', name, typeId: type.id, version: 1,
      endpoints: [{ label: '主连接', host: ip, port: 22, transport: 'ssh', capabilities: [] }] } })
    const first = await create('已写入', '127.0.0.1'), second = await create('冲突机', '127.0.0.2')
    await page.goto(url + '/console/ops')
    await button(page, '新建方案').click()
    await choose(page, '操作类型', '写入文件')
    await field(page, '新文件内容').fill('port=80\nport=81')
    await field(page, '检查 INI 语法').check()
    await text(page, '第 2 行与第 1 行在同一节中重复定义了键。').waitFor()
    await field(page, '检查 JSON 语法').check()
    assert.equal(await field(page, '检查 INI 语法').isChecked(), false)
    await field(page, '新文件内容').fill('{"enabled":true}')
    await text(page, 'JSON 语法通过').waitFor()
    await choose(page, '操作类型', '读取文件')
    await choose(page, '操作类型', '写入文件')
    assert.equal(await field(page, '检查 JSON 语法').isChecked(), false)
    await button(page, '取消').click()
    await compareFiles(page, url, first, second)

    const id = 'file-write-fixture', digest = v => createHash('sha256').update(v).digest('hex')
    const path = 'app/settings.ini', content = '[main]\nport=80'
    const rows = [
      [first.id, '已写入', 'success', 'reload', ''],
      [second.id, '冲突机', 'blocked', 'retry', ''],
      ['uncertain', '待核对机', 'unknown', '', 'unknown'],
      ['checksum', '同内容机', 'success', '', 'unchanged'],
      ['denied', '已撤权机', 'failed', '', 'permission'],
    ]
    const targets = rows.map(([node, name]) => ({ node, name, nodeRevision: 1, bindingRevision: 1, credentialVersion: 2,
      batch: 1, before: node === 'checksum' ? digest(content) : digest(node) }))
    const fileActions = rows.map(([node, , , mode, reason]) => ({ node, mode, reason }))
    const results = rows.map(([node, , status], i) => ({ node, status, exit: status === 'success' ? 0 : -1, attempt: 1, batch: 1, output: '',
      before: targets[i].before, after: status === 'success' ? digest(content) : '', changed: node === first.id, retryable: false }))
    const definition = { id: 'scheduled', revision: 4, kind: 'write', name: '策略分发', nodes: targets.map(v => v.node),
      snapshotId: 'old-group', threshold: 1, batches: [5], path, content, validation: 'INI', command: '', baseline: '',
      cron: '0 9 * * *', zone: 'Asia/Shanghai', missed: 'skip' }
    const summary = { id, revision: 7, status: 'review', name: definition.name, startedAt: Date.now(), failed: 2, unconfirmed: 1, pending: 0 }
    const ops = url + '/api/v1/ops/'
    const previews = [], reviews = [], applies = []
    let confirmed, malformed = false
    await page.route(ops + 'detail', route => {
      const done = route.request().postDataJSON().id === 'reload-confirmed'
      return route.fulfill({ json: done ? { summary: { ...summary, id: 'reload-confirmed', status: 'success',
        name: '已确认重载', unconfirmed: 0, failed: 0 }, definition: confirmed.definition,
        targets: confirmed.targets, results: [{ ...results[0], output: 'ok' }], history: [], fileSource: confirmed.fileSource } :
        { summary, definition, results, fileActions, targets, history: [] } })
    })
    await page.route(ops + 'expand', route => {
      const { nodes } = route.request().postDataJSON()
      return route.fulfill({ json: { targets: targets.filter(t => nodes.includes(t.node)), excluded: [],
        commands: [{ id: 'reload-app', description: '重载服务配置', timeoutSeconds: 5, presets: [] }] } })
    })
    await page.route(ops + 'preview', route => {
      const input = route.request().postDataJSON()
      previews.push(input)
      const reload = input.fileSource.mode === 'reload'
      confirmed = { ...input, id: reload ? 'reload-preview' : 'retry-preview', requiresConfirmation: !malformed, requiresProof: false,
        run: undefined, targets: [{ ...targets[reload ? 0 : 1], changed: !reload, before: reload ? digest(content) : digest('later'),
          sourceDigest: reload ? digest(content) : targets[1].before }] }
      return route.fulfill({ json: confirmed })
    })
    await page.route(ops + 'review', route => {
      reviews.push(route.request().postDataJSON())
      return route.fulfill({ json: { token: 'test-acknowledgement' } })
    })
    await page.route(ops + 'apply', route => {
      applies.push(route.request().postDataJSON())
      return route.fulfill({ json: { runId: 'reload-confirmed' } })
    })
    await page.goto(url + '/console/ops?run=' + id)
    const card = page.getByRole('region', { name: '配置分发处置' })
    await card.waitFor()
    assert.equal(await card.getByRole('checkbox').count(), 2)
    for (const reason of ['未确认实际结果，请先核对服务器', '内容未变，无需重载', '缺少所需的文件、命令或 SSH 权限']) {
      await text(card, '已排除 · ' + reason).waitFor()
    }
    await field(page, '重新预览 冲突机').check()
    await field(page, '准备重载 已写入').check()
    await button(card, '重新预览失败机（1）').click()
    await text(page, '重新预览分发').waitFor()
    assert.equal(await field(page, '新文件内容').inputValue(), content)
    assert.ok(!await field(page, '新文件内容').isEditable())
    assert.ok(!await field(page, '相对文件路径').isEditable())
    assert.equal(await button(page, '保存方案').count(), 0)
    assert.equal(await field(page, '启用定时计划').count(), 0)
    assert.equal(previews.length, 0)
    await button(page, '预检执行').click()
    const dialog = page.getByRole('dialog')
    await dialog.getByText(/原预期摘要 .*文件已变化/).waitFor()
    assert.deepEqual(previews[0].definition.nodes, [second.id])
    assert.equal(previews[0].definition.validation, 'INI')
    assert.equal(previews[0].definition.snapshotId, undefined)
    assert.equal(previews[0].definition.cron, '')
    assert.deepEqual(previews[0].fileSource, { mode: 'retry', run: { id, revision: 7 }, path })
    await button(dialog, '取消').click()
    await dialog.waitFor({ state: 'hidden' })
    await button(page, '取消').click()
    await field(page, '准备重载 已写入').check()
    await button(card, '准备重载命令（1）').click()
    await text(page, '重载命令草稿').waitFor()
    await text(page, '主机检查通过').waitFor()
    assert.ok(await button(page, '预检执行').isDisabled())
    assert.equal(await button(page, '命令广播').count(), 0)
    assert.equal(previews.length, 1)
    await choose(page, '命令名称', 'reload-app')
    malformed = true
    await button(page, '预检执行').click()
    await text(page, '预检未能确认原任务、文件摘要或所选服务器。请刷新后重新核对。未提交本次操作。').waitFor()
    assert.equal(applies.length, 0)
    malformed = false
    await button(page, '预检执行').click()
    await button(dialog, '确认执行').waitFor()
    assert.equal(previews[2].definition.command, 'reload-app')
    assert.equal(previews[2].definition.path, '')
    assert.equal(previews[2].definition.content, '')
    assert.deepEqual(previews[2].definition.nodes, [first.id])
    assert.deepEqual(previews[2].fileSource, { mode: 'reload', run: { id, revision: 7 }, path })
    assert.equal(reviews.length + applies.length, 0)
    await button(dialog, '确认执行').click()
    await text(page, '已确认重载').waitFor()
    assert.deepEqual(reviews, [{ id: 'reload-preview' }])
    assert.equal(applies.length, 1)
    assert.equal(applies[0].id, 'reload-preview')
    await noOverflow(page)
    assert.deepEqual(errors, [])
    console.log('Ops compared-file checks, selected conflict retry and explicitly confirmed reload passed')
  }, run => run('setup-code'), 'ops')
} finally {
  await browser.close()
}
