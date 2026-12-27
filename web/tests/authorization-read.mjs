import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { api, assign, bootstrap, button, enable, field, member, noOverflow, text, whole } from './live.mjs'

// No member directory, role editor or write grant. Each account gets exactly
// one entry in this domain. Exercise both the menu and an old direct URL.
const cases = [
  ['grants', 'iam.grants_read', '搜索授权'],
  ['delegation', 'iam.limits_read', '搜索上限'],
  ['effective', 'iam.effective_read', '查询成员'],
]
const browser = await launch()
try {
  await withHost('dist', async (url, code) => {
    const admin = await browser.newPage()
    await bootstrap(admin, url, code)
    await enable(admin, url, 'notes')
    const other = await member(admin, await browser.newPage(), url, 'private-user', '其他成员的姓名')
    await assign(admin, url, other.id, '其他成员的角色', ['notes.logs'])
    for (const [path, point, label] of cases) {
      const page = await browser.newPage({ viewport: { width: 1440, height: 900 } })
      page.setDefaultTimeout(20000)
      const user = await member(admin, page, url, 'reader-' + path, '同名成员')
      const binding = await assign(admin, url, user.id, '只读-' + path, [point])
      if (path === 'delegation') await api(admin, url, 'iam/delegation', { memberId: user.id, permission: 'notes.logs', scope: whole })
      const unexpected = []
      page.on('pageerror', error => unexpected.push(error.name))
      page.on('request', req => {
        const resource = new URL(req.url()).pathname.split('/api/v1/iam/')[1]
        if (resource && resource !== 'authorization/view' &&
            !(path === 'effective' && resource === 'effective-permissions/preview')) unexpected.push(resource)
      })
      const destination = url + '/console/' + path
      const loaded = field(page, label)
      const denied = text(page, '没有访问权限')
      const assertReadOnly = async () => {
        await loaded.waitFor()
        const body = await page.locator('body').innerText()
        for (const value of [other.id, '其他成员的姓名', '其他成员的角色', 'private-user']) assert.ok(!body.includes(value))
        assert.equal(await page.getByRole('button', { name: /^(撤回|撤回上限|分配委派上限|分配角色)$/ }).count(), 0)
        if (path === 'effective') {
          await button(page, '试算权限').click()
          await field(page, '筛选有效权限').waitFor()
          await text(page, point).waitFor()
        } else {
          const row = page.locator('[data-list-row]').filter({ hasText: path === 'grants' ? '只读-grants' : 'notes.logs' })
          await row.waitFor()
          assert.equal(await page.locator('[data-list-row]').count(), 1)
        }
        await noOverflow(page)
      }
      await page.goto(url + '/console/home')
      const link = page.getByRole('link', { name: '角色与权限', exact: true })
      await link.waitFor()
      assert.equal(new URL(await link.getAttribute('href'), url).href, destination)
      const response = page.waitForResponse(url + '/api/v1/iam/authorization/view')
      await link.click()
      const projected = await (await response).text()
      for (const value of [other.id, '其他成员的姓名', '其他成员的角色', 'private-user']) assert.ok(!projected.includes(value))
      await assertReadOnly()

      await page.setViewportSize({ width: 320, height: 760 })
      for (const [peer] of cases) if (peer !== path) {
        await page.goto(url + '/console/' + peer)
        await denied.waitFor()
      }
      await page.goto(destination + '?member=' + other.id)
      await text(page, '该成员不可用，请重新选择').waitFor()
      if (path === 'effective') assert.ok(await button(page, '试算权限').isDisabled())
      await page.goto(destination)
      await assertReadOnly()
      await page.setViewportSize({ width: 390, height: 844 })
      await page.reload()
      await assertReadOnly()

      await api(admin, url, 'iam/bindings/revoke', { id: binding.id, revision: binding.revision })
      await denied.waitFor()
      assert.equal(await loaded.count(), 0)
      await page.reload()
      await denied.waitFor()
      assert.deepEqual(unexpected, [])
      await page.close()
      console.log(point, 'independent menu, projection, old links and live revocation passed')
    }
  }, run => run('setup-code'), 'lab_full')
} finally {
  await browser.close()
}
