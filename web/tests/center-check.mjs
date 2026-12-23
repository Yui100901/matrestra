import assert from 'node:assert/strict'
import { join } from 'node:path'
import { createHash } from 'node:crypto'
import { readFileSync, readdirSync } from 'node:fs'
import { DatabaseSync } from 'node:sqlite'
import { api, button, field, noOverflow, text, verify } from './live.mjs'
import { licenseCommand } from './commerce.mjs'
import { withZoom } from './runtime.mjs'

// Record the programs actually exercised. The web digest covers the entry
// document and all emitted assets, with stable names relative to dist.
export function buildRecord({ tag, runtime }) {
  const sum = path => createHash('sha256').update(readFileSync(path)).digest('hex')
  const base = 'dist-' + tag
  const paths = ['index.html', ...readdirSync(join(base, 'assets')).map(name => 'assets/' + name)]
  const files = paths.sort().map(path => sum(join(base, path)) + '  ' + path + '\n').join('')
  const web = createHash('sha256').update(files).digest('hex')
  console.log(tag, 'sha256', sum(runtime.bin), sum(join(runtime.root, 'license-client')), web)
}

export const licenseLink = (url, productId, id) => url + '/console/licenses?product=' + productId + '&license=' + id

// The client cannot write this store. The management API, the browser, and
// these independent, read-only SQL queries must agree at each checkpoint.
export function records(root, read) {
  const db = new DatabaseSync(join(root, 'db', 'matrestra.sqlite'), { readOnly: true })
  try { return read(db) } finally { db.close() }
}

function database(db, info, holders, action, target, outcome) {
  const { license: v, asOf } = info
  const stored = db.prepare('SELECT * FROM license_registry WHERE id=?').get(v.id)
  assert.equal(stored.revision, v.revision)
  assert.equal(stored.expires_at, v.expiresAt)
  assert.equal(stored.duration_seconds, v.terms.durationSeconds)
  const bindings = db.prepare('SELECT * FROM license_bindings WHERE license_id=? AND ended_at=0').all(v.id)
  const seats = db.prepare('SELECT * FROM license_leases WHERE license_id=? AND refreshed_at<=? AND expires_at>?')
    .all(v.id, asOf, asOf)
  assert.deepEqual(seats.map(r => r.installation_id).sort(), holders.map(x => x.id).sort())
  assert.equal(seats.length, info.occupied)
  assert.equal(bindings.length, info.bindings.length)
  for (const b of info.bindings) {
    const active = bindings.find(r => r.id === b.id)
    assert.equal(active?.installation_id, b.installationId)
    const session = db.prepare('SELECT generation FROM device_sessions WHERE device_id=? AND ended_at IS NULL AND idle_until>?')
      .get(active.device_id, asOf)
    assert.equal(!!session, b.online)
    const seat = seats.find(r => r.binding_id === b.id)
    assert.equal(b.seatUntil, seat?.expires_at || 0)
    if (!seat) continue
    assert.equal(seat.session_generation, session.generation)
    assert.equal(seat.binding_generation, b.generation)
    assert.equal(seat.started_at, b.seatSince)
    assert.equal(seat.refreshed_at, b.lastHeartbeat)
    const lease = holders.find(x => x.id === b.installationId).lease
    assert.equal(lease.bindingId, b.id)
    assert.equal(lease.startedAt, b.seatSince)
    assert.equal(lease.refreshedAt, b.lastHeartbeat)
    assert.equal(lease.seatUntil, b.seatUntil)
  }
  const activity = db.prepare('SELECT seq,subject,target,action,outcome,at FROM audit_records WHERE action=? AND target=? AND outcome=? ORDER BY seq DESC LIMIT 1')
    .get(action, target, outcome)
  assert.ok(activity, 'missing audit record ' + action)
  return { activity, latest: db.prepare('SELECT max(seq) AS n FROM audit_records').get().n }
}

