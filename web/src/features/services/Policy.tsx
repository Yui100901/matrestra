import { Alert, Checkbox, Input, InputNumber, Select } from 'antd'
import type { ServiceAddress, ServicePolicy } from '../../api/generated'
import { Series } from '../../patterns/Series'
import s from '../../patterns/Fields.module.css'

const newAddress = (source = 'https'): ServiceAddress => ({
  id: '', label: '', source, sourceRevision: 0, target: '', timeoutMs: 3000,
  latencyMs: 0, expectedStatus: ['https', 'http'].includes(source) ? 200 : 0, warnDays: source === 'https' ? 14 : 0,
})
export const createPolicy = (): ServicePolicy => ({
  id: '', revision: 0, name: '', owner: '', enabled: false, intervalSeconds: 60, failures: 2,
  windowStart: 0, windowEnd: 0, addresses: [newAddress()],
})
const local = (t: number) => t ? new Date(t - new Date(t).getTimezoneOffset() * 60000).toISOString().slice(0, 16) : ''
const number = (label: string, value: number, min: number, max: number, set: (n: number) => void) =>
  <label className={s.field}>{label}<InputNumber aria-label={label} value={value} precision={0} min={min} max={max} onChange={n => set(n ?? min)} /></label>

export function Policy({ value: p, change, sources, canProbe, restored }: {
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
    <Alert type="info" showIcon title="地址请填写完整 URL，不含账号、查询参数和片段。修改地址会结束原目标的事件。响应耗时阈值填 0 可关闭。" />
    <Series label="地址" items={p.addresses} change={addresses => change({ ...p, addresses })} template={newAddress} limit={8}>
      {(v, set, n) => <>
        <div className={s.fields}>
          <label className={s.field}>位置名称<Input aria-label={'地址' + n + '名称'} value={v.label} maxLength={80} onChange={e => set({ ...v, label: e.target.value })} /></label>
          <label className={s.field}>协议或来源<Select aria-label={'地址' + n + '协议'} value={v.source}
            options={Array.from(new Set([...sources, v.source])).map(value => ({ value, label: value.toUpperCase() + (sources.includes(value) ? '' : '（未启用）') }))}
            onChange={source => set({ ...newAddress(source), label: v.label })} /></label>
        </div>
        <label className={s.field}>{v.source.startsWith('http') ? '探测地址' : '目标固定标识'}
          <Input aria-label={'地址' + n + '目标'} value={v.target} maxLength={1024}
            aria-describedby={restored && (v.id || !v.target.trim()) ? 'target-note-' + n : undefined}
            status={restored && !v.target.trim() ? 'warning' : undefined}
            onChange={e => set({ ...v, target: e.target.value, id: '', sourceRevision: 0 })} />
        </label>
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
