// Run by TestContainerImageConsole with an isolated account and engine.
import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { launch } from './runtime.mjs'
import { api, button, noOverflow, settledDialog } from './live.mjs'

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
  assert.deepEqual(problems, [])
} finally {
  await browser.close()
}
