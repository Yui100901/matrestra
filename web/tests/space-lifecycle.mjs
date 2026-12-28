import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { api, apply, bootstrap, button, noOverflow, text, verify } from './live.mjs'

const browser = await launch()
try {
  await withHost('dist', async (url, code) => {
    const page = await browser.newPage({ viewport: { width: 1440, height: 900 } })
    const other = await browser.newPage({ viewport: { width: 1440, height: 900 } })
    const errors = []
    for (const p of [page, other]) {
      p.setDefaultTimeout(16000)
      p.on('pageerror', error => errors.push(error.name))
    }
    const owner = await bootstrap(page, url, code)
    const east = (await api(page, url, 'me')).space
    const west = await api(page, url, 'spaces', { slug: 'west', name: '西区' })
    const detail = space => url + '/console/spaces?space=' + space.id
    await page.goto(detail(east))
    await page.getByText(/安装时创建的主空间/).waitFor()
    assert.equal(await button(page, '暂停写入').count(), 0)
    await page.goto(detail(west))
    await text(page, '正常运行').waitFor()
    await noOverflow(page)
    await api(other, url, 'login', { ...owner, space: west.slug })
    await button(page, '暂停写入').click()
    const preview = await verify(page, owner.password)
    await text(preview, '西区 · west').waitFor()
    await button(preview, '取消').click()
    await preview.waitFor({ state: 'hidden' })
    assert.equal((await api(page, url, 'spaces/lifecycle', { id: west.id })).state, 'active')
    const transition = async (action, expected) => {
      await button(page, action).click()
      await apply(page, owner.password)
      await text(page, expected).waitFor()
      assert.equal((await api(page, url, 'me')).space.id, east.id)
      await noOverflow(page)
    }
    await transition('暂停写入', '已停写，排空中')
    const blockedName = () => api(page, url, 'spaces/rename', { id: west.id, previous: west.name, name: '不能修改' }, 409)
    assert.equal((await blockedName()).code, 'space_stopped')
    await other.goto(url + '/console/home')
    await text(other, '西区 正在排空').waitFor()
    assert.equal((await api(other, url, 'me')).spaceState, 'draining')
    await transition('恢复写入', '正常运行')
    await transition('暂停写入', '已停写，排空中')
    await transition('归档空间', '已归档')
    assert.equal((await blockedName()).code, 'space_stopped')
    await other.reload()
    await text(other, '西区 已归档').waitFor()
    await page.reload()
    await text(page, '已归档').waitFor()
    assert.equal(await button(page, '重命名').count(), 0)
    await transition('恢复写入', '正常运行')
    await button(page, '重命名').waitFor()
    assert.equal((await api(other, url, 'me')).spaceState, 'active')
    assert.deepEqual(errors, [])
    console.log('Space lifecycle, cancelled proof, independent logins and cross-space recovery passed')
  }, run => run('setup-code'))
} finally {
  await browser.close()
}
