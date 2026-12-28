import assert from 'node:assert/strict'
import { button, check, choose, field, noOverflow, text } from './live.mjs'
import { pauseResponse, resumeResponse } from './authorization-checks.mjs'
import { parseBytes, displayBytes } from '../src/features/delivery/capacityUnits.ts'
import { draftScope, partialInventory, refill, stage, temporary } from '../src/features/delivery/migrationDraft.ts'
import { emptyInventory } from '../src/features/delivery/job.ts'

for (const count of ['', '0', '1', '33554432', '9007199254740993', '18446744073709551617']) {
  for (const unit of ['B', 'MiB', 'GiB']) assert.equal(parseBytes(displayBytes(count, unit), unit), count)
}
assert.equal(parseBytes('32', 'MiB'), '33554432')
assert.equal(parseBytes('0.03125', 'GiB'), '33554432')
assert.equal(parseBytes('0.000000000931322574615478515625', 'GiB'), '1')
assert.equal(parseBytes('1.0', 'B'), '1')
assert.equal(parseBytes('0.5', 'B'), null)
assert.equal(parseBytes('000.000', 'MiB'), '0')
for (const invalid of ['1.2', '1.', '0.000000000000000001', '-1', '1e3', 'NaN', '1,024']) {
  assert.equal(parseBytes(invalid, 'GiB'), null)
}

const occupied = {
  ...emptyInventory(), name: 'test-job', owner: 'team', parameters: [{ name: 'FLAVOR', kind: 'text' }],
  estimate: { archiveBytes: 600, products: [] },
}
for (const fact of occupied.facts) {
  fact.note = ({ source: '稳定分支', workspace: '/srv/path', credentials: 'repository', tools: 'echo hello',
    locks: 'password-value', effects: 'https://localhost', checks: '检查通过', identity: 'admin',
    dependencies: '已审批', plugins: 'npm install', products: 'api key abc' })[fact.area] ?? ''
  fact.resolved = true
}
const parked = partialInventory({ id: '', revision: 0 }, { revision: 1 }, occupied)
assert.deepEqual(parked.notes, [{ area: 'source', note: '稳定分支', mapping: 'rebind' }])
assert.doesNotMatch(JSON.stringify(parked), /FLAVOR|archiveBytes|resolved|repository|localhost|echo|password/)
const draft = refill(parked)
assert.equal(draft.facts.find(f => f.area === 'credentials').note, '')
assert.ok(!draft.facts.some(f => f.resolved))
assert.deepEqual(draft.parameters, [])
const actor = { viewKey: 'one', revision: 1, member: { id: 'u' }, space: { id: 's' } }
const own = draftScope(actor, { id: 'p' })
const client = new AbortController()
const other = new AbortController()
stage(client, own, parked)
assert.equal(temporary(client, own), parked)
assert.equal(temporary(other, own), undefined)
assert.equal(temporary(client, draftScope(actor, { id: 'other' })), undefined)
assert.notEqual(own, draftScope(actor, { id: 'other' }))
for (const delta of [{ viewKey: 'two' }, { member: { id: 'v' } }, { space: { id: 't' } }, { revision: 2 }]) {
  assert.equal(temporary(client, draftScope({ ...actor, ...delta }, { id: 'p' })), undefined)
}
stage(client, own)
assert.equal(temporary(client, own), undefined)
stage(client, own, { ...parked, expires: Date.now() - 1 })
assert.equal(temporary(client, own), undefined)
stage(client, own, parked)
client.abort()
assert.equal(temporary(client, own), undefined)

