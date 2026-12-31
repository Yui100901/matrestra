import type { License, LicenseChange, LicenseCutover, LicenseEvent, LicenseImpact, LicenseTerms } from '../../api/generated'

export const states: Record<string, string> = {
  inactive: '未激活', active: '有效', expired: '已到期', revoked: '已吊销', banned: '已封禁', cleaned: '已清理',
}
export const titles: Record<string, string> = {
  issue: '签发许可', renew: '续期', shorten: '缩期', revoke: '吊销许可', restore: '恢复许可',
  recovery_hold: '快照恢复待核对',
  archive_batch: '批量归档',
  entitlements: '调整权益',
  reconfirm: '要求重新激活', reactivate: '已重新激活',
  ban: '封禁许可', unban: '解除封禁', archive: '归档', unarchive: '取回归档', cleanup: '清理归档',
  transfer: '换机', unbind: '解绑', limits: '调整上限', activate: '激活绑定', replace: '到期替换',
}
const warnings: Record<string, string> = {
  issue: '签发会生成可激活的密钥，请先验证身份。成功后仅显示一次密钥。请单独保管，丢失后须吊销并重新签发。',
  revoke: '将使许可与对应绑定失效。恢复许可后须重新激活。',
  restore: '恢复不会延长原有期限，也不会恢复旧绑定。仍符合期限的许可可重新激活。',
  ban: '封禁将解除绑定并停止授权。',
  unban: '解除封禁后仍处于吊销状态。',
  archive: '将移出当前许可清单，结束其余绑定并收回席位。归档后可取回或清理。',
  archive_batch: '只归档下列许可。剩余绑定将结束，取回归档也不会恢复绑定。不会清理许可或自动处理下一批。',
  entitlements: '在线授权将按新权益核对。已发出的本地宽限可能持续至原截止时间。调整不改变期限、绑定和席位。',
  reconfirm: '将释放这份许可的全部席位。下列安装需用原密钥重新激活，离线宽限可能持续至原截止。保留绑定和订阅期限，不影响设备连接与其他许可。',
  unarchive: '取回后保留原许可状态，已结束的绑定不会恢复。',
  cleanup: '永久清除许可摘要、提示和权益，保留审计。此操作无法撤销。',
  transfer: '旧绑定立即失效，新安装需使用自己的身份与绑定。',
  unbind: '旧绑定立即失效。该设备不能凭保留的密钥直接重新绑定。',
  limits: '上限为零表示不限。超出新绑定上限时须先逐一解绑。并发降档按连续占位起点和绑定标识保留最早的安装。',
}
export const day = 86400
export const initialTerm = 30 * day
export const monthRule = '按 UTC+8 的同日同一时间计算。短月取月末，连续按月调整仍沿用原日。不自动扣费。'
export const resetRule = '按固定时长调整后，下次按月将以新的截止日为准。'
const starts = '每份许可生成一个独立 Key。首次激活时开始计时，新增绑定不会重新计时。'

// Before first activation there is no date from which to convert months
// into seconds. An empty term may be funded in either unit.
export function requiredUnit(v?: License) {
  if (v?.state !== 'inactive') return
  if (v.terms.durationMonths) return 'months'
  if (v.terms.durationSeconds) return 'fixed'
}

export function timing(action: string, state?: string) {
  if (action === 'issue') return starts
  if (state === 'inactive') return '仅调整已购时长，首次激活时开始计时。'
  if (action === 'shorten') return '从原截止时间扣减，可能立即到期。关联席位也会缩短。'
  return state === 'expired' ? '已到期，续期从提交时起算，旧席位不会恢复。' : '从原截止时间顺延，保留剩余时长。'
}

export function warning(c: LicenseChange, impact: LicenseImpact) {
  if (c.action === 'limits' && impact.displaced.length) return '将释放 ' + impact.displaced.length +
    ' 个并发席位，保留安装绑定。优先保留连续占位最早的安装，同时占位按绑定标识排序。'
  if (c.action === 'shorten' && impact.next?.state === 'expired') return '本次缩期将使许可立即到期，并释放关联席位。'
  if (c.action === 'shorten' && impact.next?.state === 'inactive' && !requiredUnit(impact.next))
    return '本次缩期将使已购时长归零。须续期后才能激活。'
  if (c.action === 'renew' || c.action === 'shorten') return timing(c.action, impact.current?.state)
  return warnings[c.action] ?? '请核对许可、修订和操作范围。'
}

