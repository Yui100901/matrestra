import assert from 'node:assert/strict'
import { assign, button, field, member, noOverflow, text } from './live.mjs'
import { layouts } from './scene-replay.mjs'
import { requireSelection } from './scene-preview.mjs'

export async function setupFlowReaders(browser, admin, url) {
  const readers = []
  for (const read of [false, true]) {
    const page = await browser.newPage({ viewport: layouts[0] })
    page.setDefaultTimeout(12000)
    const handle = read ? 'graphreader' : 'graphexcluded'
    const user = await member(admin, page, url, handle, handle)
    await assign(admin, url, user.id, handle, ['projects.read', 'scenes.read', 'scenes.publish', 'scenes.automate',
      ...(read ? ['engine.read'] : [])])
    readers.push({ page, read })
  }
  return async scene => {
    for (const { page, read } of readers) try {
      const requests = []
      page.on('request', req => {
        const path = new URL(req.url()).pathname
        if (/\/engine(?:\/|$)|\/scenes\/(preview|apply|invoke)/.test(path)) requests.push(path)
      })
      await page.goto(scene)
      await button(page, '新建操作').click()
      await text(page, read ? '当前没有可选的已发布流程。' : '无法读取执行图，请核对执行图模块和读取权限。').waitFor()
      assert.equal(await button(page, '去准备执行图').count(), 0)
      assert.ok(await button(page, '预览变更').isDisabled())
      await button(page, '取消').click()
      await button(page, '新建操作').waitFor()
      assert.equal(requests.length, read ? 1 : 0)
      await noOverflow(page)
    } finally { await page.close() }
  }
}

export async function checkFlowDraft(page, request, select, publishGraphs) {
  const original = new URL(page.url())
  const instance = original.searchParams.get('scene')
  const project = original.searchParams.get('project')
  const sent = []
  const listen = req => {
    if (/\/scenes\/(preview|review|apply|invoke)$/.test(new URL(req.url()).pathname)) sent.push('unexpected submission')
  }
  page.on('request', listen)
  const prepare = async () => {
    await button(page, '去准备执行图').click()
    await button(page, '暂存并去准备').click()
    await button(page, '新建执行图').waitFor()
    assert.ok(!page.url().includes('meeting'))
    assert.ok(!await page.evaluate(() => JSON.stringify([history.state, localStorage, sessionStorage]).includes('meeting')))
  }
  const resume = async () => {
    await page.goBack()
    await text(page, '已恢复暂存操作，请重新选择流程、版本和入口，并核对其他配置。').waitFor()
    assert.equal(new URL(page.url()).searchParams.get('scene'), instance)
    assert.equal(await field(page, '操作标识').inputValue(), 'meeting')
    assert.equal(await field(page, '操作名称').inputValue(), '会议模式')
    await requireSelection(page, '请选择固定流程和流程版本。')
  }
  try {
    await text(page, '当前没有可选的已发布流程。').waitFor()
    await requireSelection(page, '请选择固定流程和流程版本。')
    await prepare()
    const { instances: [v] } = await request('scenes/catalog', { id: project })
    await request('scenes/apply', { change: { action: 'bind', instance: { ...v, name: '甲室更新' } } })
    await page.goBack()
    await text(page, '实例、版本或权限已变化，无法恢复暂存操作。请重新核对后再编辑。').waitFor()
    assert.equal(await field(page, '操作名称').count(), 0)
    await button(page, '放弃暂存').click()
    await button(page, '新建操作').click()
    await field(page, '操作标识').fill('meeting')
    await field(page, '操作名称').fill('会议模式')
    await select('调用来源', '控制端应用')
    for (const size of [...layouts].reverse()) {
      await page.setViewportSize(size)
      await prepare()
      await resume()
      await text(page, '当前没有可选的已发布流程。').waitFor()
      await noOverflow(page)
    }
    await prepare()
    await publishGraphs(async () => {
      await resume()
      await text(page, '当前可见的执行图都还没有发布版本。').waitFor()
      await prepare()
    })
    await resume()
    await select('固定流程', '本地计算 · 最新 v1')
    await text(page, '此版本没有匹配调用来源的入口。').waitFor()
    await requireSelection(page, '请选择与调用来源匹配的固定入口。')
    await select('调用来源', '控制台')
    await select('固定入口', 'start')
    await select('调用来源', '控制端应用')
    await requireSelection(page, '请选择与调用来源匹配的固定入口。')
    await prepare()
    await resume()
    await select('调用来源', '控制台')
    assert.deepEqual(sent, [])
  } finally {
    page.off('request', listen)
  }
}
