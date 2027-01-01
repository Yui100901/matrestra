// Runs only against TestNotificationConsole's local host and test mailbox.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { setTimeout as delay } from 'node:timers/promises'
import { launch } from './runtime.mjs'
import { acknowledge, api, button, check, choose, field, noOverflow, settledDialog, text } from './live.mjs'

const { TEST_MAIL_URL: url, TEST_MAIL_LOGIN: password } = process.env
assert.ok(url && new URL(url).hostname === '127.0.0.1' && password)
const browser = await launch()
try {
  const page = await browser.newPage({ viewport: { width: 390, height: 844 } })
  const errors = []
  page.on('pageerror', err => errors.push(err.name))
  page.setDefaultTimeout(15000)
  await api(page, url, 'login', { space: 'east', handle: 'mailer', password })
  await page.goto(url + '/console/notifications?view=email')
  const history = async () => (await api(page, url, 'notifications/deliveries', {})).items
  const unexpected = []
  page.on('request', request => {
    const path = new URL(request.url()).pathname
    if (path.includes('/authenticator') || /"(password|proof)"\s*:/i.test(request.postData() ?? '')) unexpected.push(path)
  })
  async function cancel(label, scope) {
    await button(page, label).click()
    const dialog = await settledDialog(page)
    await text(dialog, scope).waitFor()
    await button(dialog, '取消').click()
    await dialog.waitFor({ state: 'hidden' })
  }
  await field(page, '收件邮箱').fill('operator@example.org')
  await cancel('发送验证码', 'operator@example.org')
  assert.deepEqual(await history(), [])
  await button(page, '发送验证码').click()
  await acknowledge(page, '/email/verify-review')
  await text(page, '验证邮件已排队，请查收或查看投递记录').waitFor()
  await field(page, '邮箱验证码').waitFor()
  await cancel('取消邮箱验证', 'o***@example.org')
  assert.ok((await api(page, url, 'notifications/email')).pendingUntil > 0)
  await field(page, '邮箱验证码').fill(readFileSync(0, 'utf8'))
  await button(page, '验证邮箱').click()
  await text(page, '已验证邮箱，请选择通知偏好').waitFor()
  assert.equal((await api(page, url, 'notifications/email')).minimum, 'normal')
  assert.equal(await field(page, '邮件最低级别').count(), 0)
  const mounts = check(page, '接收服务器挂载容量告警')
  const workflows = check(page, '接收已订阅执行链的自动运行结果')
  if (process.env.TEST_MAIL_BUILD === 'complete') {
    await page.setViewportSize({ width: 320, height: 846 })
    const monitor = check(page, '接收有读取权限的服务告警')
    await monitor.click()
    await field(page, '邮件最低级别').waitFor()
    assert.ok(await monitor.isChecked())
    assert.ok(!await mounts.isChecked())
    await mounts.click()
    await page.getByRole('checkbox', { name: '接收服务器挂载容量告警', checked: true }).waitFor()
    assert.ok(!await workflows.isChecked())
    await workflows.click()
    await text(page, '沿用「运维消息」中的项目和执行链规则。没有订阅就不发信。手动运行不发信。').waitFor()
    await choose(page, '邮件最低级别', '仅故障和失败')
    await page.locator('.ant-select').filter({ hasText: '仅故障和失败' }).waitFor()
    await page.reload()
    await page.locator('.ant-select').filter({ hasText: '仅故障和失败' }).waitFor()
    assert.equal((await api(page, url, 'notifications/email')).minimum, 'failure')
    assert.ok(await mounts.isChecked())
    assert.ok(await workflows.isChecked())
    assert.ok(await monitor.isChecked())
    await noOverflow(page)
  } else {
    assert.equal(await mounts.count(), 0)
    assert.equal(await workflows.count(), 0)
    await text(page, '当前没有可接收的告警来源。请核对已启用模块和本人读取权限。').waitFor()
  }
  await cancel('向本人发送测试邮件', 'o***@example.org')
  assert.equal((await history()).length, 1)
  await button(page, '向本人发送测试邮件').click()
  await acknowledge(page, '/email/verify-review')
  await text(page, '测试邮件已排队，请查看投递记录').waitFor()
  async function result(expected) {
    for (let i = 0; i < 60; i++) {
      const [latest] = await history()
      if (!['queued', 'sending'].includes(latest.state)) {
        assert.equal(latest.state, expected)
        return latest
      }
      await delay(200)
    }
    assert.fail('Timed out waiting for the local SMTP peer')
  }
  const failed = await result('failed')
  assert.equal(failed.attempts, 1)
  const views = page.getByRole('navigation', { name: '通知与告警页内导航' })
  await views.getByRole('link', { name: '投递记录', exact: true }).click()
  await button(page, '刷新投递').click()
  await cancel('重试投递', '仅本人当时验证的邮箱')
  assert.deepEqual((await history())[0], failed)
  await button(page, '重试投递').click()
  const retry = await settledDialog(page)
  await text(retry, failed.id).waitFor()
  await text(retry, '原邮件重新排队').waitFor()
  await acknowledge(page, '/reconcile/review')
  assert.equal((await result('unknown')).id, failed.id)
  await button(page, '刷新投递').click()
  await button(page, '核实已送达').waitFor()
  assert.equal(await button(page, '重试投递').count(), 0)
  await noOverflow(page)
  await cancel('核实放弃', (await history())[0].id)
  assert.equal((await history())[0].state, 'unknown')
  await button(page, '核实已送达').click()
  await acknowledge(page, '/reconcile/review')
  await text(page, '已核实送达').waitFor()
  const entries = await history()
  assert.deepEqual(entries.map(v => [v.kind, v.state, v.attempts]), [['test', 'confirmed', 2], ['verify', 'sent', 1]])
  assert.equal(JSON.stringify(entries).includes('@'), false)
  assert.equal((await page.content()).includes('operator@example.org'), false)
  await views.getByRole('link', { name: '我的邮箱', exact: true }).click()
  await cancel('解除绑定', 'o***@example.org')
  assert.ok((await api(page, url, 'notifications/email')).verified)
  await button(page, '解除绑定').click()
  await acknowledge(page, '/email/verify-review')
  await text(page, '已解除邮箱绑定').waitFor()
  await text(page, '尚未绑定邮箱').waitFor()
  assert.equal((await api(page, url, 'notifications/email')).minimum, 'normal')
  assert.equal(await button(page, '向本人发送测试邮件').count(), 0)
  assert.deepEqual(unexpected, [])
  assert.deepEqual(errors, [])
} finally {
  await browser.close()
}