// Use the same server sample as the state and seat counts. Browser clocks
// must not make a subscription appear to start or expire early.
export function remaining(v: License, asOf: number) {
  if (v.archivedAt || !['inactive', 'active', 'expired'].includes(v.state)) return '不适用'
  if (v.state === 'inactive') return requiredUnit(v) ? '尚未起算' : '需续期后激活'
  if (v.state === 'expired') return '0 秒'
  if (!validTime(v.activatedAt) || !validTime(v.expiresAt) || !validTime(asOf) ||
    v.activatedAt > asOf || v.expiresAt <= asOf) return '待核对'
  const minutes = Math.floor((v.expiresAt - asOf) / 60000)
  if (minutes < 1) return '不足 1 分钟'
  const days = Math.floor(minutes / 1440)
  const hours = Math.floor(minutes / 60) % 24
  return [days && days + ' 天', hours && hours + ' 小时', minutes % 60 && minutes % 60 + ' 分钟'].filter(Boolean).join(' ')
}
export const point = (action: string) => 'licenses.' +
  (({ unbind: 'transfer', restore: 'revoke', unban: 'ban', unarchive: 'archive' } as Record<string, string>)[action] || action)
export const limit = (n: number) => n === 0 ? '不限' : String(n)
export const at = (v?: number) => v ? new Date(v).toLocaleString('zh-CN', { hour12: false, timeZone: 'Asia/Shanghai' }) + ' UTC+8' : '未开始'
export const duration = (seconds: number) => seconds === 0 ? '0 秒' : seconds % day === 0 ?
  seconds / day + ' 天' : seconds % 3600 === 0 ? seconds / 3600 + ' 小时' :
    seconds % 60 === 0 ? seconds / 60 + ' 分钟' : seconds + ' 秒'

export const term = (t: LicenseTerms) => t.durationMonths ? t.durationMonths + ' 个月' : duration(t.durationSeconds)

export function eventDuration(e: LicenseEvent) {
  if (!e.durationMonths) return e.durationSeconds || e.action === 'licenses.shorten' ? duration(e.durationSeconds) : ''
  const months = e.durationMonths + ' 个月'
  if (e.action === 'licenses.renew' || e.action === 'licenses.shorten') return '本次' + titles[e.action.replace('licenses.', '')] + ' ' + months
  if (e.action === 'licenses.activate') return '首次按 ' + months + '起算 · 实际时长 ' + duration(e.durationSeconds)
  return months
}

export function actions(v: License) {
  if (v.archivedAt) return ['unarchive', 'cleanup']
  if (v.state === 'banned') return ['unban', 'archive']
  if (v.state === 'revoked') return ['restore', 'archive', 'ban']
  return ['renew', ...(v.state !== 'expired' && (v.terms.durationSeconds || v.terms.durationMonths) ? ['shorten'] : []),
    'limits', 'entitlements', 'revoke', 'ban', ...(v.state === 'expired' ? ['archive'] : [])]
}

// Same upper bound as licenses/domain.Latest. A bad date in an old
// inventory must not throw while the reviewer is reading the warning.
function validTime(ms: number) {
  return Number.isSafeInteger(ms) && ms > 0 && ms <= 253402300799999
}
export function cutoverTime(ms: number) {
  return validTime(ms) ? new Date(ms).toISOString() : undefined
}

export function cutoverSummary(c: LicenseCutover): [string, string][] {
  const stamp = (ms: number) => cutoverTime(ms) ?? '时间异常，请核对台账'
  return [['匿名台账编号', c.reference], ['旧端停用时间', stamp(c.stoppedAt)],
    ['旧离线授权最晚截止', stamp(c.offlineUntil)], ['旧合同截止时间', stamp(c.expiresAt)],
    ['操作人已核验', '原许可有效，旧端已拒绝登记、兑换、补发、续期和心跳']]
}

// The server sets timestamps at commit. An expired monthly renewal also
// takes its anniversary from that UTC+8 date, even for equal month lengths.
export function snapshot(v: LicenseImpact, change: LicenseChange) {
  const renewalDate = change.action === 'renew' && change.months && v.current?.state === 'expired'
    ? Math.floor((v.asOf + 8 * 3600 * 1000) / (day * 1000)) : undefined
  return JSON.stringify([v.current, v.next?.state, v.next?.terms, v.productRevision, v.destinationRevision, v.deviceRevision,
    v.affected, v.occupied, v.displaced, v.overLimit, v.repeated, renewalDate, v.archiveBatch])
}

