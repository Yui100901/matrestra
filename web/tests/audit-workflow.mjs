import assert from 'node:assert/strict'
import { api, noOverflow } from './live.mjs'

const stages = [
  ['batches.reserve', '群控目标已预留', '目标预留', 3],
  ['batches.target.queued', '群控单台动作已排队', '单台排队', 3],
  ['batches.release', '群控批次已放行', '批次放行', 2],
  ['batches.target.succeeded', '群控单台动作成功', '单台成功', 3],
  ['batches.pause.between', '群控批间暂停', '批间暂停', 1],
]

export async function batchAudit(page, audit, url, cause, items) {
  const read = async (actor, query, field = 'action') =>
    (await api(actor, url, 'iam/audit/search', { query, field })).items
  const trace = await read(page, cause, 'cause')
  const actions = trace.map(row => row.action)
  assert.equal(actions[0], 'batches.accept')
  assert.equal(actions.at(-1), 'batches.finished.success')
  // The worker can additionally observe an in-flight delivery between pull and receipt.
  assert.equal(actions.filter(v => !['batches.target.sent', 'batches.target.received'].includes(v)).length, 15)
  assert.ok(actions.indexOf('batches.pause.between') < actions.indexOf('batches.continue'))
  assert.ok(trace.every(v => v.cause === cause))
  await page.goto(url + '/console/audit?cause=' + cause)
  const rows = page.getByRole('article')
  await rows.last().waitFor()
  assert.deepEqual(await rows.evaluateAll(els => els.map(el => el.getAttribute('aria-label'))), actions)
  for (const [action, label, term, count] of stages) {
    const targets = trace.filter(row => row.action === action).map(row => row.target)
    assert.equal(targets.length, count)
    if (count === 3) assert.deepEqual(targets.sort(), items.map(v => action === 'batches.reserve' ? v.nodeId : v.operationId).sort())
    const group = page.getByRole('article', { name: action, exact: true })
    assert.deepEqual(await group.locator('strong').allTextContents().then(v => v.map(s => s.trim())), Array(count).fill(label))
    const original = await read(page, action)
    for (const query of [term, label]) assert.deepEqual(await read(page, query), original)
  }
  assert.equal(await rows.locator('strong').count(), actions.length)
  const hidden = await read(audit, '目标预留')
  assert.equal(hidden.filter(row => row.cause === cause).length, 3)
  assert.ok(hidden.every(row => !row.targetName))
  assert.deepEqual(await read(audit, '前排灯', 'target'), [])
  await noOverflow(page)
}
