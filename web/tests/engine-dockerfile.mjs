import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { launch, withHost } from './runtime.mjs'
import { api, box, button, choose, enable, field, settledMenu } from './live.mjs'
import { hostLabel } from '../src/features/engine/dockerSteps.ts'

// Use an empty disposable host. A draft must be editable without a Docker
// server; preflight must never silently pick a socket on the manager.
const browser = await launch()
try {
  await withHost(process.env.MATRESTRA_WEB_DIST || 'dist-containers', async (url, _, runtime) => {
    const page = await browser.newPage({ viewport: { width: 1366, height: 900 } })
    page.setDefaultTimeout(10000)
    const errors = []
    page.on('pageerror', e => errors.push(e.message))
    const password = readFileSync(join(runtime.root, 'db', 'initial-root-password.txt'), 'utf8').trim()
    await api(page, url, 'login', { space: 'default', handle: 'root', password })
    await enable(page, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery', 'containers')
    const project = await api(page, url, 'projects/apply', { change: { action: 'create', name: '目录构建' } })
    const set = await api(page, url, 'projects/variable-sets/change', { action: 'create', projectId: project.id, name: '镜像发布' })
    const change = { name: 'CHANNEL', kind: 'text', value: 'desktop-build-value', projectId: project.id, setId: set.id, change: '镜像参数' }
    const { stamp } = await api(page, url, 'projects/settings/preview', change)
    const { token } = await api(page, url, 'projects/settings/review', { change, stamp })
    await api(page, url, 'projects/settings/apply', { change, token })
    const route = url + '/console/projects?project=' + project.id + '&tab=delivery&panel=chains&recipe=BUILD_IMAGE'
    await page.goto(route)
    const skip = button(page, '跳过并进入工作台')
    const method = page.getByRole('combobox', { name: '镜像构建方式' })
    await skip.or(method).first().waitFor()
    if (await skip.isVisible()) {
      await skip.click()
      await page.waitForURL('**/console/home')
      await page.goto(route)
    }
    await choose(page, '镜像构建方式', '目录产物 · Dockerfile')
    const root = field(page, '上下文目录')
    const file = field(page, 'Dockerfile 相对路径')
    assert.equal(await root.inputValue(), '.')
    assert.equal(await file.inputValue(), 'Dockerfile')
    await file.fill('../unsafe')
    assert.equal(await button(page, '创建并编辑执行链').isDisabled(), true)
    await page.getByText(/请输入产物内的相对路径/).waitFor()
    await root.fill('release')
    await file.fill('ci/Containerfile')
    await button(page, '添加构建参数').click()
    assert.ok(await button(page, '创建并编辑执行链').isDisabled())
    await choose(page, '构建参数来源集合 1', '镜像发布')
    await choose(page, '构建参数来源变量 1', 'CHANNEL · v1')
    await field(page, '构建参数名称 1').fill('HTTP_PROXY')
    assert.ok(await button(page, '创建并编辑执行链').isDisabled())
    await field(page, '构建参数名称 1').fill('APP_CHANNEL')
    await page.getByRole('group', { name: '执行链预设' }).getByText('已有产物构建镜像', { exact: true }).click()
    await page.getByText(/仅显示目录产物/).waitFor()
    assert.equal(await button(page, '创建并预检发布').isDisabled(), true)
    const saved = page.waitForRequest(r => r.method() === 'POST' && new URL(r.url()).pathname.endsWith('/engine/save'))
    await button(page, '创建并编辑执行链').click()
    const { draft } = (await saved).postDataJSON()
    const image = draft.nodes.find(n => n.type === 'containers.dockerfile')
    assert.equal(image.buildArgs.length, 1)
    assert.equal(image.buildArgs[0].name, 'APP_CHANNEL')
    assert.equal(image.buildArgs[0].setId, set.id)
    assert.equal(image.buildArgs[0].setting.version, 1)
    assert.ok(!JSON.stringify(draft).includes('desktop-build-value'))
    assert.equal(image.inputs.find(i => i.name === 'context').value, 'release')
    assert.equal(image.inputs.find(i => i.name === 'dockerfile').value, 'ci/Containerfile')
    assert.equal(image.inputs.find(i => i.name === 'artifact').from, 'start')
    assert.ok(!image.inputs.some(i => i.name === 'target'))
    await button(page, '节点 image').click()
    await field(page, '构建参数名称 1').waitFor()
    assert.equal(await field(page, '构建参数名称 1').inputValue(), 'APP_CHANNEL')
    await page.getByText(/经典构建器的 RUN 指令无网络/).waitFor()

    // Model a project with two different directory references. The previous
    // workspace is the shell input. Only its named output feeds Dockerfile.
    // Persist the resulting graph through the real local draft API.
    const projectId = project.id
    const host = { projectId, targetId: 'server.demo', revision: 3, name: '隔离构建机', stage: 'test',
      platform: 'linux/amd64', engine: 'demo', fingerprint: 'synthetic', policyRevision: 2, credentialVersion: 1 }
    const products = [{ name: 'bundle', path: 'out', kind: 'directory' }, { name: 'binary', path: 'app', kind: 'file' }]
    const profile = { projectId, id: 'B'.repeat(26), revision: 2, name: '准备目录', timeout: 60, script: '', products,
      machine: { projectId, target: 'builder', reference: 'demo', environment: 'dev' } }
    const workspace = 'A'.repeat(26)
    const fixture = (path, json) => page.route(url + '/api/v1/' + path, request => request.fulfill({ json }))
    await fixture('containers', { canImage: true, targets: [host], items: [] })
    await fixture('delivery/builds', { canBuild: true, profiles: [profile], items: [] })
    await fixture('delivery/artifacts', { more: false, items: products.map((product, index) => ({
      projectId, product, id: index ? 'C'.repeat(26) : workspace, executable: !!index, platform: host.platform,
      digest: 'b'.repeat(64), bytes: 123, version: 1, createdAt: 9000, pins: [],
    })) })
    await page.goto(route)
    await choose(page, '镜像构建方式', '目录产物 · Dockerfile')
    await choose(page, '执行链构建配置', '准备目录 · builder · 修订 2', '准备目录')
    await page.getByRole('radio', { name: '历史工作目录' }).click()
    const source = box(page, '选择历史工作目录 workspace')
    await source.press('Enter')
    const menu = await settledMenu(page, source, '选择历史工作目录 workspace')
    const entries = menu.locator('.ant-select-item-option:visible')
    await entries.first().waitFor()
    assert.equal(await entries.count(), 1)
    await entries.filter({ hasText: 'bundle · 目录' }).click()
    await choose(page, '镜像构建服务器', hostLabel(host))
    await choose(page, '构建镜像后', 'Docker Compose')
    await root.fill('release')
    await file.fill('ci/Custom')
    await field(page, 'Compose 清单').fill('services:\n  api:\n    image: $VEYOPS_IMAGE\n  jobs:\n    image: $VEYOPS_IMAGE\n    depends_on: [api]')
    await field(page, '执行链名称').fill('工作目录到 Dockerfile 和 Compose')
    await button(page, '创建并编辑执行链').click()
    await button(page, '节点 docker2').waitFor()
    const record = await api(page, url, 'engine/detail', { id: new URL(page.url()).searchParams.get('chain'), version: 0 })
    const nodes = record.draft.nodes
    const start = nodes.find(n => n.type === 'engine.start')
    const shell = nodes.find(n => n.type === 'delivery.shell')
    const built = nodes.find(n => n.type === 'containers.dockerfile')
    const binding = (node, key) => node.inputs.find(i => i.name === key)
    assert.equal(start.parameters.find(v => v.name === 'workspace').default, workspace)
    assert.equal(binding(shell, 'workspace').from, start.id)
    assert.equal(binding(shell, 'repository'), undefined)
    assert.equal(binding(built, 'artifact').from, shell.id)
    assert.equal(binding(built, 'artifact').port, 'product_bundle_id')
    assert.equal(binding(built, 'context').value, 'release')
    assert.equal(binding(built, 'dockerfile').value, 'ci/Custom')
    assert.equal(binding(built, 'target').value, 'server.demo@3')
    const services = nodes.filter(n => n.type === 'containers.deploy')
    assert.equal(services.length, 2)
    for (const service of services) {
      assert.equal(binding(service, 'target').value, 'server.demo@3')
      assert.equal(binding(service, 'image').from, built.id)
      assert.equal(binding(service, 'image').port, 'image')
    }
    // Rebuild links hold only identifiers. A fresh receipt, exact artifact
    // and the corresponding immutable version supply the approved recipe.
    const previous = { projectId, id: 'op.2026-image', artifactId: workspace, digest: 'sha256:' + 'b'.repeat(64),
      runId: 'D'.repeat(26), state: 'success', host, kind: 'dockerfile', dockerfile: {
        context: 'release', dockerfile: 'ci/Containerfile', arguments: ['APP_CHANNEL'],
      } }
    await fixture('containers', { canImage: true, targets: [host], items: [previous] })
    const priorRun = { id: previous.runId, graphId: 'E'.repeat(26), version: 9 }
    await fixture('engine/progress', { run: priorRun, attempts: [{ operation: previous.id, node: image.id }] })
    await fixture('engine/version', { release: { version: priorRun.version }, plan: { draft } })
    const rebuild = route + '&artifact=' + workspace + '&docker=' + host.targetId + '&buildRecord=' + previous.id
    await page.goto(rebuild)
    await page.getByText('已核对原目录产物和 Dockerfile 路径', { exact: true }).waitFor()
    await field(page, '构建参数名称 1').waitFor()
    assert.equal(await field(page, '构建参数名称 1').inputValue(), 'APP_CHANNEL')
    assert.equal(await root.inputValue(), 'release')
    assert.equal(await file.inputValue(), 'ci/Containerfile')
    const again = page.waitForRequest(r => r.method() === 'POST' && new URL(r.url()).pathname.endsWith('/engine/save'))
    await button(page, '创建并编辑执行链').click()
    const recreated = (await again).postDataJSON().draft
    assert.equal(recreated.nodes.length, 3)
    const restored = recreated.nodes.find(n => n.type === 'containers.dockerfile')
    assert.equal(binding(restored, 'target').value, 'server.demo@3')
    assert.deepEqual(restored.buildArgs, image.buildArgs)
    assert.equal(recreated.nodes.find(n => n.type === 'engine.start').parameters.find(v => v.kind === 'artifact').default, workspace)
    await button(page, '节点 image').waitFor()
    await fixture('engine/progress', { run: priorRun, attempts: [] })
    await page.goto(rebuild)
    await page.getByText(/无法读取原执行链的参数绑定/).waitFor()
    assert.ok(await button(page, '创建并编辑执行链').isDisabled())
    await fixture('containers', { canImage: true, targets: [host], items: [{ ...previous, digest: 'sha256:' + '5'.repeat(64) }] })
    await page.goto(rebuild)
    await page.getByText(/无法核对原构建、目录摘要或目标服务器/).waitFor()
    assert.equal(await button(page, '创建并编辑执行链').count(), 0)
    assert.deepEqual(errors, [])
    console.log('Dockerfile wizard, workspace, directory output, explicit server selection and Compose chaining passed')
  }, undefined, 'containers')
} finally {
  await browser.close()
}
