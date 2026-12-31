import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { launch, withHost } from './runtime.mjs'
import { api, assign, button, choose, enable, field, member, noOverflow, settledDialog, text, verifyCopy } from './live.mjs'
import { recheckInView } from './module-recheck.mjs'

const current = page => page.locator('main [role=group][aria-current=true]')
const link = (page, name) => page.getByRole('link', { name, exact: true })
const desktop = { viewport: { width: 1440, height: 900 } }
const options = {
  https: ['device_listener', 'MATRESTRA_DEVICE_LISTEN', '查看 HTTPS / WSS 接入', 'listener', '设备监听与证书'],
  wss: ['device_listener', 'MATRESTRA_DEVICE_CERT', '查看 HTTPS / WSS 接入', 'listener', '设备监听与证书'],
  mqtt: ['broker_config', 'MATRESTRA_MQTT_URL', '查看 MQTT 接入', 'mqtt', 'MQTT 接入'],
  actions: ['gateway_mtls', 'MATRESTRA_GATEWAY_CERT', '核对网关证书', 'gateway', '设备网关'],
}

async function ordinaryChecks(admin, viewer, url, target) {
  const person = await member(admin, viewer, url, 'support', '接入值班', 'default')
  await assign(admin, url, person.id, '设备与自检', ['platform.modules', 'identity.read'])
  const details = []
  viewer.on('request', r => {
    const path = new URL(r.url()).pathname
    if (/^\/api\/v1\/(device-tls|mqtt|actions\/gateways)(\/|$)/.test(path)) details.push(path)
  })
  for (const id of ['https', 'mqtt', 'actions']) {
    await viewer.goto(target(id))
    await text(current(viewer), '本人暂无此设置入口，请联系有权人员核对。').waitFor()
    assert.equal(await link(current(viewer), options[id][2]).count(), 0)
    await viewer.goto(url + '/console/devices?setup=' + options[id][3])
    await button(viewer, '刷新状态').waitFor()
    assert.equal(await viewer.getByRole('dialog').count(), 0)
  }
  assert.deepEqual(details, [])
  await assign(admin, url, person.id, '读取连接状态', ['mqtt.read'])
  await viewer.goto(target('mqtt'))
  await link(current(viewer), '查看 MQTT 接入').click()
  const dialog = await settledDialog(viewer, { name: 'MQTT 接入' })
  await dialog.getByText(/仅显示连接状态/).waitFor()
  assert.equal(await button(dialog, '配置消息代理').count(), 0)
  await viewer.goto(url + '/console/devices?setup=mqtt&setup=listener')
  await button(viewer, 'MQTT 接入').waitFor()
  assert.equal(await viewer.getByRole('dialog').count(), 0)
}