export function summary(c: LicenseChange, impact: LicenseImpact): [string, string][] {
  const rows: [string, string][] = [['产品标识', c.productId]]
  const { current, next } = impact
  if (impact.productRevision) rows.push(['产品修订', String(impact.productRevision)])
  if (impact.archiveBatch && c.before) {
    const { entries, more } = impact.archiveBatch
    rows.push(['严格早于', new Date(c.before).toISOString()], ['纳入状态', c.includeRevoked ? '已到期、已吊销' : '仅已到期'],
      ['本批归档', entries.length + ' 份' + (more ? ' · 还有符合条件的许可，需另行预览' : '')])
    entries.forEach((v, i) => rows.push(['许可 ' + (i + 1),
      v.id + ' · 修订 ' + v.revision + ' · ' + states[v.state] + ' · ' +
      (v.state === 'revoked' ? '最后变更 ' : '到期 ') + new Date(v.referenceAt).toISOString() + ' · 结束绑定 ' + v.bindings + ' 个']))
    if (impact.affected.length) rows.push(['影响安装', impact.affected.join('、')])
  }
  if (c.terms) {
    const t = c.terms
    if (c.cutover) {
      rows.push(...cutoverSummary(c.cutover), ['预计转入时长', duration(impact.cutoverSeconds ?? 0)],
        ['计时方式', '签发时重算剩余整秒并立即计时，绑定不会延长截止时间'])
    } else {
      rows.push(['每份时长', term(t)], ['计时方式', starts])
      if (t.durationMonths) rows.push(['按月规则', monthRule])
    }
    rows.push(['签发份数', String(c.count)], ['授予权益', t.entitlements.join('、')],
      ['绑定上限', limit(t.bindingLimit)], ['并发上限', limit(t.seatLimit)])
  }
  if (current && next) {
    rows.push(['许可标识', c.id], ['许可修订', current.revision + ' → ' + next.revision],
      ['许可状态', states[current.state] + ' → ' + states[next.state]])
    if (c.seconds || c.months) {
      rows.push(['本次调整', titles[c.action] + ' ' + (c.months ? c.months + ' 个月' : duration(c.seconds ?? 0))],
        ['总时长', term(current.terms) + ' → ' + term(next.terms)],
        ['原截止时间', at(current.expiresAt)], ['预计截止时间', at(next.expiresAt)])
      if (c.months) rows.push(['按月规则', monthRule])
      else if (next.state === 'active') rows.push(['下次按月调整', resetRule])
    }
    if (c.limits) rows.push(['绑定上限', limit(current.terms.bindingLimit) + ' → ' + limit(c.limits.bindingLimit)],
      ['并发上限', limit(current.terms.seatLimit) + ' → ' + limit(c.limits.seatLimit)])
    if (c.entitlements) {
      const old = current.terms.entitlements
      const selected = next.terms.entitlements
      rows.push(['新增权益', selected.filter(v => !old.includes(v)).join('、') || '无'],
        ['移除权益', old.filter(v => !selected.includes(v)).join('、') || '无'],
        ['调整后权益', selected.join('、')], ['保留占位', impact.occupied.length + ' 席'])
    }
    if (c.before) rows.push(['归档早于', at(c.before)])
    if (c.bindingId) rows.push(['原绑定', c.bindingId])
    if (c.destination) rows.push(['目标安装', c.destination], ['目标安装修订', String(impact.destinationRevision)],
      ['目标设备修订', String(impact.deviceRevision)])
    rows.push(['影响安装', impact.affected.join('、') || '无'])
    if (['limits', 'shorten', 'ban', 'revoke', 'archive', 'transfer', 'unbind', 'reconfirm'].includes(c.action)) {
      rows.push(['范围内实际占位', impact.occupied.length + ' 席'], ['占位的安装', impact.occupied.join('、') || '无'],
        ['将释放席位', impact.displaced.length + ' 席'], ['释放席位的安装', impact.displaced.join('、') || '无'])
    }
  }
  return rows
}
