import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { parse } from 'yaml'
import { launch, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, choose, enable, field, member, settledDialog, text } from './live.mjs'

// Exercise the real shell, account and project picker. All inventory requests
// stay local to the browser fixture. Never invoke a real container daemon.
const browser = await launch()
try {
  await withHost('dist-containers', async (url, code) => {
    assert.equal(new URL(url).hostname, '127.0.0.1')
    const viewport = { width: 1366, height: 900 }
    const admin = await browser.newPage({ viewport })
    const page = await browser.newPage({ viewport })
    page.setDefaultTimeout(15000)
    const errors = [], unexpected = [], reads = [], downloads = []
    page.on('pageerror', err => errors.push(err.message))
    page.on('download', d => downloads.push(d.suggestedFilename()))
    await bootstrap(admin, url, code)
    await enable(admin, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery', 'containers')
    const reader = await member(admin, page, url, 'config-export', '配置查看')
    await assign(admin, url, reader.id, '查看配置', ['projects.create', 'projects.read', 'projects.manage',
      'delivery.read', 'delivery.artifacts', 'containers.read'])
    const { id: projectId } = await api(page, url, 'projects/apply', { change: { action: 'create', name: '容器配置夹具' } })
    const target = { projectId, targetId: 'first', revision: 3 }
    const host = { ...target, name: '主机甲', engine: 'first-engine', stage: 'test', policyRevision: 2, credentialVersion: 1,
      registry: '', registryVersion: 0, platform: 'linux/amd64', fingerprint: 'pin' }
    const other = { ...host, name: '主机乙', targetId: 'second', engine: 'second-engine' }
    const image = 'sha256:' + 'd'.repeat(64)
    const make = (name, id) => ({
      id: id.repeat(64), name, image, state: 'running', health: 'healthy', startedAt: 1, finishedAt: 0, restartCount: 0,
      ports: [], exitCode: 0, autoRemove: false, user: 'app', workingDir: '/app', network: 'bridge', restart: 'on-failure',
      readOnly: true, privileged: false, arguments: 2, environment: 1,
      mounts: [{ type: 'volume', name: 'data', destination: '/data', access: 'ro', sourceName: 'must-not-export' }],
      config: { imageRef: 'app:old', project: 'shop', service: 'web', restartMaxRetry: 3, environment: ['TOKEN'],
        entry: 'entry', labels: ['must-not-export'], portBindings: [], networks: ['bridge'], memory: 0, nanoCpus: 0 },
    })
    const one = make('web-1', 'a'), two = make('web-2', 'b')
    const third = { ...make('offline', 'c'), config: undefined }
    let response = 'ok'
    const held = Promise.withResolvers(), release = Promise.withResolvers(), finished = Promise.withResolvers()
    await page.route(/\/api\/v1\/containers(?:\/.*)?$/, async route => {
      const path = new URL(route.request().url()).pathname.slice('/api/v1/containers'.length)
      if (!path) return route.fulfill({ json: { targets: [host, other], items: [], more: false } })
      if (path !== '/inventory') {
        unexpected.push(path)
        return route.fulfill({ status: 404 })
      }
      reads.push(route.request().postDataJSON())
      if (response === 'denied') return route.fulfill({ status: 403, json: {} })
      const json = { host: response === 'rebound' ? { ...host, engine: 'different-engine' } : host,
        containers: response === 'gone' ? [one, third] : [one, two, third], images: [], volumes: [] }
      if (response === 'held') {
        held.resolve()
        await release.promise
        try { await route.fulfill({ json }) } finally { finished.resolve() }
      } else await route.fulfill({ json })
    })

    await page.goto(url + '/console/containers?project=' + projectId + '&target=' + host.targetId)
    const row = page.getByRole('article', { name: 'web-1', exact: true })
    await button(row, '查看配置').click()
    const single = await settledDialog(page)
    const content = dialog => dialog.getByLabel('配置文本').textContent()
    await single.getByRole('tab', { name: 'Compose 模板' }).click()
    assert.deepEqual(Object.keys(parse(await content(single)).services), ['web'])
    await single.getByRole('tab', { name: 'docker run 文本' }).click()
    assert.equal((await content(single)).match(/^docker run /gm).length, 1)
    await page.keyboard.press('Escape')
    await single.waitFor({ state: 'hidden' })

    await field(page, '查找容器').fill('web')
    await button(page, '导出容器配置').click()
    const dialog = await settledDialog(page)
    await button(dialog, '选中筛选结果（2）').click()
    await button(dialog, '读取配置').click()
    const compose = await content(dialog)
    assert.equal(compose.includes('must-not-export'), false)
    const services = parse(compose).services
    assert.equal(services.web.restart, 'on-failure:3')
    assert.equal(services.web.volumes[0].read_only, true)
    assert.equal(services['web-2'].image, image)
    assert.equal(services['web-2'].environment.TOKEN, '<填写实际值>')
    const download = async (label, filename, value) => {
      const before = reads.length
      const file = page.waitForEvent('download')
      await button(dialog, label).click()
      const received = await file
      assert.equal(reads.length, before + 1)
      assert.equal(received.suggestedFilename(), filename)
      assert.equal(await readFile(await received.path(), 'utf8'), value)
      await received.delete()
    }
    await download('下载模板', 'compose.template.yaml', compose)
    await text(dialog, 'docker run 文本').click()
    const run = await content(dialog)
    assert.equal(run.match(/^docker run /gm).length, 2)
    assert.equal(run.includes('must-not-export'), false)
    await download('下载 docker run 文本', 'docker-run.txt', run)
    const copies = await page.evaluateHandle(() => {
      const writes = []
      Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: async v => writes.push(v) } })
      return writes
    })
    const beforeCopy = reads.length
    await button(dialog, '复制草稿').click()
    await text(dialog, '已复制').waitFor()
    assert.equal(reads.length, beforeCopy + 1)
    assert.deepEqual(await copies.jsonValue(), [run])

    // Changing the selection invalidates the old output. A missing config
    // must be identified, while the other two remain available in the draft.
    await choose(page, '导出容器', 'offline · ' + 'c'.repeat(12))
    await page.keyboard.press('Escape')
    assert.equal(await dialog.getByLabel('配置文本').count(), 0)
    await button(dialog, '读取配置').click()
    await text(dialog, '可导出 2 / 3 个容器').waitFor()
    assert.equal(Object.keys(parse(await content(dialog)).services).length, 2)
    await button(dialog, '选中筛选结果（2）').click()
    await button(dialog, '读取配置').click()
    await text(dialog, '可导出 2 / 2 个容器').waitFor()

    for (const stale of ['rebound', 'gone', 'changed', 'denied']) {
      response = stale
      if (stale === 'changed') two.readOnly = false
      await button(dialog, stale === 'denied' ? '复制草稿' : '下载模板').click()
      await dialog.getByText(/未导出/).waitFor()
      assert.equal(await dialog.getByLabel('配置文本').count(), 0)
      assert.deepEqual(await copies.jsonValue(), [run])
      assert.equal(downloads.length, 2)
      two.readOnly = true
      response = 'ok'
      await button(dialog, '重新读取').click()
      await text(dialog, '可导出 2 / 2 个容器').waitFor()
    }
    response = 'held'
    try {
      const pending = page.waitForRequest(r => r.url().endsWith('/containers/inventory'))
      await button(dialog, '下载模板').click()
      await pending
      await held.promise
      await page.keyboard.press('Escape')
      await dialog.waitFor({ state: 'hidden' })
    } finally { release.resolve() }
    await finished.promise
    await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
    assert.equal(downloads.length, 2)
    assert.deepEqual(await copies.jsonValue(), [run])
    await copies.dispose()
    for (const input of reads) assert.deepEqual(input, target)
    assert.deepEqual(unexpected, [])
    assert.deepEqual(errors, [])
    await page.close()
    await admin.close()
  }, run => run('setup-code'), 'containers')
  console.log('Same-host Compose and docker run previews, downloads, copies and stale access checks passed')
} finally {
  await browser.close()
}
