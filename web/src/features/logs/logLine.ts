import type { LogLine } from '../../api/generated'

export const clock = new Intl.DateTimeFormat('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false })

export function level(v: LogLine) {
  if (v.notice) return 'notice'
  if (/\b(error|fatal|panic|exception|err|failed|critical)\b|错误|失败|异常|\bstatus=5\d\d\b/i.test(v.text)) return 'error'
  if (/\b(warn|warning|timeout|degraded)\b|告警|超时|\bstatus=4\d\d\b/i.test(v.text)) return 'warning'
  return 'normal'
}

export const notices: Record<string, string> = { rotation: '来源已轮转', truncated: '文件已截断', gap: '记录有缺口' }
