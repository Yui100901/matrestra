import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { api, apply, assign, bootstrap, button, choose, enable, field, member, noOverflow, secret, settledDialog, text } from './live.mjs'

const browser = await launch()
try {
  for (const tag of ['notifications', 'complete']) {
    await withHost('dist-' + tag, async (url, code) => {
      const admin = await browser.newPage()
      const page = await browser.newPage({ viewport: { width: 390, height: 844 } })
      const reader = await browser.newPage({ viewport: { width: 320, height: 820 } })
      const errors = []
      for (const p of [page, reader]) {
        p.setDefaultTimeout(12000)
        p.on('pageerror', e => errors.push(e.name))
      }
      await bootstrap(admin, url, code)
      await api(admin, url, 'notifications/smtp', undefined, 404)
      await enable(admin, url, 'vault', 'notifications')
      const actor = await member(admin, page, url, 'mailer', '通道维护')
      const viewer = await member(admin, reader, url, 'reader', '收件人')
      await assign(admin, url, actor.id, '邮件管理', ['notifications.receive', 'notifications.manage', 'vault.manage', 'vault.use'])
      await assign(admin, url, viewer.id, '接收邮件', ['notifications.receive'])
      await reader.goto(url + '/console/notifications')
      await text(reader, '邮件通道尚未就绪，请联系管理员。').waitFor()
      assert.equal(await button(reader, '配置 SMTP').count(), 0)
      await api(reader, url, 'notifications/smtp', undefined, 403)
      const save = async (change, value = '') => {
        const { token } = await api(page, url, 'vault/review', { change, value, proof: { password: actor.password } })
        return api(page, url, 'vault/apply', { change, value, token })
      }
      const value = secret()
      const cred = await save({ action: 'create', purpose: 'integration', name: '出站邮件' }, value)
      // The reserved localhost suffix is never an authorized public SMTP destination.
      await save({ action: 'attach', id: cred.id, revision: cred.revision, kind: 'connection', target: 'smtp.localhost.localdomain.465', memberId: actor.id })
      await page.goto(url + '/console/notifications')
      await button(page, '配置 SMTP').click()
      await field(page, 'SMTP 主机').fill('localhost.localdomain')
      await field(page, 'SMTP 用户名').fill('sender')
      await field(page, '发件邮箱').fill('sender@example.org')
      await choose(page, '发信凭据', cred.id + ' · v1')
      await noOverflow(page)
      await button(page, '复核通道').click()
      await apply(page, actor.password)
      await text(page, '已更新发信通道').waitFor()
      assert.equal((await page.content()).includes(value), false)
      await button(reader, '刷新状态').click()
      await field(reader, '收件邮箱').fill('recipient@example.org')
      await button(reader, '发送验证码').click()
      const review = await settledDialog(reader)
      await field(review, '当前登录密码').fill(viewer.password)
      await button(review, '验证身份').click()
      await button(review, '确认执行').click()
      await text(reader, '验证邮件已排队，请查收或查看投递记录').waitFor()
      await field(reader, '邮箱验证码').waitFor()
      await noOverflow(reader)
      assert.equal((await reader.content()).includes('localhost.localdomain'), false)
      assert.equal(await reader.evaluate(() => JSON.stringify(localStorage) + JSON.stringify(sessionStorage)), '{}{}')
      const receipts = await api(reader, url, 'notifications/deliveries', {})
      assert.equal(receipts.items[0].kind, 'verify')
      assert.equal(JSON.stringify(receipts).includes('@'), false)
      await button(page, '停用发信').click()
      await apply(page, actor.password)
      await text(page, '未启用发信').waitFor()
      await noOverflow(page)
      assert.deepEqual(errors, [])
      console.log(tag, 'SMTP settings, credential binding, restricted profile, verification queue and shutdown passed')
    }, run => run('setup-code'), tag)
  }
} finally { await browser.close() }
