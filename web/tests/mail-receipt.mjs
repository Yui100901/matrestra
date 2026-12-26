// Runs only against TestNotificationConsole's local host and test mailbox.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { setTimeout as delay } from 'node:timers/promises'
import { launch } from './runtime.mjs'
import { api, apply, button, field, noOverflow, text } from './live.mjs'

const { TEST_MAIL_URL: url, TEST_MAIL_LOGIN: password } = process.env
assert.ok(url && new URL(url).hostname === '127.0.0.1' && password)
const browser = await launch()
try {
  const page = await browser.newPage({ viewport: { width: 390, height: 844 } })
  const errors = []
  page.on('pageerror', err => errors.push(err.name))
  page.setDefaultTimeout(15000)
  await api(page, url, 'login', { space: 'east', handle: 'mailer', password })
  await page.goto(url + '/console/notifications')
  await field(page, '邮箱验证码').fill(readFileSync(0, 'utf8'))
  await button(page, '验证邮箱').click()
  await text(page, '已验证邮箱，请选择通知偏好').waitFor()
  await button(page, '向本人发送测试邮件').click()
  await text(page, '测试邮件已排队，请查看投递记录').waitFor()
  const history = async () => (await api(page, url, 'notifications/deliveries', {})).items
  for (let i = 0; i < 60; i++) {
    if (!['queued', 'sending'].includes((await history())[0].state)) break
    await delay(200)
  }
  assert.equal((await history())[0].state, 'unknown')
  await button(page, '刷新投递').click()
  await button(page, '核实已送达').waitFor()
  assert.equal(await button(page, '重试投递').count(), 0)
  await noOverflow(page)
  await button(page, '核实已送达').click()
  await apply(page, password)
  await text(page, '已核实送达').waitFor()
  const entries = await history()
  assert.deepEqual(entries.map(v => [v.kind, v.state, v.attempts]), [['test', 'confirmed', 1], ['verify', 'sent', 1]])
  assert.equal(JSON.stringify(entries).includes('@'), false)
  assert.equal((await page.content()).includes('operator@example.org'), false)
  await button(page, '解除绑定').click()
  await button(page, '确认解除').click()
  await text(page, '已解除邮箱绑定').waitFor()
  await text(page, '尚未绑定邮箱').waitFor()
  assert.equal(await button(page, '向本人发送测试邮件').count(), 0)
  assert.deepEqual(errors, [])
} finally {
  await browser.close()
}
