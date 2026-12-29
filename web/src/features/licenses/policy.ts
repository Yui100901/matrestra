import type { License, LicenseChange, LicenseCutover, LicenseImpact } from '../../api/generated'

export const states: Record<string, string> = {
  inactive: '未激活', active: '有效', expired: '已到期', revoked: '已吊销', banned: '已封禁', cleaned: '已清理',
}
export const titles: Record<string, string> = {
  issue: '签发许可', renew: '续期', shorten: '缩期', revoke: '吊销许可', restore: '恢复许可',
  recovery_hold: '快照恢复待核对',
  ban: '封禁许可', unban: '解除封禁', archive: '归档', unarchive: '取回归档', cleanup: '清理归档',
  transfer: '换机', unbind: '解绑', limits: '调整上限', activate: '激活绑定', replace: '到期替换',
}
export const warnings: Record<string, string> = {
  issue: '签发会生成可激活的密钥，请先验证身份。成功后仅显示一次密钥。请单独保管，丢失后须吊销并重新签发。',
  renew: '未激活时增加时长。已到期的许可从提交时起算，旧席位不会恢复。',
  shorten: '缩期可能导致立即到期，关联席位也会缩短。',
  revoke: '将使许可与对应绑定失效。恢复许可后须重新激活。',
  restore: '恢复不会延长原有期限，也不会恢复旧绑定。仍符合期限的许可可重新激活。',
  ban: '封禁将解除绑定并停止授权。',
  unban: '解除封禁后仍处于吊销状态。',
  archive: '将移出当前许可清单，结束其余绑定并收回席位。归档后可取回或清理。',
  unarchive: '取回后保留原许可状态，已结束的绑定不会恢复。',
  cleanup: '永久清除许可摘要、提示和权益，保留审计。此操作无法撤销。',
  transfer: '旧绑定立即失效，新安装需使用自己的身份与绑定。',
  unbind: '旧绑定立即失效。该设备不能凭保留的密钥直接重新绑定。',
  limits: '上限为零表示不限。超出新绑定上限时须先逐一解绑。并发降档按连续占位起点和绑定标识保留最早的安装。',
}
export const point = (action: string) => 'licenses.' +
  (({ unbind: 'transfer', restore: 'revoke', unban: 'ban', unarchive: 'archive' } as Record<string, string>)[action] || action)
export const limit = (n: number) => n === 0 ? '不限' : String(n)
export const at = (v?: number) => v ? new Date(v).toLocaleString('zh-CN', { hour12: false }) : '未开始'
export const duration = (seconds: number) => seconds === 0 ? '0 秒' : seconds % 86400 === 0 ?
  seconds / 86400 + ' 天' : seconds % 3600 === 0 ? seconds / 3600 + ' 小时' :
    seconds % 60 === 0 ? seconds / 60 + ' 分钟' : seconds + ' 秒'

export function actions(v: License) {
  if (v.archivedAt) return ['unarchive', 'cleanup']
  if (v.state === 'banned') return ['unban', 'archive']
  if (v.state === 'revoked') return ['restore', 'archive', 'ban']
  return ['renew', ...(v.state !== 'expired' && v.terms.durationSeconds ? ['shorten'] : []),
    'limits', 'revoke', 'ban', ...(v.state === 'expired' ? ['archive'] : [])]
}

// Same upper bound as licenses/domain.Latest. A bad date in an old
// inventory must not throw while the reviewer is reading the warning.
export function cutoverTime(ms: number) {
  return Number.isSafeInteger(ms) && ms > 0 && ms <= 253402300799999 ? new Date(ms).toISOString() : undefined
}

export function cutoverSummary(c: LicenseCutover): [string, string][] {
  const stamp = (ms: number) => cutoverTime(ms) ?? '时间异常，请核对台账'
  return [['匿名台账编号', c.reference], ['旧端停用时间', stamp(c.stoppedAt)],
    ['旧离线授权最晚截止', stamp(c.offlineUntil)], ['旧合同截止时间', stamp(c.expiresAt)],
    ['操作人已核验', '原许可有效，旧端已拒绝登记、兑换、补发、续期和心跳']]
}

// The server sets timestamps at commit. Compare the access outcome and the
// live dependencies without treating a later clock sample as a conflict.
export function snapshot(v: LicenseImpact) {
  return JSON.stringify([v.current, v.next?.state, v.productRevision, v.destinationRevision, v.deviceRevision,
    v.affected, v.occupied, v.displaced, v.overLimit, v.repeated])
}

export function summary(c: LicenseChange, impact: LicenseImpact): [string, string][] {
  const rows: [string, string][] = [['产品标识', c.productId]]
  const { current, next } = impact
  if (impact.productRevision) rows.push(['产品修订', String(impact.productRevision)])
  if (c.terms) {
    const t = c.terms
    if (c.cutover) {
      rows.push(...cutoverSummary(c.cutover), ['预计转入时长', duration(impact.cutoverSeconds ?? 0)],
        ['计时方式', '签发时重算剩余整秒并立即计时，绑定不会延长截止时间'])
    } else rows.push(['每份时长', duration(t.durationSeconds)])
    rows.push(['签发份数', String(c.count)], ['授予权益', t.entitlements.join('、')],
      ['绑定上限', limit(t.bindingLimit)], ['并发上限', limit(t.seatLimit)])
  }
  if (current && next) {
    rows.push(['许可标识', c.id], ['许可修订', current.revision + ' → ' + next.revision],
      ['许可状态', states[current.state] + ' → ' + states[next.state]])
    if (c.seconds) rows.push(['本次调整', titles[c.action] + ' ' + duration(c.seconds)],
      ['总时长', duration(current.terms.durationSeconds) + ' → ' + duration(next.terms.durationSeconds)],
      ['原截止时间', at(current.expiresAt)], ['预计截止时间', at(next.expiresAt)])
    if (c.limits) rows.push(['绑定上限', limit(current.terms.bindingLimit) + ' → ' + limit(c.limits.bindingLimit)],
      ['并发上限', limit(current.terms.seatLimit) + ' → ' + limit(c.limits.seatLimit)])
    if (c.before) rows.push(['归档早于', at(c.before)])
    if (c.bindingId) rows.push(['原绑定', c.bindingId])
    if (c.destination) rows.push(['目标安装', c.destination], ['目标安装修订', String(impact.destinationRevision)],
      ['目标设备修订', String(impact.deviceRevision)])
    rows.push(['影响安装', impact.affected.join('、') || '无'])
    if (['limits', 'shorten', 'ban', 'revoke', 'archive', 'transfer', 'unbind'].includes(c.action)) {
      rows.push(['范围内实际占位', impact.occupied.length + ' 席'], ['占位的安装', impact.occupied.join('、') || '无'],
        ['将释放席位', impact.displaced.length + ' 席'], ['释放席位的安装', impact.displaced.join('、') || '无'])
    }
  }
  return rows
}
