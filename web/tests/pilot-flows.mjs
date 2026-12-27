// Map the legacy quality gate and ENV branch onto a versioned API entry.
// No deployment is performed here. Production still needs independent review.
import assert from 'node:assert/strict'
import { nodeOf } from '../src/features/engine/model.ts'
import { launch, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, check, choose, enable, field, member, noOverflow, settledDialog, text } from './live.mjs'

function destination(id, y, decision) {
  return { ...nodeOf(id, 'engine.end', 750, y),
    inputs: [{ name: 'decision', value: decision }],
    outputs: [{ name: 'decision', label: '下一步', kind: 'text', required: true }] }
}
const draft = {
  nodes: [
    { ...nodeOf('start', 'engine.start', 0, 0), sources: ['API'], parameters: [
      { name: 'passed', kind: 'boolean', label: '检查通过', required: true, default: 'false' },
      { name: 'env', kind: 'text', label: '目标环境', required: true, default: 'dev' },
    ] },
    { ...nodeOf('gate', 'engine.branch', 250, 0), inputs: [{ name: 'condition', from: 'start', port: 'passed' }] },
    { ...nodeOf('route', 'engine.switch', 500, -100), inputs: [{ name: 'case', from: 'start', port: 'env' }] },
    destination('stop', 200, 'stop'), destination('request', -200, 'request_approval'), destination('test', 0, 'test_only'),
  ],
  edges: [
    { from: 'start', to: 'gate' },
    { from: 'gate', to: 'route', when: 'true' }, { from: 'gate', to: 'stop', when: 'false' },
    { from: 'route', to: 'request', when: 'prod' }, { from: 'route', to: 'test', when: 'default' },
  ],
}
async function invoke(page, reason) {
  await button(page, '核对调用').click()
  const review = await settledDialog(page, { name: '确认调用 API 规则' })
  const [res] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith('/api/v1/engine/invoke')),
    button(review, '确认调用').click(),
  ])
  assert.equal(res.status(), 200)
  const reply = await res.json()
  assert.equal(reply.reason, reason)
  await review.waitFor({ state: 'hidden' })
  if (reply.runId) {
    const link = page.getByRole('link', { name: '查看本次运行' })
    await link.waitFor()
    assert.equal(new URL(await link.getAttribute('href'), page.url()).searchParams.get('run'), reply.runId)
  } else {
    await text(page, '幂等键对应的输入或版本不同，未启动').waitFor()
  }
  return reply.runId
}

