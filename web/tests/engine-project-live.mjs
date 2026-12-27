import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { launch, withHost } from './runtime.mjs'
import { api, button, enable, field, noOverflow } from './live.mjs'

const browser = await launch()
try {
  await withHost(process.env.MATRESTRA_WEB_DIST || 'dist-complete', async (url, _, runtime) => {
    const page = await browser.newPage({ viewport: { width: 1366, height: 900 } })
    page.setDefaultTimeout(10000)
    const errors = []
    page.on('pageerror', e => errors.push(e.message))
    const click = name => button(page, name).click()
    const login = readFileSync(join(runtime.root, 'db', 'initial-root-password.txt'), 'utf8').trim()
    await api(page, url, 'login', { space: 'default', handle: 'root', password: login })
    await enable(page, url, 'catalog', 'nodes', 'vault', 'ssh', 'projects', 'engine', 'delivery')
    const project = await api(page, url, 'projects/apply', { change: { action: 'create', name: '构建与子流验证' } })
    const base = url + '/console/projects?project=' + project.id + '&tab=delivery&panel=chains'
    await page.goto(base)
    const skip = button(page, '跳过并进入工作台')
    const create = page.getByRole('button', { name: /新建执行链$/ })
    await skip.or(create).first().waitFor()
    if (await skip.isVisible()) {
      await skip.click()
      await page.goto(base)
    }
    await create.click()
    const recipe = name => page.getByRole('group', { name: '执行链预设' }).getByText(name, { exact: true }).click()
    await recipe('构建并部署')
    await page.getByRole('button', { name: /新建构建配置$/ }).click()
    const editor = page.getByRole('dialog', { name: '配置构建节点' })
    await button(editor, '填入静态站点示例').click()
    assert.match(await field(editor, '构建脚本').inputValue(), /dist/)
    assert.equal(await field(editor, '产物路径 1').inputValue(), 'dist')
    assert.equal(await button(editor, '保存并绑定').isDisabled(), true)
    await button(editor, '取消').click()
    await click('放弃并离开')
    await recipe('普通执行链')
    await field(page, '执行链名称').fill('原始链')
    await click('创建并编辑执行链')
    await click('节点 delay')
    await click('复制节点')
    await button(page, '节点 delay_copy1').waitFor()
    await click('撤销')
    await button(page, '节点 delay_copy1').waitFor({ state: 'detached' })
    await click('节点 delay')
    await page.getByRole('button', { name: /提取子流$/ }).click()
    await field(page, '新草稿名称').fill('等待子流')
    await click('保存独立草稿')
    await page.getByText(/已在当前项目新建「等待子流」草稿/).waitFor()
    await click('另存为预设')
    await field(page, '新草稿名称').fill('等待预设')
    await click('保存独立草稿')
    await page.getByText(/已在当前项目新建「等待预设」草稿/).waitFor()
    await page.setViewportSize({ width: 320, height: 860 })
    await noOverflow(page)
    await click('发布预检')
    await click('确认发布')
    await click('手动启动')
    await click('确认启动')
    await page.getByText('运行结果 · 成功', { exact: true }).waitFor()
    await click('关闭面板')
    await click('返回项目执行链')
    await page.getByText('等待子流', { exact: true }).waitFor()
    await page.getByText('等待预设', { exact: true }).waitFor()
    await noOverflow(page)
    assert.deepEqual(errors, [])
    console.log('Project chain build editor, copy/undo, extract, preset and run passed')
  }, undefined, 'complete')
} finally {
  await browser.close()
}
