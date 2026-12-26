// This test receives the post-rollback deployment journal from the Go fixture.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { launch } from './runtime.mjs'
import { api, button, identifier, noOverflow, text } from './live.mjs'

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

try {
  const manager = await login('builder', 390)
  const reader = await login('limited', 390)
  let seen = 0
  for (const release of releases) {
    for (const original of release.targets) {
      const { id, before, after, artifact, target } = original
      const deep = url + '/console/delivery?' + new URLSearchParams({ project, panel: 'deploy', deployment: id })
      const ref = { projectId: project, id }
      const detail = await api(manager, url, 'delivery/deployments/inspect', ref)
      assert.equal(detail.releaseId, release.id)
      assert.equal(detail.artifact.buildId, artifact.buildId)
      assert.deepEqual(detail.before, before)
      assert.deepEqual(detail.after, after)
      await manager.goto(deep)
      const panel = manager.getByRole('dialog', { name: '部署详情' })
      await identifier(panel, id).waitFor()
      await identifier(panel, release.id).waitFor()
      for (const [label, base] of [['部署前基线', before], ['部署后基线', after]]) {
        const card = text(panel, label).locator('..')
        await text(card, '版本槽 ' + (base.slot || '无')).waitFor()
        await text(card, '摘要 ' + (base.digest || '无')).waitFor()
      }
      const summary = await panel.innerText()
      for (const value of [target.fingerprint, '策略 ' + target.policyRevision, artifact.buildId]) {
        assert.ok(value && summary.includes(value), 'missing historical release evidence')
      }
      const link = await panel.getByRole('link', { name: '关联构建' }).getAttribute('href')
      assert.equal(new URL(link, url).searchParams.get('build'), artifact.buildId)
      await noOverflow(manager)
      await api(reader, url, 'delivery/deployments/inspect', ref, 403)
      if (original.reason === 'health_failed') {
        // Older bookmarks supplied only a project and deployment number.
        const legacy = new URL(deep)
        legacy.searchParams.delete('panel')
        await manager.goto(legacy.href)
        await identifier(panel, id).waitFor()
        await manager.reload()
        await identifier(panel, id).waitFor()
        await text(panel, '摘要 ' + after.digest).waitFor()
        await button(panel, '关闭详情').click()
        await panel.waitFor({ state: 'hidden' })
        assert.ok(!new URL(manager.url()).searchParams.has('deployment'))
        legacy.searchParams.append('deployment', releases[0].targets[0].id)
        await manager.goto(legacy.href)
        await manager.getByText(/无法查看该部署/).waitFor()
        assert.equal(await text(manager, '部署后基线').count(), 0)
        await reader.goto(deep)
        await reader.getByText(/请通过有权查看的项目和部署编号打开详情|无法查看该部署/).waitFor()
        const body = await reader.content()
        for (const value of [target.fingerprint, before.digest, after.digest]) assert.ok(value && !body.includes(value))
        assert.equal(await text(reader, '部署后基线').count(), 0)
        await noOverflow(reader)
      }
      seen++
    }
  }
  assert.equal(seen, 5)
  assert.deepEqual(errors, [])
  console.log('five deployment bookmarks after rollback, original slots, pins, policies and build links; restricted reader denied')
} finally {
  await browser.close()
}
