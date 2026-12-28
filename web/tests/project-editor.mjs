import assert from 'node:assert/strict'
import { api, button, field, noOverflow, settledDialog, text } from './live.mjs'

export async function checkProjectEditor(page, url, project) {
  const target = page.url()
  const read = async () => (await api(page, url, 'projects/detail', { id: project.id })).project
  const edit = async () => {
    await button(page, '编辑项目信息').click()
    return settledDialog(page, { name: '编辑项目信息' })
  }
  const save = async form => {
    await button(form, '保存').click()
    await form.waitFor({ state: 'hidden' })
    await text(page, '暂无可见的资源引用').waitFor()
    assert.equal(page.url(), target)
  }
  await page.setViewportSize({ width: 320, height: 720 })
  const initial = await read()
  const draft = await edit()
  await field(draft, '项目名称').fill('撤销')
  await button(draft, '取消').click()
  await draft.waitFor({ state: 'hidden' })
  assert.equal((await read()).revision, initial.revision)
  const long = '联调说明'.repeat(125)
  const add = await edit()
  await field(add, '项目说明').fill(long)
  await noOverflow(page)
  await save(add)
  const rename = await edit()
  assert.equal(await field(rename, '项目说明').inputValue(), long)
  await field(rename, '项目名称').fill('更名'.repeat(50))
  await noOverflow(page)
  await save(rename)
  const updated = await read()
  assert.equal(updated.name, '更名'.repeat(50))
  assert.equal(updated.description, long)
  const stale = await edit()
  await field(stale, '项目说明').fill('我的未提交说明')
  await api(page, url, 'projects/apply', { change: {
    action: 'edit', projectId: project.id, revision: updated.revision, name: project.name, description: '另一窗口',
  } })
  await button(stale, '保存').click()
  await button(stale, '关闭并刷新').waitFor()
  assert.equal(await field(stale, '项目说明').inputValue(), '我的未提交说明')
  assert.ok(await button(stale, '保存').isDisabled())
  await button(stale, '关闭并刷新').click()
  await text(page, '暂无可见的资源引用').waitFor()
  const clear = await edit()
  assert.equal(await field(clear, '项目说明').inputValue(), '另一窗口')
  await field(clear, '项目说明').fill('')
  await save(clear)
  const current = await read()
  assert.equal(current.name, project.name)
  assert.equal(current.description ?? '', '')
  assert.equal(current.revision, initial.revision + 4)
  await page.setViewportSize({ width: 1440, height: 960 })
}
