import assert from 'node:assert/strict'
import { launch, withHost } from './runtime.mjs'
import { api, apply, assign, bootstrap, button, choose, enable, field, member, noOverflow, secret, settledDialog, text } from './live.mjs'

async function bindSmtp(page, url, actor, errors) {
  // Opening the vault must keep the channel form in memory without
  // passing any channel fields in the link, referrer or window opener.
  const link = page.getByRole('link', { name: '在新页分配引用', exact: true })
  assert.equal(await link.getAttribute('href'), '/console/vault')
  const [vault] = await Promise.all([page.context().waitForEvent('page'), link.click()])
  vault.setDefaultTimeout(15000)
  vault.on('pageerror', e => errors.push(e.name))
  await button(vault, '新建凭据').click()
  assert.equal(vault.url(), url + '/console/vault')
  assert.equal(await vault.evaluate(() => window.opener === null && !document.referrer), true)
  await field(vault, '凭据名称').fill('出站邮件')
  await choose(vault, '用途', '集成')
  await button(vault, '核对影响').click()
  const value = secret()
  await field(await settledDialog(vault), '新凭据内容').fill(value)
  await apply(vault, actor.password)
  await button(vault.getByRole('group', { name: '出站邮件' }), '分配引用').click()
  await choose(vault, '使用人', actor.displayName + ' · ' + actor.id)
  await choose(vault, '使用方', '连接')
  await text(vault, '按格式填写目标').click()
  await field(vault, 'SMTP 主机名').fill('localhost.localdomain')
  await button(vault, '填入目标标识').click()
  assert.equal(await field(vault, '目标标识').inputValue(), 'smtp.localhost.localdomain.465')
  await button(vault, '核对影响').click()
  await apply(vault, actor.password)
  await text(vault, '分配引用成功 · 出站邮件 · v1').waitFor()
  assert.equal((await vault.content()).includes(value), false)
  await vault.close()
  await page.bringToFront()
  assert.equal(await field(page, 'SMTP 用户名').inputValue(), 'sender')
  assert.equal(await field(page, '发件邮箱').inputValue(), 'sender@example.org')
  const [response] = await Promise.all([
    page.waitForResponse(r => r.url().endsWith('/vault/references')),
    button(page, '刷新凭据引用').click(),
  ])
  assert.equal(response.status(), 200)
  const [ref] = await response.json()
  assert.equal(ref.target, 'smtp.localhost.localdomain.465')
  await choose(page, '发信凭据', ref.credentialId + ' · v1')
  return value
}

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
      await page.goto(url + '/console/notifications')
      await button(page, '配置 SMTP').click()
      await field(page, 'SMTP 主机').fill('localhost.localdomain')
      await field(page, 'SMTP 用户名').fill('sender')
      await field(page, '发件邮箱').fill('sender@example.org')
      // The reserved localhost suffix is never an authorized public SMTP destination.
      await text(page, 'smtp.localhost.localdomain.465').waitFor()
      assert.ok(await button(page, '复核通道').isDisabled())
      const value = await bindSmtp(page, url, actor, errors)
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
