import assert from 'node:assert/strict'
import { randomBytes } from 'node:crypto'
import { api, button, field, noOverflow, text } from './live.mjs'
import { launch } from './runtime.mjs'

const { TEST_AI_PROJECT_URL: url, TEST_AI_PROJECT_LOGIN: password,
  TEST_AI_PROJECT_FIRST: first, TEST_AI_PROJECT_SECOND: second } = process.env
assert.ok(new URL(url).hostname === '127.0.0.1' && password && first && second && first !== second)
const browser = await launch()
try {
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } })
  page.setDefaultTimeout(15000)
  const errors = [], requests = []
  page.on('pageerror', e => errors.push(e.name))
  page.on('request', r => {
    const path = new URL(r.url()).pathname
    if (path.startsWith('/api/v1/ai/') && !path.endsWith('/models')) requests.push(path.split('/').at(-1))
    if (path.startsWith('/api/v1/engine/')) errors.push('unexpected graph request')
  })
  await api(page, url, 'login', { space: 'east', handle: 'asker', password })
  const project = id => url + '/console/projects?project=' + id
  const log = page.getByRole('log', { name: '会话记录' })
  const preview = button(page, '预览诊断依据')
  const submit = button(page, '发送问题')
  const send = async (id, question) => {
    await page.goto(project(id))
    const link = page.getByRole('link', { name: '助手诊断本项目' })
    assert.equal(new URL(await link.getAttribute('href'), url).search, '?project=' + id)
    requests.length = 0
    await link.click()
    await preview.waitFor()
    await field(page, '本轮问题').fill(question)
    assert.deepEqual(requests, [])
    assert.equal(await log.innerText(), '')
    assert.equal(await button(page, '读取最近会话').count(), 0)
    assert.equal(await button(page, '使用离线模板').count(), 0)
    assert.ok(await submit.isDisabled())
    const [projection] = await Promise.all([page.waitForResponse('**/ai/context'), preview.click()])
    const sources = [{ kind: 'project', id }]
    assert.deepEqual(projection.request().postDataJSON(), { sources })
    assert.equal(projection.status(), 200)
    const context = await projection.json()
    assert.ok(context.revision)
    await page.getByText(/仅发送上列编号/).waitFor()
    assert.deepEqual(requests, ['context'])
    const [answer] = await Promise.all([page.waitForResponse('**/ai/ask'), submit.click()])
    const input = answer.request().postDataJSON()
    assert.equal(input.mode, 'diagnosis')
    assert.equal(input.contextRevision, context.revision)
    assert.deepEqual(input.sources, sources)
    assert.equal(input.sessionId, '')
    assert.equal(input.revision, 0)
    assert.equal(answer.status(), 200)
    const turn = await answer.json()
    assert.equal(turn.state, 'answered')
    await text(log, question).waitFor()
    await text(log, '已核对本次摘要 [1]。').waitFor()
    assert.deepEqual(requests, ['context', 'ask', 'session'])
    assert.ok(await submit.isDisabled())
    await noOverflow(page)
    return { turn, context }
  }
  const a = await send(first, '核对第一份摘要')
  await page.getByRole('link', { name: '返回项目' }).click()
  await page.waitForURL(project(first))
  const b = await send(second, '核对第二份摘要')
  assert.notEqual(a.turn.sessionId, b.turn.sessionId)
  assert.ok(!(await log.innerText()).includes('第一份'))

  // Another authorized view can add a different project to the same member's
  // general history. The project shortcut must refuse to display that thread.
  const mixed = await api(page, url, 'ai/ask', {
    mode: 'diagnosis', sources: [{ kind: 'project', id: first }], contextRevision: a.context.revision,
    requestId: randomBytes(16).toString('hex'), sessionId: b.turn.sessionId, revision: b.turn.revision,
    question: '另一页选择了不同的项目',
  })
  assert.equal(mixed.state, 'answered')
  await button(page, '刷新会话').click()
  await text(page, '会话来源已变化，请重新预览本项目。').waitFor()
  assert.equal(await log.innerText(), '')
  assert.equal(await button(page, '刷新会话').count(), 0)
  requests.length = 0
  await page.goto(url + '/console/ai?project=' + first + '&project=' + second)
  await text(page, '没有访问权限').waitFor()
  assert.equal(await preview.count(), 0)
  assert.deepEqual(requests, [])
  assert.deepEqual(errors, [])
  console.log('Explicit project previews, isolated sessions, mixed-source guard and scoped navigation passed')
} finally { await browser.close() }