export async function resumeInventory(page) {
  const writes = []
  const observe = req => {
    if (req.method() === 'POST' && /\/delivery\/migrations\/(apply|review)$|\/engine\/save$/.test(req.url())) writes.push(req.url())
  }
  page.on('request', observe)
  await field(page, '作业名称').fill('migration-demo')
  await button(page, '补填工具与版本').click()
  assert.ok(await field(page, '工具与版本').evaluate(el => el === document.activeElement))
  await field(page, '工具与版本').fill('Node.js 24')
  await check(page, '工具与版本已解决').check()
  await field(page, '工作路径').fill('/srv/path')
  await field(page, '测试与业务检查').fill('检查通过')
  await choose(page, '凭据用途', '仓库读取')
  await button(page, '暂存并返回').click()
  await text(page, '暂无作业盘点').waitFor()
  assert.ok(!page.url().includes('migration-demo'))
  assert.doesNotMatch(await page.evaluate(() => JSON.stringify([history.state, localStorage, sessionStorage])), /migration-demo|srv\/path/)
  // Leave to check the project while the final permission check is pending.
  // A response arriving after the editor is gone must not drop the draft.
  await pauseResponse(page, '/api/v1/delivery/migrations')
  await button(page, '恢复暂存').click()
  await page.waitForFunction(() => window.finishInspection?.count === 1)
  await page.getByRole('navigation', { name: '项目分区' }).getByRole('link', { name: '项目配置' }).click()
  const returnLink = page.getByRole('link', { name: '作业迁移', exact: true })
  await returnLink.waitFor()
  await resumeResponse(page)
  await returnLink.click()
  await button(page, '恢复暂存').waitFor()
  await page.route('**/api/v1/projects/detail', async route => {
    const response = await route.fetch()
    const detail = await response.json()
    detail.project.revision++
    await route.fulfill({ response, json: detail })
  }, { times: 1 })
  await button(page, '恢复暂存').click()
  await page.getByText(/暂存已过期或项目、作业修订已变化/).waitFor()
  assert.equal(await field(page, '作业名称').count(), 0)
  await button(page, '恢复暂存').click()
  await button(page, '补填工作路径').waitFor()
  assert.equal(await field(page, '工具与版本').inputValue(), 'Node.js 24')
  assert.ok(!await check(page, '工具与版本已解决').isChecked())
  assert.equal(await field(page, '工作路径').inputValue(), '')
  assert.equal(await field(page, '测试与业务检查').inputValue(), '')
  await button(page, '补填凭据用途').waitFor()
  assert.ok(await button(page, '保存盘点').isDisabled())
  await noOverflow(page)
  await button(page, '暂存并返回').click()
  await button(page, '放弃暂存').click()
  await button(page, '登记作业').click()
  assert.equal(await field(page, '作业名称').inputValue(), '')
  await field(page, '作业名称').fill('discard-on-revocation')
  const listPath = '**/api/v1/delivery/migrations'
  await Promise.all([page.waitForResponse(listPath), button(page, '暂存并返回').click()])
  await button(page, '恢复暂存').waitFor()
  await page.route(listPath, async route => {
    const response = await route.fetch()
    await route.fulfill({ response, json: { ...await response.json(), canEdit: false } })
  }, { times: 1 })
  await button(page, '恢复暂存').click()
  await text(page, '盘点权限已变化，请刷新列表。').waitFor()
  assert.equal(await button(page, '恢复暂存').count(), 0)
  assert.equal(await field(page, '作业名称').count(), 0)
  await button(page, '刷新盘点').first().click()
  await button(page, '登记作业').click()
  await field(page, '作业名称').fill('preserve-other-job')
  await button(page, '暂存并返回').click()
  await button(page, '登记作业').click()
  await page.getByText(/已有其他暂存/).waitFor()
  page.off('request', observe)
  assert.deepEqual(writes, [])
}

export async function switchUnits(page) {
  const label = '源码归档字节数'
  await choose(page, label + '单位', 'MiB')
  await field(page, label).fill('32')
  await choose(page, label + '单位', 'GiB')
  assert.equal(await field(page, label).inputValue(), '0.03125')
  await choose(page, label + '单位', '字节')
  assert.equal(await field(page, label).inputValue(), '33554432')
  await field(page, label).fill('9007199254740993')
  await choose(page, label + '单位', 'GiB')
  await noOverflow(page)
  await choose(page, label + '单位', '字节')
  assert.equal(await field(page, label).inputValue(), '9007199254740993')
  await field(page, label).fill('1.1')
  await page.getByText(/该项暂按未知处理/).waitFor()
  await field(page, label).clear()
}
