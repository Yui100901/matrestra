import type { Device } from '../api/generated'

export const states: Record<string, string> = {
  new: '未登记', invited: '待设备证明', pending: '待人工准入', active: '已准入',
  revoked: '已撤销', banned: '已封禁', paused: '恢复后暂停',
}

export function connected(v: Device, now: number) {
  return v.state === 'active' && v.online && v.channelReady && !v.detachedAt && v.idleUntil > now
}

export function disconnected(v: Device) {
  // An explicit disconnect ends the current session. Its projection no
  // longer carries a channel or detach timestamp, but keeps the reason.
  return !!v.detachedAt || v.reason === 'offline' || v.reason === 'disconnect'
}

export function afterDenial(v: Device, now: number) {
  if (!v.lastDenial || !v.deniedAt) return '暂无拒绝记录'
  if (!connected(v, now)) return '当前无有效连接'
  if (v.lastSeen <= v.deniedAt) return '尚未看到拒绝后的成功通信'
  return '拒绝后已有成功通信 · 连接已恢复，原请求结果仍以回执为准'
}
