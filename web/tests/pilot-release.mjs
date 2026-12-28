// This test receives the post-rollback deployment journal from the Go fixture.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { launch } from './runtime.mjs'
import { api, button, noOverflow, text, verifyCopy } from './live.mjs'

const { url, password, project, releases } = JSON.parse(readFileSync(0, 'utf8'))
assert.equal(new URL(url).hostname, '127.0.0.1')
const browser = await launch()
const errors = []
async function login(handle, width) {
  const page = await browser.newPage({ viewport: { width, height: 880 } })
  page.on('pageerror', e => errors.push(e.name))
  page.setDefaultTimeout(12000)
  await api(page, url, 'login', { space: 'east', handle, password })
  return page
}

async function deniedBookmark(page, address) {
  let inspections = 0
  const observe = request => {
    if (request.url().endsWith('/delivery/deployments/inspect')) inspections++
  }
  page.on('request', observe)
  try {
    await page.goto(address)
    await text(page, '此项目链接已失效或当前账号未获授权。').waitFor()
    assert.equal(inspections, 0)
    assert.equal(await text(page, '部署后基线').count(), 0)
  } finally {
    page.off('request', observe)
  }
}

try {
  const manager = await login('builder', 1440)
  const reader = await login('limited', 390)
  let seen = 0
  for (const release of releases) {
    for (const original of release.targets) {
      const { id, before, after, artifact, target } = original
      const deep = url + '/console/projects?' + new URLSearchParams({ project, tab: 'delivery', panel: 'deploy', deployment: id })
      const ref = { projectId: project, id }
      const detail = await api(manager, url, 'delivery/deployments/inspect', ref)
      assert.equal(detail.runId, release.id)
      assert.equal(detail.artifact.buildId, artifact.buildId)
      assert.deepEqual(detail.before, before)
      assert.deepEqual(detail.after, after)
      await manager.goto(deep)
      const panel = manager.getByRole('dialog', { name: '部署详情' })
      const baseline = label => text(panel, label).locator('..')
      // A deployment and its job may have the same ID. Check each named field.
      const verifyDeployment = () => verifyCopy(manager, '复制部署编号', id, panel)
      await verifyDeployment()
      await verifyCopy(manager, '复制作业编号', detail.jobId, panel)
      await verifyCopy(manager, '复制运行编号', release.id, panel)
      for (const [label, base] of [['部署前基线', before], ['部署后基线', after]]) {
        const card = baseline(label)
        await text(card, '版本槽 ' + (base.slot || '无')).waitFor()
        await text(card, '摘要 ' + (base.digest || '无')).waitFor()
      }
      const summary = await panel.innerText()
      for (const value of [target.fingerprint, '策略 ' + target.policyRevision, artifact.buildId]) {
        assert.ok(value && summary.includes(value), 'missing historical release evidence')
      }
      const link = await panel.getByRole('link', { name: '关联构建' }).getAttribute('href')
      const build = new URL(link, url)
      assert.equal(build.pathname, '/console/projects')
      assert.equal(build.searchParams.get('tab'), 'delivery')
      assert.equal(build.searchParams.get('project'), project)
      assert.equal(build.searchParams.get('build'), artifact.buildId)
      await noOverflow(manager)
      await manager.setViewportSize({ width: 390, height: 880 })
      await noOverflow(manager)
      await manager.setViewportSize({ width: 1440, height: 880 })
      await api(reader, url, 'delivery/deployments/inspect', ref, 403)
      if (original.reason === 'health_failed') {
        // The deployment number can also select the correct project subpanel.
        const legacy = new URL(deep)
        legacy.searchParams.delete('panel')
        await manager.goto(legacy.href)
        await verifyDeployment()
        await manager.reload()
        await verifyDeployment()
        await text(baseline('部署后基线'), '摘要 ' + after.digest).waitFor()
        await button(panel, '关闭详情').click()
        await panel.waitFor({ state: 'hidden' })
        assert.ok(!new URL(manager.url()).searchParams.has('deployment'))
        legacy.searchParams.append('deployment', releases[0].targets[0].id)
        await deniedBookmark(manager, legacy.href)
        await deniedBookmark(reader, deep)
        const body = await reader.content()
        for (const value of [target.fingerprint, before.digest, after.digest]) assert.ok(value && !body.includes(value))
        await noOverflow(reader)
      }
      seen++
    }
  }
  assert.equal(seen, 4)
  assert.deepEqual(errors, [])
  console.log('four deployment bookmarks after rollback, original slots, pins, policies and build links; restricted reader denied')
} finally {
  await browser.close()
}
