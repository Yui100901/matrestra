import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { launch, withHost } from './runtime.mjs'
import { api, box, button, enable, field, settledMenu } from './live.mjs'
import { copyProfile, workspaceExclusions } from '../src/api/productPorts.ts'

assert.deepEqual(workspaceExclusions('cache\r\n\n tmp/build.log '), { error: '', paths: ['cache', 'tmp/build.log'] })
for (const invalid of ['.', '..', 'src/../x', 'a\\b', 'x/', '/tmp', '.git/config', 'cache/*', 'x?', 'cache']) {
  assert.match(workspaceExclusions('cache\n' + invalid).error, /第 2 行/)
}
const profile = { name: 'source', excludePaths: ['src/cache'] }
copyProfile(profile).excludePaths.push('copy')
assert.deepEqual(profile.excludePaths, ['src/cache'])

// The host and graph API use a temporary local installation. Only a fake
// machine and build / artifact data are supplied. Never submit a run.
const browser = await launch()
try {
  await withHost('dist-complete', async (url, _, runtime) => {
    const page = await browser.newPage({ viewport: { width: 1366, height: 900 } })
    page.setDefaultTimeout(12000)
    const errors = []
    page.on('pageerror', e => errors.push(e.message))
    const call = (name, data) => api(page, url, name, data)
    const click = name => button(page, name).click()
    const password = readFileSync(join(runtime.root, 'db', 'initial-root-password.txt'), 'utf8').trim()
    await call('login', { space: 'default', handle: 'root', password })
    await enable(page, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery')
    const { id: projectId } = await call('projects/apply', { change: { action: 'create', name: '工作目录测试' } })
    const start = url + '/console/projects?project=' + projectId + '&tab=delivery&panel='
    const profiles = []
    const route = (path, handle) => page.route(url + '/api/v1/' + path, r => r.fulfill({ json: handle(r.request().postDataJSON()) }))
    await page.route(url + '/api/v1/projects/detail', async route => {
      const response = await route.fetch()
      const data = await response.json()
      data.references.push({ id: 'use', entry: 'ssh', purposes: ['AUTOMATE'], fields: ['summary'],
        resource: { owner: 'nodes', kind: 'server', revision: 1, name: '构建机', id: 'builder' } })
      await route.fulfill({ response, json: data })
    })
    await route('delivery/builds', () => ({ canConfigure: true, canBuild: true, profiles, recent: [] }))
    await route('delivery/builds/apply', input => {
      const record = { ...input.profile, id: (profiles.length ? 'B' : 'A').repeat(26), revision: 1 }
      profiles.push(record)
      return record
    })
    const product = { name: 'workspace', kind: 'directory', path: '.' }
    const artifact = { product, projectId, id: 'C'.repeat(26), buildId: 'D'.repeat(26), graphId: 'E'.repeat(26),
      runId: 'F'.repeat(26), digest: 'a'.repeat(64), bytes: 40, platform: 'linux/amd64', version: 1,
      createdAt: Date.now(), pins: [], step: 'build', excludePaths: ['cache'] }
    let valid = false
    const checks = []
    await route('delivery/artifacts', () => ({ items: [artifact], more: false, canPrune: false }))
    await route('delivery/artifacts/verify', input => {
      checks.push(input)
      return { ...artifact, checks: [], valid, invalidReason: valid ? undefined : 'workspace_excluded' }
    })
    await page.goto(start + 'outputs')
    const skip = button(page, '跳过并进入工作台')
    await skip.or(button(page, '核验原件')).first().waitFor()
    if (await skip.isVisible()) {
      await skip.click()
      await page.waitForURL('**/console/home')
      await page.goto(start + 'outputs')
    }
    await click('核验原件')
    await page.getByText(/历史工作目录包含当前规则排除的文件/).waitFor()
    const rearchive = page.getByRole('link', { name: '重新归档工作目录' })
    const href = await rearchive.getAttribute('href')
    assert.match(href, /recipe=BUILD_ONLY/)
    await page.goto(new URL(href, url).href)
    await page.getByRole('button', { name: /新建构建配置$/ }).click()
    await field(page, '构建脚本').fill('./build.sh')
    await click('保存工作目录')
    assert.equal(await field(page, '产物路径 1').inputValue(), '.')
    await page.getByText(/自动排除各层目录中的 .git/).waitFor()
    const save = button(page, '保存并绑定')
    const excludes = field(page, '排除路径')
    for (const value of ['cache\n../tmp', 'cache\ncache', 'cache\n*.log']) {
      await excludes.fill(value)
      await page.getByText(/第 2 行/).waitFor()
      assert.equal(await save.isEnabled(), false)
    }
    await excludes.fill('cache\n\n tmp/build.log ')
    await save.click()
    const copy = page.getByRole('button', { name: /复制配置$/ })
    await copy.waitFor()
    assert.deepEqual(profiles[0].products, [product])
    assert.deepEqual(profiles[0].excludePaths, ['cache', 'tmp/build.log'])
    await copy.click()
    assert.equal(await excludes.inputValue(), 'cache\ntmp/build.log')
    await click('仅保存指定路径')
    assert.equal(await excludes.count(), 0)
    await field(page, '产物路径 1').fill('dist')
    await save.click()
    await save.waitFor({ state: 'hidden' })
    assert.equal(profiles[1].products[0].path, 'dist')
    assert.equal('excludePaths' in profiles[1], false)
    assert.deepEqual(profiles[0].excludePaths, ['cache', 'tmp/build.log'])

    const name = '复用历史工作目录'
    const parameters = [{ name: 'archive', kind: 'artifact', label: '历史工作目录', required: true }]
    const draft = { nodes: [
      { id: 'entry', type: 'engine.start', version: 1, sources: ['MANUAL'], parameters },
      { id: 'done', type: 'engine.end', version: 1, outputs: parameters, inputs: [{ name: 'archive', from: 'entry', port: 'archive' }] },
    ], edges: [{ from: 'entry', to: 'done' }] }
    const { id, revision } = await call('engine/save', { name, projectId, draft })
    const { plan } = await call('engine/preview', { id, revision, name, draft })
    await call('engine/publish', { id, revision, digest: plan.digest })
    await page.goto(start + 'chains')
    await page.getByRole('button', { name: /运行与记录$/ }).click()
    const label = '选择部署产物 archive'
    const selector = box(page, label)
    await selector.press('Enter')
    const menu = await settledMenu(page, selector, label)
    await menu.locator('.ant-select-item-option:visible').filter({ hasText: 'workspace · 目录' }).click()
    await click('手动启动')
    const review = page.getByRole('dialog', { name: '核对手动运行' })
    await review.getByText(/历史工作目录包含当前规则排除的文件/).waitFor()
    await review.getByRole('link', { name: '重新归档工作目录' }).waitFor()
    assert.equal(await button(review, '确认启动').isDisabled(), true)
    await button(review, '取消').click()
    valid = true
    await click('手动启动')
    await review.waitFor()
    assert.equal(await button(review, '确认启动').isEnabled(), true)
    assert.deepEqual(checks, Array(3).fill({ projectId, id: artifact.id }))
    assert.deepEqual(errors, [])
    await page.close()
  }, undefined, 'complete')
  console.log('Workspace archive, copy, exact path and historical preflight desktop acceptance passed')
} finally {
  await browser.close()
}
