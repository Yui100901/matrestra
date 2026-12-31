// Run by TestContainerImageConsole with an isolated account and engine.
import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { launch } from './runtime.mjs'
import { api, button, field, noOverflow, settledDialog } from './live.mjs'

const { TEST_CONTAINER_URL: url, TEST_CONTAINER_LOGIN: password, TEST_IMAGE_FILE: file } = process.env
assert.ok(url && new URL(url).hostname === '127.0.0.1' && password && file)
const browser = await launch()
try {
  const page = await browser.newPage({ viewport: { width: 320, height: 760 } })
  page.setDefaultTimeout(12000)
  const problems = []
  page.on('pageerror', err => problems.push(err.message))
  page.on('response', r => {
    if (r.status() >= 400 && r.url().includes('/containers')) console.error(new URL(r.url()).pathname, r.status())
  })
  await api(page, url, 'login', { space: 'east', handle: 'integrator', password })
  const projects = await api(page, url, 'projects/search', { keyword: '', offset: 0, limit: 100 })
  const project = projects.items.find(v => v.name === 'container project')
  const path = url + '/console/images?project=' + project.id
  await page.goto(path)
  await page.getByRole('heading', { name: '镜像管理' }).waitFor()
  const row = page.getByRole('group', { name: '服务器镜像清单' }).getByRole('button').first()
  await row.click().catch(async e => {
    console.error((await page.locator('body').innerText()).slice(-550), problems)
    throw e
  })
  await button(page, '添加标签').waitFor()
  const location = new URL(page.url()).searchParams
  const digest = location.get('image')
  assert.match(digest, /^sha256:[0-9a-f]{64}$/)
  await page.goto(url + '/console/home')
  const remote = []
  const observe = request => {
    if (request.url().includes('/containers/')) remote.push(new URL(request.url()).pathname)
  }
  page.on('request', observe)
  await button(page, '全局搜索').click()
  const dialog = page.getByRole('dialog', { name: '全局搜索' })
  await field(dialog, '搜索类型').selectOption('image')
  const query = field(dialog, '查找资源和功能')
  await query.fill('stable')
  const result = dialog.getByRole('option').filter({ hasText: digest })
  await result.getByText('registry.example/project/app:stable', { exact: true }).waitFor()
  assert.deepEqual(remote, [])
  page.off('request', observe)
  await query.press('Enter')
  await button(page, '添加标签').waitFor()
  const arrived = new URL(page.url()).searchParams
  for (const key of ['project', 'target', 'image']) assert.equal(arrived.get(key), location.get(key))
  assert.ok(await button(page, '删除镜像').isDisabled())
  await noOverflow(page)
  await page.getByRole('button', { name: /返回镜像清单/ }).click()
  await page.getByRole('button', { name: /导入镜像归档/ }).click()
  const d = await settledDialog(page)
  await d.locator('input[type=file]').setInputFiles(file)
  await noOverflow(page)
  const [response] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith('/containers/archive/upload')), button(d, '上传并预览').click(),
  ])
  assert.equal(response.status(), 200)
  const pageData = await api(page, url, 'containers', { projectId: project.id, offset: 0, id: '' })
  const pkg = pageData.items.find(item => item.kind === 'export')
  assert.ok(pkg)
  assert.equal(pkg.state, 'success')
  assert.equal(pkg.packageId, pkg.id)
  await button(d, '确认导入镜像').click()
  await d.getByText('已完成', { exact: true }).waitFor()
  await noOverflow(page)
  await button(d, '关闭').last().click()
  await page.goto(path + '&view=records&operation=' + pkg.id)
  const [download] = await Promise.all([
    page.waitForEvent('download'), page.getByRole('button', { name: /下载镜像归档/ }).click(),
  ])
  assert.equal(await download.failure(), null)
  assert.deepEqual(await readFile(await download.path()), await readFile(file))
  // An old tag may have moved off page one. A bookmark only seeds the
  // local filter. It never initiates a resolve, pull or write operation.
  const resolved = []
  await page.route('**/containers/resolve', route => {
    resolved.push(route.request().postDataJSON().tag)
    return route.abort()
  })
  await page.route('**/containers/registry/config', route => route.fulfill({ json: {
    target: { projectId: project.id, revision: 0, targetId: '' }, host: 'fixture.example',
    repository: 'team/app', policyRevision: 4, version: 0, readOnly: true,
  } }))
  await page.route('**/containers/registry/tags', route => route.fulfill({ json: { tags: ['ordinary'], next: '' } }))
  await page.goto(path + '&view=project-registry&tag=v2')
  await page.getByText('当前页没有匹配的标签。').waitFor()
  assert.equal(await field(page, '查找仓库标签').inputValue(), 'v2')
  await noOverflow(page)
  for (const bad of ['&view=project-registry&tag=v1&tag=v2', '&tag=v2', '&view=project-registry&tag=bad%20tag']) {
    await page.goto(path + bad)
    await page.getByText('镜像来源或记录不可用，请重新选择。').waitFor()
    assert.equal(await field(page, '查找仓库标签').count(), 0)
  }
  assert.deepEqual(resolved, [])
  assert.deepEqual(problems, [])
} finally {
  await browser.close()
}
