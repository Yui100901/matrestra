import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, choose, enable, member, settledDialog, text } from './live.mjs'

// Use actual membership, login and project selection. The registry and daemon
// surfaces are synthetic. Unexpected requests never fall through to Docker.
export async function checkImageTransfers(browser) {
  await withHost('dist-containers', async (url, code) => {
    assert.equal(new URL(url).hostname, '127.0.0.1')
    const admin = await browser.newPage()
    const page = await browser.newPage()
    page.setDefaultTimeout(15000)
    const errors = [], unexpected = [], plans = [], writes = [], retries = [], items = []
    page.on('pageerror', e => errors.push(e.message))
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery', 'containers')
    const user = await member(admin, page, url, 'image-transfer', '镜像传输')
    await assign(admin, url, user.id, '镜像传输', ['projects.create', 'projects.read', 'projects.manage',
      'delivery.read', 'delivery.artifacts', 'containers.read', 'containers.image'])
    const { id: projectId } = await api(page, url, 'projects/apply', { change: { action: 'create', name: '镜像传输夹具' } })
    const make = (name, targetId, registry, stage = 'test') => ({
      name, stage, projectId, targetId, registry, engine: 'local-' + targetId,
      policyRevision: 4, revision: 3, platform: 'linux/amd64', registryVersion: 2, credentialVersion: 1,
    })
    const targets = [make('甲机', 'one', 'example.invalid/target'), make('乙机', 'two', ''), make('丙机', 'prod', '', 'production')]
    const repo = 'example.invalid/source'
    const ok = (route, json) => route.fulfill({ status: 200, json })
    await page.route(/\/api\/v1\/containers(?:\/.*)?$/, async route => {
      const path = new URL(route.request().url()).pathname.slice('/api/v1/containers'.length)
      const input = route.request().postDataJSON()
      const found = id => items.find(v => v.id === id)
      if (!path) return ok(route, { targets, items: items.filter(v => !input.id || input.id === v.id), canImage: true, more: false })
      if (path === '/registry/config') return ok(route, { target: input, readOnly: true, policyRevision: 2, version: 3,
        host: 'example.invalid', repository: 'source' })
      if (path === '/registry/tags') return ok(route, { tags: ['stable', 'old'], next: '' })
      if (path === '/image-transfers/preview') {
        plans.push(input)
        const host = targets.find(h => h.targetId === input.target.targetId)
        const failed = host.targetId === 'two'
        const targetRepository = input.toRegistry ? host.registry : repo
        const record = {
          id: 'receipt-' + plans.length, projectId, host, kind: input.toRegistry ? 'registry_copy' : 'image_distribution',
          transfer: { source: input.source, sourceRepository: repo, targetRepository, targetTag: input.targetTag, replace: input.replace,
            platform: host.platform, attempt: 1, previous: input.toRegistry ? 'sha256:' + 'b'.repeat(64) : '' },
          batchId: input.toRegistry ? 'mirror' : 'group', createdAt: Date.now(), expiresAt: Date.now() + 600000,
          registryTag: input.tag, manifest: 'sha256:' + 'a'.repeat(64), revision: 1, name: targetRepository + ':' + input.targetTag,
          state: failed ? 'failed' : 'preview', outcome: failed ? 'transfer_target_unavailable' : '', actions: failed ? [] : ['execute'],
        }
        items.unshift(record)
        return ok(route, record)
      }
      if (path === '/image-transfers') return ok(route, { items: items.filter(v => !input.id || v.id === input.id).map(v =>
        v.state === 'failed' ? { ...v, actions: ['retry'] } : v), more: false })
      if (path === '/image-transfers/retry') {
        retries.push(input)
        const prior = found(input.id)
        const retry = { ...prior, id: 'retry', state: 'preview', actions: ['execute'], outcome: '',
          transfer: { ...prior.transfer, attempt: 2, retryOf: prior.id } }
        items.unshift(retry)
        return ok(route, retry)
      }
      if (path === '/decision-preview') return ok(route, { requiresProof: false })
      if (path === '/review') return ok(route, { token: 'confirmed-' + input.change.id })
      if (path === '/apply') {
        writes.push(input)
        const v = found(input.change.id)
        Object.assign(v, { state: 'success', actions: [], outcome: 'verified', revision: v.revision + 1 })
        return ok(route, v)
      }
      unexpected.push(path)
      await route.fulfill({ status: 404 })
    })
    await page.goto(url + '/console/images?project=' + projectId + '&view=records')
    await button(page, '仓库同步与分发').click()
    const dialog = await settledDialog(page)
    await choose(page, '目标服务器', '甲机 · linux/amd64')
    await choose(page, '目标服务器', '乙机 · linux/amd64')
    await page.keyboard.press('Escape')
    await dialog.getByLabel('标签清单').fill('stable:rel\nold:rel')
    await text(dialog, '同一目标标签只能使用一次。').waitFor()
    assert.equal(plans.length, 0)
    await dialog.getByLabel('标签清单').fill('stable:rel')
    await button(dialog, '逐项预检（2）').click()
    await button(dialog, '确认提交所选 1 项').waitFor()
    assert.equal(plans.length, 2)
    assert.equal(plans[0].requestId, plans[1].requestId)
    assert.deepEqual(plans.map(p => p.target.targetId), ['one', 'two'])
    assert.ok(plans.every(p => !p.toRegistry && !p.replace && p.source.targetId === '' && p.source.projectId === projectId && p.targetPolicy === 4))
    assert.equal(writes.length, 0)
    await button(dialog, '确认提交所选 1 项').click()
    await text(dialog, '核验通过').waitFor()
    await button(dialog, '我的传输记录').click()
    await button(dialog, '重试预检').click()
    await button(dialog, '确认提交所选 1 项').waitFor()
    assert.deepEqual(retries, [{ projectId, id: 'receipt-2', revision: 1 }])
    assert.equal(writes.length, 1)
    await button(dialog, '确认提交所选 1 项').click()
    await text(dialog, '核验通过').waitFor()
    await button(dialog, '新建传输').click()
    await button(dialog, '仓库到仓库').click()
    await choose(page, '目标仓库', '甲机 · example.invalid/target')
    await page.keyboard.press('Escape')
    await button(dialog, '从仓库选择标签').click()
    await choose(page, '加入来源标签', 'stable')
    await dialog.getByText('允许替换已有的目标标签').click()
    await button(dialog, '逐项预检（1）').click()
    await dialog.getByText('原目标摘要', { exact: false }).waitFor()
    assert.ok(plans.at(-1).toRegistry && plans.at(-1).replace && plans.at(-1).tag === 'stable')
    assert.equal(writes.length, 2)
    await button(dialog, '确认提交所选 1 项').click()
    await text(dialog, '核验通过').waitFor()
    await button(dialog, '操作详情').click()
    await page.getByText('原目标摘要', { exact: false }).waitFor()
    assert.deepEqual(writes.map(v => v.token), ['confirmed-receipt-1', 'confirmed-retry', 'confirmed-receipt-3'])
    assert.ok(writes.every(v => v.change.action === 'execute'))
    assert.deepEqual(unexpected, [])
    assert.deepEqual(errors, [])
    await admin.close()
    await page.close()
    console.log('Image transfer previews, scoped retries and registry confirmation passed')
  }, run => run('setup-code'), 'containers')
}

if (import.meta.main) {
  const browser = await launch()
  try { await checkImageTransfers(browser) } finally { await browser.close() }
}
