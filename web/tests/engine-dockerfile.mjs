import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { launch, withHost } from './runtime.mjs'
import { api, button, choose, enable, field } from './live.mjs'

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
    await page.getByRole('group', { name: '执行链预设' }).getByText('已有产物构建镜像', { exact: true }).click()
    await page.getByText(/仅显示目录产物/).waitFor()
    assert.equal(await button(page, '创建并预检发布').isDisabled(), true)
    const saved = page.waitForRequest(r => r.method() === 'POST' && new URL(r.url()).pathname.endsWith('/engine/save'))
    await button(page, '创建并编辑执行链').click()
    const { draft } = (await saved).postDataJSON()
    const image = draft.nodes.find(n => n.type === 'containers.dockerfile')
    assert.equal(image.inputs.find(i => i.name === 'context').value, 'release')
    assert.equal(image.inputs.find(i => i.name === 'dockerfile').value, 'ci/Containerfile')
    assert.equal(image.inputs.find(i => i.name === 'artifact').from, 'start')
    assert.ok(!image.inputs.some(i => i.name === 'target'))
    await button(page, '节点 image').click()
    await page.getByText(/经典构建器的 RUN 指令无网络/).waitFor()
    assert.deepEqual(errors, [])
    console.log('Dockerfile wizard, directory binding, path validation and explicit server selection passed')
  }, undefined, 'containers')
} finally {
  await browser.close()
}
