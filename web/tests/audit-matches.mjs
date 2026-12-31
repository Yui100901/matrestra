import assert from 'node:assert/strict'
import { join } from 'node:path'
import { DatabaseSync } from 'node:sqlite'
import { withHost } from './runtime.mjs'
import { api, assign, button, bootstrap, choose, field, member, noOverflow, text } from './live.mjs'

const single = 'receipt-light-001'
const group = 'receipt-batch-002'
const multi = 'receipt-multi-003'
const privateID = 'internal-only-trace'

// Seed only the stopped, disposable test host. Deterministic rows complement
// the real command and batch flows, whose transport events vary with timing.
function fixtures(root, space) {
  const db = new DatabaseSync(join(root, 'db', 'matrestra.sqlite'))
  try {
    const insert = db.prepare(`INSERT INTO audit_records(id,space_id,actor,subject,target,cause,action,outcome,at)
      VALUES(?,?,'internal',?,?,?,?,'ok',?)`)
    let count = 0
    function write(action, cause, target = 'lamp', subject = 'service', inSpace = space) {
      insert.run('receipt-row-' + ++count, inSpace, subject, target, cause, action, Date.UTC(2025, 3, 1) + count)
    }
    db.exec('BEGIN')
    for (const action of ['actions.accept', 'job.start', 'actions.dispatch', 'actions.received', 'actions.result.ok']) {
      write(action, single)
    }
    write('actions.accept', privateID, 'hidden-target', 'outsider', 'another-space')
    for (let n = 0; n < 2; n++) write('identity.exchange', privateID, single)
    for (let n = 0; n < 15; n++) write(n ? 'batches.reserve' : 'batches.accept', group)
    write('actions.accept', multi, multi, multi)
    for (let n = 0; n < 100; n++) write('job.start', privateID, multi)
    db.exec('COMMIT')
  } finally {
    db.close()
  }
}