const tag = process.env.MATRESTRA_TEST_FLOWS_TAG || 'complete'
assert.ok(['engine', 'complete'].includes(tag))
const browser = await launch()
try {
  await withHost('dist-' + tag, async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: { width: 390, height: 844 } })
    page.setDefaultTimeout(15000)
    const errors = []
    page.on('pageerror', e => errors.push(e.name))
    await bootstrap(admin, url, code)
    if (tag === 'complete') {
      await enable(admin, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery', 'scenes', 'containers')
    } else await enable(admin, url, 'engine')
    const audit = await browser.newPage()
    const observer = await member(admin, audit, url, 'evidence', '记录复核')
    await assign(admin, url, observer.id, '记录复核', ['platform.audit'])
    const user = await member(admin, page, url, 'gates', '试点流程')
    await assign(admin, url, user.id, '合成样本', ['engine.create', 'engine.read', 'engine.edit', 'engine.publish', 'engine.run', 'engine.rules', 'engine.invoke'])
    const catalog = await api(page, url, 'engine/steps')
    const kinds = catalog.map(v => v.type)
    const needed = [...new Set(draft.nodes.map(v => v.type))]
    if (tag === 'complete') needed.push('delivery.shell', 'delivery.deploy', 'containers.build', 'containers.deploy')
    for (const kind of needed) assert.ok(kinds.includes(kind), kind)
    console.log(tag, 'catalog', kinds.length, kinds.join(','))
    const saved = await api(page, url, 'engine/save', { name: '检查结果与发布去向', draft })
    const ref = { id: saved.id }
    const history = () => api(page, url, 'engine/history', ref)
    await page.goto(url + '/console/engine?graph=' + saved.id)
    await button(page, '发布预检').click()
    const publish = await settledDialog(page)
    await button(publish, '确认发布').click()
    await publish.waitFor({ state: 'hidden' })
    await page.getByText(/已发布 v1/).waitFor()
    await button(page, '更多工具').click()
    await page.getByRole('menuitem', { name: '运行与规则', exact: true }).click()
    await settledDialog(page)
    await page.getByRole('tab', { name: '触发规则' }).click()
    await button(page, '新建规则').click()
    await choose(page, '入口与来源', 'start · 接口')
    await button(page, '无副作用试算').click()
    await page.getByText(/试算通过，未产生运行/).waitFor()
    assert.equal((await history()).length, 0)
    const [ruleSaved] = await Promise.all([page.waitForResponse('**/api/v1/engine/rules/apply'), button(page, '保存规则').click()])
    assert.equal(ruleSaved.status(), 200)
    assert.equal((await ruleSaved.json()).enabled, false)
    assert.equal('token' in ruleSaved.request().postDataJSON(), false)
    assert.equal(await button(page, '发起调用').count(), 0)
    await button(page, '启用规则').click()
    const impact = await settledDialog(page, { name: '启用规则' })
    assert.equal(await field(impact, '当前登录密码').count(), 0)
    await button(impact, '确认执行').click()
    await impact.waitFor({ state: 'hidden' })
    await button(page, '发起调用').click()
    const rules = await api(page, url, 'engine/rules', ref)
    assert.equal(rules.rules.length, 1)
    const [rule] = rules.rules
    assert.ok(rule.enabled && rule.spec.source === 'API')
    const key = field(page, '幂等键')
    await key.fill('bad key')
    assert.ok(await button(page, '核对调用').isDisabled())
    await key.fill('pilot-pass')
    await check(page, '填写 env').check()
    assert.ok(await button(page, '核对调用').isDisabled())
    await field(page, '参数 env').fill('prod')
    await check(page, '填写 passed').check()
    await choose(page, '参数 passed', 'true')
    await noOverflow(page)
    const bad = await api(page, url, 'engine/invoke', {
      id: rule.id, revision: rule.revision, key: 'bad-value', inputs: [{ name: 'passed', value: 'yes' }],
    })
    assert.equal(bad.reason, 'input')
    assert.equal((await history()).length, 0)
    async function decision(id, branch, value) {
      const { run, steps, attempts } = await api(page, url, 'engine/progress', { id })
      assert.equal(run.id, id)
      assert.ok(run.status === 'success' && run.source === 'API' && run.cause)
      assert.equal(attempts?.length ?? 0, 0)
      // Generic audits expose a target, while cause searches are reserved for device receipts.
      const query = { field: 'target', query: id }
      await api(page, url, 'iam/audit/search', query, 403)
      const trace = await api(audit, url, 'iam/audit/search', query)
      assert.deepEqual(trace.items.filter(v => v.target === id).map(v => v.action).sort(), ['engine.start', 'engine.success'])
      assert.ok(trace.items.every(v => !v.cause && v.outcome === 'ok'))
      assert.deepEqual((await api(audit, url, 'iam/audit/search', { field: 'cause', query: run.cause })).items, [])
      assert.ok(run.finishedAt >= run.startedAt && run.inputDigest)
      assert.equal(steps.length, draft.nodes.length)
      for (const name of ['stop', 'request', 'test']) {
        const end = steps.find(s => s.node === name)
        if (name !== branch) assert.equal(end.status, 'skipped')
        else {
          assert.equal(end.status, 'success')
          assert.deepEqual(end.outputs, [{ name: 'decision', value }])
        }
      }
      console.log('decision', id, branch, value, 'cause', run.cause)
    }
    const first = await invoke(page, 'started')
    await decision(first, 'request', 'request_approval')
    assert.equal(await invoke(page, 'duplicate'), first)
    await field(page, '参数 env').fill('dev')
    await invoke(page, 'key_conflict')
    assert.deepEqual((await history()).map(v => v.id), [first])
    await api(audit, url, 'engine/invoke', {
      id: rule.id, revision: rule.revision, key: 'pilot-pass', inputs: [{ name: 'env', value: 'prod' }, { name: 'passed', value: 'true' }],
    }, 403)
    await key.fill('pilot-dev')
    await decision(await invoke(page, 'started'), 'test', 'test_only')
    await key.fill('pilot-stop')
    await field(page, '参数 env').fill('prod')
    await choose(page, '参数 passed', 'false')
    await decision(await invoke(page, 'started'), 'stop', 'stop')
    const runs = await history()
    assert.equal(runs.length, 3)
    assert.equal(new Set(runs.map(v => v.id)).size, 3)
    const logs = (await api(page, url, 'engine/rules', ref)).history
    assert.deepEqual(logs.map(v => v.reason).sort(), ['duplicate', 'input', 'key_conflict', 'started', 'started', 'started'])
    assert.deepEqual(logs.filter(v => v.reason === 'started').map(v => v.runId).sort(), runs.map(v => v.id).sort())
    assert.equal(logs.find(v => v.reason === 'duplicate').runId, first)
    assert.deepEqual(errors, [])
    console.log(tag, saved.id, rule.id, 'trial=0 replay=1 differentKeys=3 triggerRecords=6')
  }, run => run('setup-code'), tag)
} finally {
  await browser.close()
}
