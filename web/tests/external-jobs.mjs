import assert from 'node:assert/strict'
import { api, assign, bootstrap, button, enable, field, member, noOverflow, text, verifyCopy } from './live.mjs'
import { launch, withHost } from './runtime.mjs'

export async function checkExternalJobs(browser) {
  await withHost('dist-complete', async (url, code) => {
    const admin = await browser.newPage()
    const page = await browser.newPage({ viewport: { width: 320, height: 840 } })
    const guest = await browser.newPage()
    const errors = []
    page.setDefaultTimeout(15000)
    page.on('pageerror', error => errors.push(error.name))
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery', 'notifications')
    const user = await member(admin, page, url, 'reporter', '运维成员')
    const reader = await member(admin, guest, url, 'watcher', '只读成员')
    const read = ['projects.read', 'delivery.read', 'delivery.artifacts', 'notifications.receive']
    await assign(admin, url, user.id, '登记外部任务', [...read, 'projects.create', 'projects.manage', 'delivery.targets'])
    await assign(admin, url, reader.id, '核对外部任务', read)
    const { id: projectId } = await api(page, url, 'projects/apply', { change: { action: 'create', name: '集成任务' } })
    const service = 'backup'
    const { revision: serviceRevision } = await api(page, url, 'delivery/services/apply', {
      projectId, service, name: '数据服务', revision: 0,
    })
    const path = 'delivery/external-jobs'
    const list = actor => api(actor, url, path, { projectId, service, serviceRevision })
    const dialog = page.getByRole('dialog', { name: '外部作业 · 数据服务' })
    async function confirm(title) {
      const review = page.getByRole('dialog', { name: title, exact: true })
      const [response] = await Promise.all([
        page.waitForResponse(r => new URL(r.url()).pathname.endsWith('/' + path + '/apply')),
        button(review, '确认执行').click(),
      ])
      assert.equal(response.status(), 200, title)
      await review.waitFor({ state: 'hidden' })
    }
    async function credential() {
      const card = dialog.getByRole('region', { name: '回执凭据' })
      const key = await card.locator('pre').textContent()
      assert.ok(/^[\w-]{43}$/.test(key))
      await verifyCopy(page, '复制凭据', key, card)
      await button(card, '我已保存').click()
      await card.waitFor({ state: 'hidden' })
      assert.equal(await page.evaluate(value => [location.href, document.body.textContent,
        JSON.stringify(localStorage), JSON.stringify(sessionStorage)].some(s => s.includes(value)), key), false)
      return key
    }
    const services = url + '/console/projects?project=' + projectId + '&tab=delivery&panel=services'
    await page.goto(services)
    await button(page, '外部作业').click()
    await button(dialog, '登记外部作业').click()
    await field(dialog, '作业名称').fill('夜间导出')
    await text(dialog, '未来三次计划 · Asia/Shanghai').waitFor()
    await noOverflow(page)
    await button(dialog, '核对登记').click()
    await confirm('登记外部作业')
    const key = await credential()
    const [job] = (await list(page)).items
    assert.ok(job.hasToken && job.enabled && job.subscribed)
    assert.ok(!JSON.stringify(job).includes(key))
    const route = '/hooks/external-jobs/' + job.id + '/report'
    await text(dialog, '回执地址与调用示例').click()
    await text(dialog, url + route).waitFor()
    const sample = await dialog.locator('pre').first().textContent()
    assert.ok(sample.includes('MATRESTRA_JOB_TOKEN') && !sample.includes(key))
    await noOverflow(page)
    async function report(token, result, runId, status = 201) {
      const response = await fetch(url + route, {
        method: 'POST', headers: { 'X-Matrestra-Job-Token': token, 'Content-Type': 'application/json' },
        body: JSON.stringify({ result, runId, plannedAt: job.nextDue, summary: '来自本地脚本' }),
      })
      assert.equal(response.status, status, 'external receipt')
      const data = await response.json()
      assert.equal(JSON.stringify(data).includes(token), false)
      return data
    }
    const failed = await report(key, 'FAILED', 'first')
    assert.ok(failed.id && failed.plannedAt === job.nextDue)
    assert.equal((await report(key, 'FAILED', 'first')).id, failed.id)
    await report(key, 'SUCCESS', 'first', 409)
    await report(key, 'SUCCESS', 'retry')
    await button(dialog, '刷新作业').click()
    await text(dialog, 'retry').waitFor()
    assert.equal(await text(dialog, '来自本地脚本').count(), 2)
    assert.equal((await list(page)).notices.length, 2)
    assert.equal((await list(guest)).notices.length, 0)
    await guest.goto(services)
    await button(guest, '外部作业').click()
    await button(guest, '查看周期与回执').click()
    await text(guest, 'retry').waitFor()
    assert.equal(await button(guest, '轮换凭据').count(), 0)
    assert.equal(await button(guest, '登记外部作业').count(), 0)
    await button(guest, '订阅站内提醒').click()
    await button(guest, '取消我的订阅').waitFor()
    assert.equal((await list(guest)).notices.length, 0)
    await page.goto(url + '/console/notifications')
    await text(page, '外部作业执行失败').waitFor()
    await text(page, '外部作业已恢复').waitFor()
    await page.getByRole('link', { name: '查看外部作业' }).first().click()
    await text(dialog, 'retry').waitFor()
    assert.equal(new URL(page.url()).searchParams.get('externalJob'), job.id)
    await button(dialog, '轮换凭据').click()
    await confirm('轮换凭据')
    const rotated = await credential()
    assert.ok(rotated !== key)
    await report(key, 'SUCCESS', 'obsolete', 401)
    await button(dialog, '暂停监测').click()
    await confirm('暂停监测')
    await report(rotated, 'FAILED', 'paused', 409)
    await button(dialog, '恢复监测').click()
    await confirm('恢复监测')
    await report(rotated, 'SUCCESS', 'resumed')
    await button(dialog, '撤销凭据').click()
    await confirm('撤销凭据')
    await text(dialog, '无有效凭据').waitFor()
    await report(rotated, 'SUCCESS', 'revoked', 401)
    await button(dialog, '取消我的订阅').click()
    await button(dialog, '订阅站内提醒').waitFor()
    assert.ok(!(await list(page)).items[0].subscribed && (await list(guest)).items[0].subscribed)
    await noOverflow(page)
    await page.keyboard.press('Escape')
    await dialog.waitFor({ state: 'hidden' })
    assert.equal(new URL(page.url()).searchParams.has('externalJob'), false)
    assert.deepEqual(errors, [])
    await guest.close()
    await page.close()
    await admin.close()
    console.log('External job registration, receipts, recovery links, personal subscriptions, rotation and revocation passed')
  }, run => run('setup-code'), 'complete')
}

if (import.meta.main) {
  const browser = await launch()
  try { await checkExternalJobs(browser) } finally { await browser.close() }
}
