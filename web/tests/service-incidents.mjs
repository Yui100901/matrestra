import assert from 'node:assert/strict'
import { box, button, choose, field, noOverflow, settledDialog, text } from './live.mjs'

const panel = { name: '故障协作与附近变更', exact: true }
const submit = async (page, dialog, label, expected) => {
  const [response] = await Promise.all([
    page.waitForResponse(r => new URL(r.url()).pathname === '/api/v1/services/incidents/apply'),
    button(dialog, label).click(),
  ])
  assert.equal(response.status(), 200)
  const sent = response.request().postDataJSON()
  assert.equal(sent.action, expected)
  const record = await response.json()
  assert.equal(record.revision, sent.revision + 1)
  assert.equal(record.history[0].action, expected)
  await dialog.getByText(new RegExp('修订 ' + record.revision + '$')).first().waitFor()
  return record
}

export async function collaborate(page, detail, recipient) {
  const incident = detail.incidents[0]
  await button(page, '故障协作与附近变更').click()
  await settledDialog(page, panel)
  const dialog = page.getByRole('dialog', panel)
  await text(dialog, '待认领').waitFor()
  assert.equal(new URL(page.url()).searchParams.get('incident'), incident.id)
  assert.equal(await box(dialog, '任务来源').count(), 0, 'independent monitor does not require a task module')
  const claimed = await submit(page, dialog, '认领故障', 'claim')
  assert.equal(claimed.candidates.length, 1)
  assert.equal(claimed.candidates[0].id, recipient.id)
  await text(dialog, '处理中').waitFor()
  await field(dialog, '故障记录').fill('已核对站点状态')
  await submit(page, dialog, '补充记录', 'note')
  await choose(page, '处理动作', '交接故障')
  await choose(page, '接手人', recipient.displayName + ' · ' + recipient.id.slice(-6))
  assert.ok(await button(dialog, '交接故障').isDisabled())
  await field(dialog, '故障记录').fill('请继续排查备站')
  const result = await submit(page, dialog, '交接故障', 'transfer')
  assert.equal(result.owner, recipient.displayName)
  await text(dialog, '请继续排查备站').waitFor()
  await text(dialog, '已核对站点状态').waitFor()
  await choose(page, '变更时间范围', '前后 10 分钟')
  await text(dialog, '此时间范围内没有可见的相关变更。').waitFor()
  assert.doesNotMatch(page.url(), /\bnote=|ownerId=/)
  await noOverflow(page)
  await button(dialog, '关闭详情').click()
  await dialog.waitFor({ state: 'hidden' })
  assert.equal(new URL(page.url()).searchParams.has('incident'), false)
}

export async function reviewIncident(page, detail) {
  const event = detail.events.find(v => v.kind === 'recovered')
  assert.ok(event)
  await page.getByText(/事件时间线 · 最近/).click()
  const [changes] = await Promise.all([
    page.waitForResponse(r => new URL(r.url()).pathname === '/api/v1/services/incidents/changes'),
    button(page, '查看事件附近变更').first().click(),
  ])
  assert.equal(changes.status(), 200)
  assert.equal(changes.request().postDataJSON().eventAt, event.at)
  const dialog = page.getByRole('dialog', panel)
  await text(dialog, '已恢复，待复盘').waitFor()
  await choose(page, '处理动作', '完成复盘')
  await field(dialog, '故障记录').fill('备站已恢复')
  const v = await submit(page, dialog, '完成复盘', 'review')
  assert.equal(v.history.length, 4)
  await text(dialog, '已复盘').waitFor()
  assert.equal(await box(dialog, '处理动作').count(), 0)
  await noOverflow(page)
  await button(dialog, '关闭详情').click()
  await dialog.waitFor({ state: 'hidden' })
  await page.getByText(/事件时间线 · 最近/).click()
}

export async function readIncident(page) {
  await button(page, '故障协作与附近变更').click()
  const dialog = page.getByRole('dialog', panel)
  await text(dialog, '备站已恢复').waitFor()
  await text(dialog, '已复盘').waitFor()
  await text(dialog, '负责人 · 其他成员').waitFor()
  assert.equal(await button(dialog, '认领故障').count(), 0)
  assert.equal(await field(dialog, '故障记录').count(), 0)
  await button(dialog, '关闭详情').click()
  await dialog.waitFor({ state: 'hidden' })
}
