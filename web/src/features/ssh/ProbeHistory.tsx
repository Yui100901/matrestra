import { Tag } from 'antd'
import type { SSHProbeRecord } from '../../api/generated'
import s from '../../patterns/Fields.module.css'
import css from './ProbeHistory.module.css'

const timestamp = new Intl.DateTimeFormat('zh-CN', { year:'numeric', month:'2-digit', day:'2-digit',
  hour:'2-digit', minute:'2-digit', second:'2-digit', fractionalSecondDigits:3, hourCycle:'h23' })
const results: Record<string, string> = {
  connected: '连接通过', authentication_failed: '认证失败', changed: '指纹变化', unreachable: '无法连通',
}
function clock(at: number) {
  const date = new Date(at)
  return <time dateTime={date.toISOString()}>{timestamp.format(date)}</time>
}
function percent(value?: number | null) {
  return value == null ? '未知' : value.toFixed(1) + '%'
}
export default function ProbeHistory({ records, metrics, expand }: {
  records: SSHProbeRecord[]; metrics: boolean; expand: boolean
}) {
  if (!records.length) return null
  return <details open={expand}>
    <summary>连接测试记录 · 最近 {records.length} 次</summary>
    <p className={s.muted}>只保留当前接入配置最近 20 次主动测试。历史结果不代表当前在线。
      {metrics && '资源读数来自测试前 5 分钟内最近一次采样，测试本身不会采集。'}
    </p>
    <div className={css.list}>
      <table aria-label="连接测试记录">
        <thead><tr>
          <th scope="col">测试时间</th><th scope="col">测试结果</th>
          {metrics && <><th scope="col">实际采样时间</th><th scope="col">资源使用率</th></>}
        </tr></thead>
        <tbody>{records.map(({ at, status, sampledAt, usage }, index) => <tr key={index}>
          <td>{clock(at)}</td>
          <td><Tag color={status === 'connected' ? 'green' : 'orange'}>{results[status] ?? '需检查接入'}</Tag></td>
          {metrics && <>
            <td>{sampledAt && usage ? clock(sampledAt) : '—'}</td>
            <td>{sampledAt && usage ? <div className={css.usage}>
              <span>CPU {percent(usage.cpu)}</span>
              <span>内存 {percent(usage.memory)}</span>
              <span title="占用率最高的挂载点">磁盘 {percent(usage.disk)}</span>
            </div> : <span className={s.muted}>无可用采样</span>}</td>
          </>}
        </tr>)}</tbody>
      </table>
    </div>
  </details>
}
