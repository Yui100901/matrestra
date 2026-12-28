import { Alert, Button, Checkbox, Input, InputNumber, Select } from 'antd'
import type { ServiceAddress, ServicePolicy } from '../../api/generated'
import type { Context } from '../account/Workspace'
import { PageLink } from '../../patterns/Navigation'
import { useRead } from '../../patterns/useRead'
import { Series } from '../../patterns/Series'
import s from '../../patterns/Fields.module.css'

const newAddress = (source = 'https'): ServiceAddress => ({
  id: '', label: '', source, sourceRevision: 0, target: '', timeoutMs: 3000,
  latencyMs: 0, expectedStatus: ['https', 'http'].includes(source) ? 200 : 0, warnDays: source === 'https' ? 14 : 0,
})
export const createPolicy = (node?: string): ServicePolicy => ({
  id: '', revision: 0, name: '', owner: '', enabled: false, intervalSeconds: 60, failures: 2,
  windowStart: 0, windowEnd: 0, addresses: [node ? { ...newAddress('ssh'), label: '服务器连通性', target: node } : newAddress()],
})

function addressIssue(a: ServiceAddress, addresses: ServiceAddress[]) {
  if (a.latencyMs > a.timeoutMs) return '耗时阈值不能超过超时设置。'
  if (!a.target) return ''
  if (addresses.some(v => v !== a && v.source === a.source && v.target === a.target)) return '该目标已在其他位置登记。'
  if (!a.source.startsWith('http')) return ''
  const url = URL.parse(a.target)
  if (!url || url.protocol !== a.source + ':' || !a.target.startsWith(a.source + '://')) return '请填写完整的 HTTP 或 HTTPS 地址。'
  if (url.username || url.password || /[?#\\]/.test(a.target)) return '地址不能包含账号、密码、查询参数、反斜杠或片段。'
  return ''
}
export const validAddress = (a: ServiceAddress, addresses: ServiceAddress[]) =>
  !!a.label.trim() && !!a.target.trim() && !addressIssue(a, addresses)

function changeTarget(a: ServiceAddress, target: string): ServiceAddress {
  const scheme = a.source.startsWith('http') && target.match(/^(https?):\/\//)?.[1]
  if (scheme && scheme !== a.source) {
    return { ...a, id: '', sourceRevision: 0, source: scheme, target, warnDays: scheme === 'https' ? 14 : 0 }
  }
  return { ...a, id: '', sourceRevision: 0, target }
}

function SSHLocation({ client, account, value, set, index }: Pick<Context, 'client' | 'account'> & {
  value: ServiceAddress; set: (next: ServiceAddress) => void; index: number
}) {
  const canRead = account.scoped.includes('nodes.read') && account.scoped.includes('ssh.read')
  const nodes = useRead(client, 'nodeList', canRead)
  const caps = useRead(client, 'capabilities', canRead)
  const allowed = new Set(caps.data?.objects.filter(v => v.module === 'ssh' && v.actions.includes('ssh.probe')).map(v => v.id))
  const options = (nodes.data ?? []).filter(v => v.kind === 'server' && allowed.has(v.id))
    .map(v => ({ label: v.name + ' · ' + v.id.slice(-6), value: v.id }))
  const selected = options.find(o => o.value === value.target)
  return <div className={s.stack}>
    <div className={s.field}>SSH 服务器
      <Select aria-label={'地址' + index + '目标'} options={options} showSearch={{ optionFilterProp: 'label' }}
        value={selected?.value} placeholder="选择已授权的服务器" loading={canRead && !(nodes.data && caps.data)}
        onChange={id => set(changeTarget(value, id))} />
    </div>
    <div className={s.muted}>只检测 SSH 连接。服务器换钥或接入信息变更后，请重新选择并保存。</div>
    {(nodes.error || caps.error) && <Alert type="error" title={nodes.error || caps.error} />}
    {!selected && (!canRead || !!nodes.data && !!caps.data) && <div className={s.actions}>
      <span>需要节点读取、SSH 读取和 SSH 连通探测权限。</span>
      <PageLink to="servers" label="查看 SSH 接入" />
    </div>}
    {selected && value.id && <div><Button size="small" onClick={() => set(changeTarget(value, value.target))}>重新绑定当前接入</Button></div>}
  </div>
}
const local = (t: number) => t ? new Date(t - new Date(t).getTimezoneOffset() * 60000).toISOString().slice(0, 16) : ''
const number = (label: string, value: number, min: number, max: number, set: (n: number) => void) =>
  <label className={s.field}>{label}<InputNumber aria-label={label} value={value} precision={0} min={min} max={max} onChange={n => set(n ?? min)} /></label>

export function Policy({ value: p, change, sources, canProbe, restored, client, account }: Pick<Context, 'client' | 'account'> & {
  value: ServicePolicy; change: (p: ServicePolicy) => void; sources: string[]; canProbe: boolean; restored: boolean
}) {
  return <>
    <div className={s.fields}>
      <label className={s.field}>服务名称<Input aria-label="服务名称" maxLength={80} value={p.name} onChange={e => change({ ...p, name: e.target.value })} /></label>
      <label className={s.field}>负责人<Input aria-label="负责人" maxLength={80} value={p.owner} onChange={e => change({ ...p, owner: e.target.value })} /></label>
      {number('探测周期（秒）', p.intervalSeconds, 10, 86400, intervalSeconds => change({ ...p, intervalSeconds }))}
      {number('连续异常次数', p.failures, 1, 100, failures => change({ ...p, failures }))}
    </div>
    <Checkbox disabled={!canProbe && !p.enabled} checked={p.enabled} onChange={e => change({ ...p, enabled: e.target.checked })}>按当前成员权限定时探测</Checkbox>
    {!p.enabled && <div className={s.muted}>手动策略保存时不访问目标。在服务详情中选择「立即探测」执行一次。</div>}
    <strong>监控位置</strong>
    <div className={s.muted}>每个位置独立探测和告警。粘贴完整网址后自动识别协议，耗时阈值填 0 可关闭。修改地址会结束原目标的事件。</div>
    <Series label="地址" items={p.addresses} change={addresses => change({ ...p, addresses })} template={newAddress} limit={8}>
      {(v, set, n) => <>
        <div className={s.fields}>
          <label className={s.field}>位置名称<Input aria-label={'地址' + n + '名称'} value={v.label} maxLength={80} onChange={e => set({ ...v, label: e.target.value })} /></label>
          <label className={s.field}>协议或来源<Select aria-label={'地址' + n + '协议'} value={v.source}
            options={Array.from(new Set([...sources, v.source])).map(value => ({ value, label: value.toUpperCase() + (sources.includes(value) ? '' : '（未启用）') }))}
            onChange={source => set({ ...newAddress(source), label: v.label })} /></label>
        </div>
        {v.source === 'ssh' ? <SSHLocation client={client} account={account} value={v} set={set} index={n} /> :
        <label className={s.field}>{v.source.startsWith('http') ? '探测地址' : '目标固定标识'}
          <Input aria-label={'地址' + n + '目标'} value={v.target} maxLength={1024}
            placeholder={v.source.startsWith('http') ? v.source + '://api.example.com/health' : undefined}
            aria-describedby={restored && (v.id || !v.target.trim()) ? 'target-note-' + n : undefined}
            status={addressIssue(v, p.addresses) ? 'error' : restored && !v.target.trim() ? 'warning' : undefined}
            onChange={e => set(changeTarget(v, e.target.value.trim()))} />
        </label>}
        {!!addressIssue(v, p.addresses) && <span role="alert" className={s.problem}>{addressIssue(v, p.addresses)}</span>}
        {restored && (v.id || !v.target.trim()) && <div id={'target-note-' + n} className={v.target.trim() ? s.muted : s.problem}>
          地址 {n} 的目标{v.target.trim() ? '已按当前权限重新读取。' : '需要重新填写。'}
        </div>}
        <div className={s.fields}>
          {number('超时（毫秒）', v.timeoutMs, 100, 10000, timeoutMs => set({ ...v, timeoutMs }))}
          {number('耗时阈值（毫秒）', v.latencyMs, 0, v.timeoutMs, latencyMs => set({ ...v, latencyMs }))}
          {v.source.startsWith('http') && number('期望状态码', v.expectedStatus, 100, 599, expectedStatus => set({ ...v, expectedStatus }))}
          {v.source === 'https' && number('证书提前预警（天）', v.warnDays, 0, 365, warnDays => set({ ...v, warnDays }))}
        </div>
      </>}
    </Series>
    <strong>维护静默（本地时间）</strong>
    <div className={s.fields}>{(['windowStart', 'windowEnd'] as const).map(key =>
      <label className={s.field} key={key}>{key === 'windowStart' ? '开始' : '结束'}
        <Input type="datetime-local" value={local(p[key])} onChange={e => change({ ...p, [key]: e.target.value ? new Date(e.target.value).getTime() : 0 })} />
      </label>)}</div>
    {!!(p.windowStart || p.windowEnd) && !(p.windowStart > 0 && p.windowEnd > p.windowStart) && <Alert type="warning" title="请填写完整且起止有序的维护窗口。" />}
  </>
}
