import { useEffect } from 'react'
import { Alert, Button } from 'antd'
import type { SSHDetail, SSHServerSample } from '../../api/generated'
import CollectionStatus from '../inventory/CollectionStatus'
import s from '../../patterns/Fields.module.css'
import css from './ServerInfo.module.css'

const errors: Record<string, string> = {
  timeout: '采集超时，请检查网络或挂载点是否可用。',
  interrupted: '采集已中断，请先核对连接和授权。',
  authentication_failed: '未能登录。请核对登录用户和凭据版本。',
  unreachable: '未能到达服务器，请重新测试连通性。',
  session_denied: '无法创建只读会话，请检查 SSH 会话权限。',
  exec_failed: '只读程序未能执行，请检查登录 shell 和执行权限。',
  unsupported: '目前仅支持 Linux。',
  invalid: '没有可识别的系统读数，请检查系统工具和 /proc 访问权限。',
  too_large: '返回的数据超过 256 KiB，未保存这次结果。',
}
const missing: Record<string, string> = {
  system: '未读到 /etc/os-release 中的系统名称', kernel: '未取得内核版本', arch: '未取得处理器架构',
  uptime: '未读到 /proc/uptime', model: '/proc/cpuinfo 未提供型号', cpus: '未取得逻辑核数',
  utilization: '未取得两次有效的 CPU 计数差', load: '未读到有效的系统负载',
  memory: '未读到 MemTotal', available: 'MemAvailable 缺失或超出总量',
  disks: '部分或全部挂载点不可读、数据无效或超过 1024 项',
}
export function bytes(value?: number | null) {
  if (value == null) return '未知'
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB', 'EiB']
  let i = 0
  while (value >= 1024 && i < units.length - 1) { value /= 1024; i++ }
  return Number(value.toFixed(2)) + ' ' + units[i]
}
function uptime(seconds?: number | null) {
  if (seconds == null) return '未知'
  if (seconds < 60) return seconds + ' 秒'
  return Math.floor(seconds / 86400) + ' 天 ' + Math.floor(seconds % 86400 / 3600) + ' 小时 ' + Math.floor(seconds % 3600 / 60) + ' 分钟'
}

function Readings({ data: v }: { data: SSHServerSample }) {
  const used = v.memoryBytes != null && v.availableBytes != null ? v.memoryBytes - v.availableBytes : undefined
  return <>
    {!!v.unavailable.length && <Alert showIcon type="warning" title="部分读数缺失，已保留可用数据"
      description={v.unavailable.map(k => missing[k] ?? '读数不可用').join('。')} />}
    <dl className={css.metrics}>
      <div><dt>操作系统</dt><dd>{v.system ?? 'Linux'}</dd><dd>内核 {v.kernel ?? '未知'} · {v.arch ?? '架构未知'}</dd></div>
      <div><dt>运行时长</dt><dd>{uptime(v.uptimeSeconds)}</dd></div>
      <div><dt>CPU 使用率 · 约 1 秒采样差</dt><dd>{v.cpuPercent == null ? '未知' : v.cpuPercent.toFixed(2) + '%'}</dd>
        <dd>{v.cpuModel ?? '型号未知'} · {v.cpus == null ? '核数未知' : v.cpus + ' 个逻辑核'}</dd></div>
      <div><dt>平均负载 · 1 / 5 / 15 分钟</dt><dd>{v.load.map(n => n.toFixed(2)).join(' / ') || '未知'}</dd></div>
      <div><dt>可用内存</dt><dd>{bytes(v.availableBytes)}</dd><dd>已用 {bytes(used)} · 总量 {bytes(v.memoryBytes)}</dd></div>
    </dl>
    {!!v.disks.length && <div>
      <strong>文件系统 · {v.disks.length} 个挂载点</strong>
      {v.disks.map((disk, i) => <div className={s.row} key={i}>
        <code className={s.grow}>{disk.mount}</code>
        <span>总量 {bytes(disk.totalBytes)}</span><span>已用 {bytes(disk.usedBytes)}</span>
        <strong>可用 {bytes(disk.availableBytes)}</strong>
      </div>)}
    </div>}
    <div className={s.muted}>来源为 Linux 的 uname、/etc/os-release、/proc 与 df -Pk。可用空间扣除文件系统预留，采样后 5 分钟标记过期。</div>
  </>
}

export default function ServerInfo({ detail, busy, collecting, collect, reload }: {
  detail: SSHDetail; busy: boolean; collecting: boolean; collect: () => void; reload: () => void
}) {
  const { binding, collection, sample } = detail
  const running = collection?.status === 'running'
  useEffect(() => {
    if (!running || collecting) return
    // Only refresh the local record after joining an in-flight request.
    const timer = window.setTimeout(reload, 2000)
    return () => window.clearTimeout(timer)
  }, [running, collecting, reload])
  const error = collection && errors[collection.status]
  const need = binding.state !== 'trusted' || detail.probeStatus !== 'connected' ?
    '核验主机身份并通过只读连通测试后，即可获取 Linux 服务器信息。' :
    !detail.referenceReady ? '采集需要本人对当前端点和凭据版本的使用授权。' : ''
  return <section className={s.stack} aria-label="服务器信息">
    <div className={s.actions}>
      <strong className={s.grow}>服务器信息</strong>
      {!need && <Button disabled={busy || running} loading={collecting} onClick={collect}>
        {collection ? '刷新服务器信息' : '获取服务器信息'}</Button>}
    </div>
    {need ? <span className={s.muted}>{need}</span> :
      !collection && !collecting && <span className={s.muted}>仅在点击后执行一次 Linux 只读采集，最多等待 12 秒。</span>}
    <div role="status">{collecting && <div>正在采集服务器信息…</div>}
      <CollectionStatus value={collection} /></div>
    {error && <Alert showIcon type="warning" title={error} description={sample ? '以下为上次成功采集的读数。' : undefined} />}
    {sample && <Readings data={sample} />}
  </section>
}
