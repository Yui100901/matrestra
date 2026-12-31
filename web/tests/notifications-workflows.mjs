import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { withHost } from './runtime.mjs'
import { api, button, choose, enable, noOverflow, text } from './live.mjs'

export async function checkWorkflowInbox(browser) {
  await withHost('dist-complete', async (url, _, runtime) => {
    const page = await browser.newPage({ viewport: { width: 1440, height: 900 } })
    page.setDefaultTimeout(16000)
    const errors = []
    page.on('pageerror', e => errors.push(e.name))
    const call = (path, data) => api(page, url, path, data)
    const password = readFileSync(join(runtime.root, 'db', 'initial-root-password.txt'), 'utf8').trim()
    await call('login', { space: 'default', handle: 'root', password })
    await enable(page, url, 'catalog', 'vault', 'projects', 'engine', 'notifications')
    const { id: projectId } = await call('projects/apply', { change: { action: 'create', name: '集成验证' } })
    const draft = { nodes: [
      { id: 'start', type: 'engine.start', version: 1, sources: ['MANUAL'], x: 0, y: 0 },
      { id: 'end', type: 'engine.end', version: 1, sources: [], x: 200, y: 0 },
    ], edges: [{ from: 'start', to: 'end' }] }
    const name = '合成任务'
    const { id, revision } = await call('engine/save', { projectId, name, draft })
    const { plan } = await call('engine/preview', { id, revision, name, draft })
    await call('engine/publish', { id, revision, digest: plan.digest })
    const run = await call('engine/start', { id, version: 1, entry: 'start', key: 'inbox-' + id, inputs: [] })
    const inbox = url + '/console/notifications?view=messages'
    await page.goto(inbox)
    const skip = button(page, '跳过并进入工作台')
    const settings = button(page, '站内订阅')
    await skip.or(settings).first().waitFor()
    if (await skip.isVisible()) {
      await skip.click()
      await page.waitForURL('**/console/home')
      await page.goto(inbox)
    }
    await text(page, '0 条未读 · 共 0 条').waitFor()
    await settings.click()
    const project = () => choose(page, '订阅项目', '集成验证')
    const add = button(page, '添加执行链订阅')
    await project()
    await choose(page, '执行提醒方式', '全部结果')
    await add.click()
    await text(page, '执行链成功').waitFor()
    await text(page, '集成验证 · 全部执行链 · 全部结果').waitFor()
    await noOverflow(page)
    await page.setViewportSize({ width: 320, height: 760 })
    await project()
    await choose(page, '订阅执行链', name)
    await add.click()
    await text(page, '集成验证 · 合成任务 · 仅失败').waitFor()
    await text(page, '0 条未读 · 共 0 条').waitFor()
    await noOverflow(page)
    await button(page, '取消订阅').last().click()
    await text(page, '1 条未读 · 共 1 条').waitFor()
    await choose(page, '消息来源', '执行链')
    await button(page, '标为已读').click()
    await text(page, '0 条未读 · 共 1 条').waitFor()
    await noOverflow(page)
    await page.getByRole('link', { name: '查看流程运行' }).click()
    await page.waitForURL(u => u.searchParams.get('run') === run.id && u.searchParams.get('graph') === id)
    await page.goto(inbox)
    await text(page, '0 条未读 · 共 1 条').waitFor()
    await settings.click()
    await button(page, '取消订阅').click()
    await text(page, '0 条未读 · 共 0 条').waitFor()
    assert.equal((await call('notifications/inbox', {})).subscription.workflows, undefined)
    assert.deepEqual(errors, [])
    await page.close()
    console.log('Project outcomes, workflow overrides, read state, deep link and removal passed at 1440 and 320 px')
  }, undefined, 'complete')
}
