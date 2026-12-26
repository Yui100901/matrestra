import { Alert, Button } from 'antd'
import type { Client } from '../../api/client'
import s from '../../patterns/Fields.module.css'

export type Selection = { client: Client; id: string; revision: number; rights: string[] }
export const time = (v: number) => v ? new Date(v).toLocaleString('zh-CN', { hour12: false }) : '—'
// Preserve sub-second ordering across action, batch and telemetry views.
export const stamp = (at = 0) => at ? time(at) + '.' + String(at % 1000).padStart(3, '0') : '—'
export const kinds: Record<string, string> = {
  sustained: '持续超限', recovery: '告警恢复', expired: '样本过期', fresh: '恢复上报', event: '设备事件',
}
export function ErrorLine({ error, retry }: { error: string; retry: () => void }) {
  return <Alert type="error" showIcon title={error} action={<Button size="small" onClick={retry}>重试</Button>} />
}
export function Pager({ before, next, jump }: { before: number; next: number; jump: (n: number) => void }) {
  if (!next && !before) return null
  return <div className={s.actions}>
    {before > 0 && <Button onClick={() => jump(0)}>返回最新</Button>}
    {next > 0 && <Button onClick={() => jump(next)}>更早记录</Button>}
  </div>
}
