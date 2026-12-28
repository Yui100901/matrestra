// The host fixture registers a real graph build on one test engine. Inspect
// the same immutable image from the other engine and follow scoped links.
import assert from 'node:assert/strict'
import { launch } from './runtime.mjs'
import { api, button, settledDialog, text } from './live.mjs'

const { TEST_CONTAINER_URL: url, TEST_CONTAINER_LOGIN: password } = process.env
assert.ok(url && new URL(url).hostname === '127.0.0.1' && password)
const browser = await launch()
try {
  const page = await browser.newPage()
  page.setDefaultTimeout(20000)
  const errors = [], mutations = []
  page.on('pageerror', e => errors.push(e.message))
  page.on('request', r => {
    if (/\/(apply|review|preview|start)$/.test(new URL(r.url()).pathname)) mutations.push(r.method())
  })
  await api(page, url, 'login', { space: 'east', handle: 'integrator', password })
  const { items } = await api(page, url, 'projects/search', { keyword: '', offset: 0, limit: 100 })
  const { id } = items.find(v => v.name === 'container project')
  const data = await api(page, url, 'containers', { projectId: id, id: '', offset: 0 })
  const build = data.items.find(v => v.kind === 'build' && v.state === 'success')
  const host = data.targets.find(h => h.engine !== build.host.engine)
  await page.goto(url + '/console/images?' + new URLSearchParams({ project: id, target: host.targetId, image: build.image }))
  await page.getByRole('button', { name: /构建历史与来源/ }).click()
  const dialog = await settledDialog(page)
  await text(dialog, '项目构建来源').waitFor()
  await dialog.getByText('0 字节', { exact: false }).first().waitFor()
  const link = async name => new URL(await dialog.getByRole('link', { name, exact: true }).getAttribute('href'), url)
  const artifact = await link('查看产物登记')
  assert.equal(artifact.searchParams.get('project'), id)
  assert.equal(artifact.searchParams.get('artifact'), build.artifactId)
  const rebuild = await link('从原产物重建')
  assert.equal(rebuild.searchParams.get('recipe'), 'BUILD_IMAGE')
  assert.equal(rebuild.searchParams.get('docker'), host.targetId)
  assert.equal(rebuild.searchParams.get('artifact'), build.artifactId)
  assert.equal(rebuild.searchParams.get('project'), id)
  await button(dialog, '下一页').click()
  await text(dialog, '51').waitFor()
  assert.ok(await button(dialog, '下一页').isDisabled())
  await text(dialog, '无历史镜像 ID').first().waitFor()
  assert.deepEqual(mutations, [])
  assert.deepEqual(errors, [])
} finally {
  await browser.close()
}
