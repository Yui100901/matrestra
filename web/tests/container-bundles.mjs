// TestImageArchiveBundleDesktop runs the live API with a disposable Docker fixture.
import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import { gunzipSync } from 'node:zlib'
import { launch } from './runtime.mjs'
import { api, button, settledDialog, text } from './live.mjs'

const { TEST_CONTAINER_URL: url, TEST_CONTAINER_LOGIN: password, TEST_IMAGE_FILE: file } = process.env
assert.ok(url && new URL(url).hostname === '127.0.0.1' && password && file)
const browser = await launch()
try {
  const page = await browser.newPage()
  page.setDefaultTimeout(25000)
  const errors = [], writes = []
  page.on('pageerror', err => errors.push(err.message))
  page.on('request', r => { if (r.url().endsWith('/containers/apply')) writes.push(r.postDataJSON().change.id) })
  await api(page, url, 'login', { space: 'east', handle: 'integrator', password })
  const { items } = await api(page, url, 'projects/search', { keyword: '', offset: 0, limit: 100 })
  const { id } = items.find(v => v.name === 'container project')
  const home = url + '/console/images?project=' + id
  await page.goto(home)
  await page.getByRole('button', { name: /导入镜像归档/ }).click()
  const dialog = await settledDialog(page)
  await dialog.locator('input[type=file]').setInputFiles(file)
  const [response] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith('/containers/archive/bundle/upload')), button(dialog, '校验归档清单').click(),
  ])
  assert.equal(response.status(), 200)
  const raw = await readFile(file)
  await dialog.getByText('sha256:' + createHash('sha256').update(raw).digest('hex'), { exact: false }).first().waitFor()
  await dialog.getByText(raw.length.toLocaleString() + ' 字节', { exact: false }).first().waitFor()
  await text(dialog, '与当前服务器架构不符').waitFor()
  const records = await api(page, url, 'containers', { projectId: id, id: '', offset: 0 })
  const packages = records.items.filter(v => v.kind === 'export' && v.packageId)
  assert.equal(packages.length, 2)
  const choices = dialog.getByRole('checkbox', { name: /^导入镜像 / })
  assert.equal(await choices.count(), 3)
  assert.ok(await choices.last().isDisabled())
  await choices.nth(1).uncheck()
  await button(dialog, '预览分发').click()
  await button(dialog, '确认导入镜像').waitFor()
  assert.equal(writes.length, 0)
  await button(dialog, '确认导入镜像').click()
  await text(dialog, '已完成').waitFor()
  assert.equal(writes.length, 1)
  await button(dialog, '关闭').last().click()
  await page.goto(home + '&view=records')
  await page.getByRole('button', { name: /下载合并或独立归档/ }).click()
  const selection = await settledDialog(page)
  await selection.getByText('选择全部镜像包', { exact: false }).click()
  const [combined] = await Promise.all([page.waitForEvent('download'), button(selection, '合并下载 2 项').click()])
  assert.equal(combined.suggestedFilename(), 'images-2.tar.gz')
  const tar = gunzipSync(await readFile(await combined.path()))
  assert.ok(tar.includes('manifest.json'))
  assert.ok(packages.every(v => tar.includes(v.image.slice(7))))
  await selection.getByText('gzip 压缩（.tar.gz）').click()
  const [single] = await Promise.all([page.waitForEvent('download'), button(selection, '单独下载').first().click()])
  assert.ok(single.suggestedFilename().endsWith('.tar'))
  const individual = await readFile(await single.path())
  assert.equal(packages.filter(v => individual.includes(v.image.slice(7))).length, 1)
  assert.equal(writes.length, 1)
  assert.deepEqual(errors, [])
} finally {
  await browser.close()
}