export async function auditMatches(browser) {
  await withHost('dist', async (url, code, runtime) => {
    const admin = await browser.newPage()
    const page = await browser.newPage()
    const errors = []
    page.on('pageerror', e => errors.push(e.name))
    page.setDefaultTimeout(20000)
    await bootstrap(admin, url, code)
    const user = await member(admin, page, url)
    const binding = await assign(admin, url, user.id, '只读审计', ['platform.audit'])
    const { space } = await api(page, url, 'me')
    await runtime.restart(() => fixtures(runtime.root, space.id))
    const home = url + '/console/audit'
    const find = field(page, '查找记录')
    const rows = page.getByRole('article')
    const exact = button(page, '仅看精确关联')
    const summary = rows.locator('summary')
    const count = (n, num = 1) => text(page, '第 ' + num + ' 页 · 本页 ' + n + ' 条').waitFor()
    const checkBack = async query => {
      await page.waitForFunction(() => document.activeElement?.dataset.listRow === 'exact-trace')
      assert.equal(await find.inputValue(), query)
      assert.equal(page.url(), home)
      assert.equal(await button(page, '全部').getAttribute('aria-pressed'), 'true')
      await noOverflow(page)
    }
    for (const width of [320, 1440]) {
      await page.setViewportSize({ width, height: 864 })
      await page.goto(home)
      await button(page, '全部').press('Enter')
      const more = button(page, '更多筛选')
      if (await more.isVisible()) await more.press('Enter')
      await choose(page, '执行结果', '成功')
      await field(page, '开始时间').fill('2025-01-01T00:00')
      await choose(page, '查找范围', '组合筛选')
      await text(page, '请至少填写操作、主体或目标中的一项').waitFor()
      const subject = field(page, '主体')
      const target = field(page, '目标')
      const action = field(page, '操作')
      await subject.fill('service')
      await target.fill('lamp')
      await action.fill('目标预留')
      await count(14)
      for (const label of ['操作命中', '主体命中', '目标命中']) assert.equal(await text(summary, label).count(), 14)
      assert.equal(await exact.count(), 0)
      assert.equal(page.url(), home)
      await noOverflow(page)
      await page.reload()
      await count(14)
      assert.equal(await subject.inputValue(), 'service')
      assert.equal(await target.inputValue(), 'lamp')
      assert.equal(await action.inputValue(), '目标预留')
      await target.fill(multi)
      await count(0)
      await action.fill('job.start')
      await count(20)
      await choose(page, '审计每页条数', '每页 50 条')
      await count(50)
      await button(page, '更早记录').press('Enter')
      await count(50, 2)
      await noOverflow(page)
      assert.equal(await button(page, '更早记录').isDisabled(), true)
      await choose(page, '审计每页条数', '每页 100 条')
      await count(100)
      await page.reload()
      await count(100)
      assert.equal(await button(page, '更早记录').count(), 0)
      await subject.fill(multi)
      await count(0)
      await action.fill('')
      await count(1)
      assert.equal(await rows.first().getAttribute('aria-label'), 'actions.accept')
      await choose(page, '查找范围', '操作、主体、目标和关联号')
      assert.equal(await subject.count(), 0)
      assert.equal(await target.count(), 0)
      const term = '  ' + single + '  '
      await find.fill(term)
      await count(7)
      assert.equal(await text(summary, '目标命中').count(), 2)
      assert.equal(await text(summary, '关联号命中').count(), 5)
      assert.equal(await rows.count(), 7)
      assert.ok(!(await page.locator('main').textContent()).includes(privateID))
      assert.deepEqual(Object.keys(await page.evaluate(() => history.state)), ['visit'])
      assert.equal(page.url(), home)
      await noOverflow(page)
      await exact.press('Enter')
      await count(5)
      assert.equal(page.url(), home + '?cause=' + single)
      assert.equal(await summary.getByText(/命中/).count(), 0)
      assert.equal(await rows.first().getAttribute('aria-label'), 'actions.accept')
      assert.equal(await rows.last().getAttribute('aria-label'), 'actions.result.ok')
      await button(page, '复制全过程链接').waitFor()
      await button(page, '返回空间审计').press('Enter')
      await checkBack(term)
      await count(7)
      assert.equal(await field(page, '开始时间').inputValue(), '2025-01-01T00:00')
      await page.locator('.ant-select').filter({ hasText: '成功' }).waitFor()
      await find.fill(group)
      await count(15)
      assert.equal(await text(summary, '关联号命中').count(), 15)
      await exact.click()
      await button(page, '复制全过程链接').waitFor()
      await count(15)
      assert.equal(page.url(), home + '?cause=' + group)
      await page.goBack()
      await checkBack(group)
      await find.fill(multi)
      await count(100)
      assert.equal(await text(summary, '目标命中').count(), 100)
      await exact.waitFor()
      await button(page, '更早记录').press('Enter')
      await count(1, 2)
      for (const label of ['主体命中', '目标命中', '关联号命中']) await text(summary, label).waitFor()
      await exact.press('Enter')
      await count(1)
      await button(page, '复制全过程链接').waitFor()
      await page.goBack()
      await checkBack(multi)
      await count(1, 2)
      await button(page, '上一页').press('Enter')
      await count(100)
      await choose(page, '审计每页条数', '每页 20 条')
      await count(20)
      for (const value of [privateID, '不存在的成员', 'invalid id']) {
        const done = page.waitForResponse(r => r.url().endsWith('/iam/audit/search') && r.request().postDataJSON().query === value)
        await find.fill(value)
        assert.equal((await done).status(), 200)
        await count(0)
        assert.equal(await exact.count(), 0)
        assert.equal(await button(page, '复制全过程链接').count(), 0)
        assert.equal(page.url(), home)
      }
    }
    await find.fill(single)
    await count(7)
    await api(admin, url, 'iam/bindings/revoke', { id: binding.id, revision: binding.revision })
    await text(page, '没有访问权限').waitFor()
    assert.equal(await rows.count(), 0)
    assert.equal(await exact.count(), 0)
    assert.deepEqual(errors, [])
    await page.close()
    await admin.close()
    console.log('Audit match sources, 7 vs 5, 15 vs 15, pagination, keyboard return, isolation and revocation passed')
  }, run => run('setup-code'), 'lab_full')
}