export function observer({ tag, url, runtime, fixture, key, editor, auditor }) {
  const detail = licenseLink(url, fixture.productId, key.id)
  let previous = records(runtime.root, db => db.prepare('SELECT coalesce(max(seq), 0) AS n FROM audit_records').get().n)
  return async (label, holders, action, target = key.id, outcome = 'ok') => {
    const info = await fixture.detail(key.id)
    const { license: v } = info
    const { activity, latest } = records(runtime.root, db => database(db, info, holders, action, target, outcome))
    // A previous success for this same installation cannot satisfy this step.
    const { seq, ...audit } = activity
    assert.ok(seq > previous, label + ' missing new audit record for ' + action)
    previous = latest
    const recent = await api(auditor, url, 'iam/audit')
    assert.ok(recent.some(r => Object.keys(audit).every(k => audit[k] === r[k])), 'missing projected audit')
    assert.ok(!JSON.stringify([info, recent]).includes(key.key), 'license key in projection')
    await editor.goto(detail)
    const total = v.terms.seatLimit || '不限'
    await text(editor, holders.length + ' / ' + total + ' 席').waitFor()
    await text(editor, info.bindings.filter(b => b.online).length + ' 台').waitFor()
    for (const b of info.bindings) {
      const row = editor.getByRole('article', { name: '安装 ' + b.installationId })
      await text(row, b.online ? '已连接' : '未连接').waitFor()
      await text(row, b.seatUntil ? '占位中' : '未占位').waitFor()
    }
    if (v.state === 'expired') await text(editor, '已到期').waitFor()
    if (v.state === 'revoked') await text(editor, '已吊销').waitFor()
    if (v.state === 'active') await text(editor, '有效').first().waitFor()
    await noOverflow(editor)
    await auditor.goto(url + '/console/audit')
    await field(auditor, '查找记录').fill(target)
    const row = auditor.getByRole('article', { name: action, exact: true })
      .filter({ has: text(auditor, '主体 ' + audit.subject) })
      .filter({ has: text(auditor, '目标 ' + audit.target) })
      .filter({ has: auditor.locator('time[datetime="' + new Date(audit.at).toISOString() + '"]') })
    await text(row, outcome === 'ok' ? '成功' : '拒绝').first().waitFor()
    await noOverflow(auditor)
    console.log(tag, label, 'browser, audit, SQLite and terminal agree, seats', holders.length)
    return info
  }
}

// Log in from a brand-new profile at the bookmarked license, then exercise
// a real revision conflict and an exact replay of the committed renewal.
export async function renewAtZoom({ tag, url, key, fixture, hidden, user }) {
  const zoom = tag === 'license' ? 1.25 : 1.5
  await withZoom(zoom, async page => {
    const errors = []
    page.on('pageerror', err => errors.push(err.name))
    page.setDefaultTimeout(25000)
    await page.setViewportSize({ width: Math.round(320 * zoom), height: Math.round(850 * zoom) })
    const link = licenseLink(url, fixture.productId, key.id)
    await page.goto(link)
    await page.getByRole('heading', { name: '登录', exact: true }).waitFor()
    await field(page, '空间标识').fill('east')
    await field(page, '账号').fill('renewal')
    await field(page, '密码').fill(user.password)
    await button(page, '登录空间').click()
    await button(page, '续期').waitFor()
    assert.equal(page.url(), link)
    assert.equal(await page.evaluate(() => devicePixelRatio), zoom)
    assert.ok(Math.abs(await page.evaluate(() => innerWidth) - 320) < 1)
    await text(page, '已到期').waitFor()
    await noOverflow(page)
    for (const label of ['缩期', '吊销许可', '封禁许可', '调整上限', '换机']) {
      assert.equal(await button(page, label).count(), 0)
    }
    assert.ok(!(await page.locator('body').innerText()).includes(hidden.name))
    const before = (await fixture.detail(key.id)).license
    await api(page, url, 'licenses/search', { productId: hidden.id, limit: 10 }, 403)
    await api(page, url, 'licenses/detail', { productId: hidden.id, id: key.id }, 403)
    await api(page, url, 'licenses/preview', licenseCommand(before, 'shorten', { seconds: 1 }), 403)
    await api(page, url, 'licenses/apply', { change: licenseCommand(before, 'revoke'), token: '' }, 403)
    await api(page, url, 'iam/audit', undefined, 403)
    await button(page, '续期').click()
    const amount = field(page, '时长')
    await amount.fill('2')
    await fixture.save('licenses', licenseCommand(before, 'limits', { limits: { bindingLimit: 4, seatLimit: 2 } }))
    await button(page, '预览变更').click()
    await page.getByText(/标识已占用或内容已被修改/).waitFor()
    await button(page, '核对最新修订').click()
    await button(page, '使用最新修订').click()
    assert.equal(await amount.inputValue(), '2')
    await button(page, '预览变更').click()
    const confirmation = await verify(page, user.password)
    await text(confirmation, '原截止时间').waitFor()
    await text(confirmation, '预计截止时间').waitFor()
    await noOverflow(page)
    const sent = page.waitForRequest(r => r.url().endsWith('/api/v1/licenses/apply'))
    await button(confirmation, '确认执行').click()
    const change = (await sent).postDataJSON().change
    await confirmation.waitFor({ state: 'hidden' })
    await text(page, '0 / 2 席').waitFor()
    assert.equal(change.seconds, 7200)
    const after = (await fixture.detail(key.id)).license
    assert.equal(after.revision, before.revision + 2)
    assert.equal(after.expiresAt, after.changedAt + 7200000)
    const again = await api(page, url, 'licenses/apply', { change, token: '' })
    assert.ok(again.repeated && again.revision === after.revision)
    assert.deepEqual((await fixture.detail(key.id)).license, after)
    await page.goto(url + '/console/licenses?product=' + hidden.id)
    await text(page, '没有访问权限').waitFor()
    assert.deepEqual(errors, [])
    console.log(tag, 'fresh login, scoped renewal, preserved draft, replay and denial at 320 CSS px with page zoom', zoom)
  })
}