// The same diagnostic list can arrive before individual channels are enabled.
// A settings jump must use the normal page's own reader and authorization.
export async function deviceChecks(browser, tag = 'complete') {
  assert.ok(['complete', 'mqtt', 'sensors', 'wss'].includes(tag))
  const listener = tag !== 'mqtt'
  await withHost('dist-' + tag, async (url, _, runtime) => {
    const admin = await browser.newPage(desktop)
    const viewer = await browser.newPage(desktop)
    const errors = []
    for (const page of [admin, viewer]) {
      page.setDefaultTimeout(12000)
      page.on('pageerror', error => errors.push(error.name))
    }
    const password = readFileSync(join(runtime.root, 'db', 'initial-root-password.txt'), 'utf8').trim()
    await api(admin, url, 'login', { space: 'default', handle: 'root', password })
    await api(admin, url, 'me/password/skip', {})
    const base = url + '/console/modules'
    const target = id => base + '?module=' + id + '&check=' + options[id][0]
    const list = await api(admin, url, 'modules')
    const installed = id => list.some(m => m.id === id)
    const ids = Object.keys(options).filter(installed)
    const row = current(admin)
    await admin.goto(base)
    await button(admin, '宿主配置自检').click()
    const overview = admin.getByRole('region', { name: '宿主配置概览' })
    await overview.waitFor()
    assert.equal(await overview.getByText('设备 TLS 监听', { exact: false }).count(),
      Number(installed('https')) + Number(installed('wss')))
    assert.equal(await overview.getByText('MQTT 消息代理', { exact: false }).count(), Number(installed('mqtt')))
    for (const id of Object.keys(options)) {
      const [, variable, label] = options[id]
      await admin.goto(target(id))
      if (!installed(id)) {
        await text(admin, '当前安装包未提供该自检项，请联系部署管理员核对。').waitFor()
        assert.equal(await row.count(), 0)
        continue
      }
      await row.getByText(new RegExp(variable)).waitFor()
      assert.equal(await link(row, label).count(), 0)
      await text(row, '启用相关模块后再进入设备接入核对。').waitFor()
      await field(admin, '查找模块').fill(variable)
      await admin.getByRole('group', { name: id, exact: true }).waitFor()
    }
    await admin.goto(base + '?module=mqtt&check=device_listener')
    await text(admin, '自检链接不明确，请重新选择模块。').waitFor()
    await enable(admin, url, 'catalog', 'nodes', 'identity', ...ids)
    if (tag === 'complete') {
      await admin.goto(url + '/console/devices')
      const settings = button(admin, '接入设置')
      await settings.waitFor()
      assert.equal(await settings.getAttribute('aria-expanded'), 'false')
      assert.equal(await button(admin, 'MQTT 接入').count(), 0)
      await settings.click()
      const controls = admin.getByRole('group', { name: '设备接入设置' })
      await button(controls, 'HTTPS / WSS 接入').waitFor()
      await button(controls, 'MQTT 接入').waitFor()
      await controls.getByRole('button', { name: /设备网关$/ }).waitFor()
      await settings.click()
      await controls.waitFor({ state: 'hidden' })
      await admin.goto(base)
      const mqtt = admin.getByRole('group', { name: 'mqtt', exact: true })
      await text(mqtt, '配置待查 1').waitFor()
      await choose(admin, '筛选模块状态', '配置待查 · 1')
      await mqtt.waitFor()
      assert.deepEqual(await admin.locator('[data-list-row]').evaluateAll(rows => rows.map(r => r.dataset.listRow)), ['mqtt'])
      await button(admin, '清空筛选').click()
      await admin.getByRole('group', { name: 'https', exact: true }).waitFor()
    }
    const writes = []
    const details = []
    admin.on('request', r => {
      const path = new URL(r.url()).pathname
      if (path.startsWith('/api/') && r.method() !== 'GET') writes.push(path)
      if (/^\/api\/v1\/(device-tls|mqtt|actions\/gateways)(\/|$)/.test(path)) details.push(path)
    })
    for (const id of ids) {
      const [, , label, setup, title] = options[id]
      const count = details.length
      await admin.goto(target(id))
      await row.and(admin.locator(':focus')).waitFor()
      await recheckInView(admin, row)
      for (const canary of [runtime.root, '127.0.0.1', 'server.key', 'server.pem'])
        assert.ok(!(await row.innerText()).includes(canary))
      if (id === 'mqtt') {
        await text(row, '无生效配置').waitFor()
        await verifyCopy(admin, '复制处理清单', [
          '接入自检 · MQTT 消息代理',
          '整套安装 · 无生效配置。未配置 MQTT 消息代理、已停用或宿主预置不可用。',
          '进入设备接入 → MQTT 接入，核对当前配置来源和连接状态。试连和切换由安装超级管理员执行。',
          '控制台配置和主动停用优先于启动预置。变更后在此重新检查，自检不会试连。',
        ].join('\n'), row)
      }
      if (setup === 'listener') await text(row, '正在监听').waitFor()
      assert.equal(details.length, count, 'diagnostics read privileged settings')
      await link(row, label).click()
      await admin.waitForURL(url + '/console/devices?setup=' + setup)
      const dialog = await settledDialog(admin, { name: title })
      if (setup === 'listener') await dialog.getByText(/宿主预置 127\.0\.0\.1/).waitFor()
      if (setup === 'mqtt') await button(dialog, '配置消息代理').waitFor()
      if (setup === 'gateway') await button(dialog, '添加网关').waitFor()
      await noOverflow(admin)
      await admin.keyboard.press('Escape')
      await admin.waitForURL(url + '/console/devices')
      await admin.goBack()
      await admin.waitForURL(target(id))
      await row.waitFor()
    }
    assert.deepEqual(writes, [])
    if (tag === 'complete') await ordinaryChecks(admin, viewer, url, target)
    assert.deepEqual(errors, [])
    await admin.close()
    await viewer.close()
    console.log(tag, 'device diagnostics, read-only settings links and return passed')
  }, undefined, tag, { devices: listener })
}

if (import.meta.main) {
  const browser = await launch()
  try { await deviceChecks(browser, process.argv[2]) } finally { await browser.close() }
}
