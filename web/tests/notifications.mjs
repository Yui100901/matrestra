import assert from 'node:assert/strict'
import { readFileSync, unlinkSync } from 'node:fs'
import { join } from 'node:path'
import { launch, withHost } from './runtime.mjs'
import { acknowledge, api, apply, assign, bootstrap, button, choose, enable, field, member, noOverflow, secret, settledDialog, text } from './live.mjs'
import { authenticatorCode } from './totp.mjs'
import { checkInbox } from './notifications-inbox.mjs'
import { checkWorkflowInbox } from './notifications-workflows.mjs'
import { checkExternalJobs } from './external-jobs.mjs'

async function localDraft(page, url) {
  const unexpected = []
  const monitor = request => {
    const path = new URL(request.url()).pathname
    if (path.startsWith('/api/v1/') && (request.method() !== 'GET' && !path.endsWith('/deliveries') ||
      /\/(authenticator|vault|confirmations)\b/.test(path))) unexpected.push(path)
  }
  const initial = await api(page, url, 'notifications/smtp')
  page.on('request', monitor)
  await page.goto(url + '/console/notifications?view=channel')
  await button(page, '配置 SMTP').click()
  await field(page, 'SMTP 主机').fill('draft.example.org')
  await field(page, 'SMTP 用户名').fill('draft')
  await field(page, '发件邮箱').fill('draft@example.org')
  await button(page, '暂存并返回列表').click()
  await text(page, '有一份暂存草稿').waitFor()
  assert.equal(await page.locator('[role=dialog], input[type=password], input[autocomplete=one-time-code]').count(), 0)
  await button(page, '核对并继续编辑').click()
  await text(page, '已恢复通道草稿，请重新选择发信凭据。当前通道未变更。').waitFor()
  assert.equal(await field(page, 'SMTP 用户名').inputValue(), 'draft')
  assert.equal(await field(page, '发件邮箱').inputValue(), 'draft@example.org')
  assert.ok(await button(page, '复核通道').isDisabled())
  await noOverflow(page)
  await button(page, '取消配置').click()
  assert.deepEqual(await api(page, url, 'notifications/smtp'), initial)
  assert.deepEqual((await api(page, url, 'notifications/deliveries', { all: true })).items, [])
  page.off('request', monitor)
  assert.deepEqual(unexpected, [])
}

async function drafts(browser) {
  await withHost('dist-notifications', async (url, _, runtime) => {
    const admin = await browser.newPage()
    const editor = await browser.newPage({ viewport: { width: 320, height: 830 } })
    const file = join(runtime.root, 'db', 'initial-root-password.txt')
    const password = readFileSync(file, 'utf8').trim()
    unlinkSync(file)
    await api(admin, url, 'login', { space: 'default', handle: 'root', password })
    await api(admin, url, 'me/password/skip', {})
    await enable(admin, url, 'vault', 'notifications')
    const author = await member(admin, editor, url, 'mailer', '配置人', 'default')
    await assign(admin, url, author.id, '管理通道', ['notifications.manage', 'notifications.receive', 'vault.use'])
    for (const [page, login] of [[admin, password], [editor, author.password]]) {
      assert.equal((await api(page, url, 'me')).member.installationRoot, page === admin)
      assert.equal((await api(page, url, 'me/authenticator')).enabled, false)
      await localDraft(page, url)
      const { secret } = await api(page, url, 'me/authenticator/begin', { password: login })
      await api(page, url, 'me/authenticator/enable', { code: authenticatorCode(secret) })
      assert.equal((await api(page, url, 'me/authenticator')).enabled, true)
      await localDraft(page, url)
      await page.close()
    }
    console.log('Local SMTP drafts passed for members and installation root with and without MFA')
  }, undefined, 'notifications')
}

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
  const value = secret()
  await field(await settledDialog(vault), '新凭据内容').fill(value)
  await button(vault, '保存凭据').click()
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
  await drafts(browser)
  await checkInbox(browser)
  await checkWorkflowInbox(browser)
  await checkExternalJobs(browser)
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
      await reader.goto(url + '/console/notifications?view=channel')
      const views = reader.getByRole('navigation', { name: '通知与告警页内导航' })
      assert.equal(await views.getByRole('link', { name: '发信通道' }).count(), 0)
      await views.getByRole('link', { name: '我的邮箱' }).waitFor()
      assert.deepEqual(await views.locator('[aria-current="page"]').allTextContents(), ['我的邮箱'])
      await text(reader, '邮件通道尚未就绪，请联系管理员。').waitFor()
      assert.equal(await button(reader, '配置 SMTP').count(), 0)
      await api(reader, url, 'notifications/smtp', undefined, 403)
      await page.goto(url + '/console/notifications?view=channel')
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
      const plan = await settledDialog(page)
      await text(plan, 'sender@example.org').waitFor()
      await button(plan, '取消').click()
      await plan.waitFor({ state: 'hidden' })
      assert.equal((await api(page, url, 'notifications/smtp')).enabled, false)
      await button(page, '复核通道').click()
      await apply(page, actor.password)
      await text(page, '已更新发信通道').waitFor()
      assert.equal((await page.content()).includes(value), false)
      await button(reader, '刷新状态').click()
      await field(reader, '收件邮箱').fill('recipient@example.org')
      await button(reader, '发送验证码').click()
      const review = await settledDialog(reader)
      await text(review, 'recipient@example.org').waitFor()
      assert.equal(await review.locator('input').count(), 0)
      // Only TestNotificationConsole uses the delivery path, with a local mailbox.
      await button(review, '取消').click()
      await review.waitFor({ state: 'hidden' })
      await noOverflow(reader)
      assert.equal((await reader.content()).includes('localhost.localdomain'), false)
      assert.equal(await reader.evaluate(() => JSON.stringify(localStorage) + JSON.stringify(sessionStorage)), '{}{}')
      const receipts = await api(reader, url, 'notifications/deliveries', {})
      assert.deepEqual(receipts.items, [])
      await button(page, '停用发信').click()
      await button(await settledDialog(page), '取消').click()
      await page.getByRole('dialog').waitFor({ state: 'hidden' })
      assert.ok((await api(page, url, 'notifications/smtp')).enabled)
      await button(page, '停用发信').click()
      await acknowledge(page, '/smtp/review')
      await text(page, '未启用发信').waitFor()
      await noOverflow(page)
      assert.deepEqual(errors, [])
      console.log(tag, 'SMTP settings, credential binding, restricted profile, cancelled delivery and shutdown passed')
    }, run => run('setup-code'), tag)
  }
} finally { await browser.close() }
