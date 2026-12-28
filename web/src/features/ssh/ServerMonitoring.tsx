import { useEffect, useMemo, useState } from 'react'
import { Alert, Button, Input, InputNumber, Modal, Progress, Select, Switch, Tag } from 'antd'
import type { NodeGroup, Server, SSHMetrics, SSHMetricsSettings, SSHHistoryPoint, SSHMountQuery } from '../../api/generated'
import { type Client, reason } from '../../api/client'
import { useNavigation, PageLink } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { Panel } from '../../ui'
import { bytes } from './ServerInfo'
import Inspections from './Inspections'
import GroupInspections from './GroupInspections'
import MaintenanceWindows from './MaintenanceWindows'
import MonitorPolicy from './MonitorPolicy'
import IncidentSnapshots from './IncidentSnapshots'
import DirectoryOwnership, { CapacityChange, type Sources } from './DirectoryOwnership'
import MountAttribution from './MountAttribution'
import s from '../../patterns/Fields.module.css'
import css from './ServerMonitoring.module.css'

type Props = Sources & { client: Client; servers: Server[]; groups?: NodeGroup[]; initial: string[] }
type Metric = 'cpu' | 'memory' | 'disk'
type Snapshot = { id: string; data?: SSHMetrics; error?: string }
const keys: Metric[] = ['cpu', 'memory', 'disk']
type Trend = Metric | 'rx' | 'tx'
const labels = { cpu: 'CPU', memory: '内存', disk: '最高磁盘占用', rx: '接收速率', tx: '发送速率' }
const mountStates: Record<string, string> = {
  normal: '正常', pending: '连续超限', open: '告警中', recovering: '连续低于恢复值', unknown: '未判定',
}
const ended: Record<string, string> = {
  mount_changed: '挂载身份变化，原告警结束', unmounted: '原挂载点已移除，告警结束',
  identity_unknown: '旧记录缺少挂载标识，告警结束',
}
const when = (ms?: number) => ms ? new Date(ms).toLocaleString() : '尚无记录'
const percent = (n?: number | null) => n == null ? '未知' : n.toFixed(1) + '%'
const status: Record<string, string> = { maintenance: '维护期间采样', ready: '采样有效', partial: '部分读数缺失', running: '正在采集', timeout: '采集超时',
  interrupted: '采集已中断', unsupported: '不支持当前系统', authentication_failed: '认证失败', unreachable: '无法连接' }

function Chart({ points, metric, settings, mount }: { points: SSHHistoryPoint[]; metric: Trend; settings: SSHMetricsSettings; mount?: string }) {
  const [index, set] = useState<number>()
  const first = points.at(0)?.at ?? 0
  const last = points.at(-1)?.at ?? 0
  const network = metric === 'rx' || metric === 'tx'
  const label = metric === 'disk' && mount ? '挂载点占用' : labels[metric]
  const threshold = !network && settings.enabled ? settings[metric] : undefined
  const selectedIndex = Math.min(index ?? points.length - 1, points.length - 1)
  const selected = points[selectedIndex]
  const format = (n?: number | null) => n == null ? '未知' : network ? bytes(n) + '/s' : percent(n)
  const graph = useMemo(() => {
    const values = points.map(p => metric === 'rx' || metric === 'tx' ? p[metric] : p.usage?.[metric])
    const valid = values.filter((v): v is number => v != null)
    const max = network ? Math.max(1, ...valid) : 100
    const x = (p: SSHHistoryPoint) => first === last ? 150 : 4 + 292 * (p.at - first) / (last - first)
    const y = (n: number) => 103 - n * 100 / max
    const split = (i: number) => values[i - 1] == null || values[i] == null ||
      points[i]!.at - points[i - 1]!.at > settings.intervalSeconds * 2000 ||
      metric === 'disk' && !!mount && !points[i]!.continuous
    let path = ''
    const dots = []
    for (const [i, point] of points.entries()) {
      const value = values[i]
      if (value == null) continue
      path += (split(i) ? 'M' : 'L') + x(point).toFixed(2) + ',' + y(value).toFixed(2) + ' '
      if (points.length <= 288 || split(i) && split(i + 1)) {
        dots.push(<circle key={i} cx={x(point)} cy={y(value)} r={1.3}
          fill={threshold && value > threshold.high ? 'var(--danger)' : 'var(--accent)'} />)
      }
    }
    return { path, dots, values, x, y, valid }
  }, [first, last, metric, mount, network, points, settings.intervalSeconds, threshold])
  const value = graph.values[selectedIndex]
  return <div className={css.chart}>
    <div className={s.actions}><strong className={s.grow}>{label}</strong><strong>{format(value)}</strong></div>
    <svg aria-label={metric === 'disk' && mount ? '挂载点使用率历史' : label + (network ? '历史' : '使用率历史')} role="img" viewBox="0 0 300 106"
      tabIndex={points.length ? 0 : -1} onKeyDown={e => {
        if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
          e.preventDefault()
          set(Math.min(points.length - 1, Math.max(0, selectedIndex + (e.key === 'ArrowLeft' ? -1 : 1))))
        }
      }} onBlur={() => set(undefined)}
      onPointerMove={e => {
        const box = e.currentTarget.getBoundingClientRect()
        const px = (e.clientX - box.left) / box.width * 300
        let nearest = 0, best = Infinity
        points.forEach((p, i) => { const delta = Math.abs(graph.x(p) - px); if (delta < best) { nearest = i; best = delta } })
        set(nearest)
      }} onPointerLeave={() => set(undefined)}>
      {[0, 25, 50, 75, 100].map(n => <path key={n} d={'M0,' + (103 - n) + 'h300'} stroke="var(--line)" />)}
      {threshold && <path d={'M0,' + graph.y(threshold.high) + 'h300'} stroke="var(--danger)" strokeDasharray="5 4" />}
      <path d={graph.path} fill="none" stroke="var(--accent)" strokeWidth="2" />
      {graph.dots}
      {selected && value != null && <circle cx={graph.x(selected)} cy={graph.y(value)} r={3}
        fill={threshold && value > threshold.high ? 'var(--danger)' : 'var(--accent)'} />}
    </svg>
    <div className={s.muted}>{selected ? when(selected.at) + ' · ' + (status[selected.status] ?? '采集失败') : '等待第一次采集'}</div>
    <div className={s.muted}>{graph.valid.length ? graph.valid.length + ' 个有效样本 · ' +
      format(Math.min(...graph.valid)) + ' 至 ' + format(Math.max(...graph.valid)) : '时段内暂无有效读数'}</div>
    {metric === 'disk' && selected?.mount && <div className={s.code}>{selected.mount}</div>}
    {metric === 'disk' && selected?.disk && <div>已用 {bytes(selected.disk.usedBytes)} · 可用 {bytes(selected.disk.availableBytes)}</div>}
    {threshold && <small>{metric === 'disk' && '各挂载点独立判定 · '}高于 {threshold.high}% 告警 · 低于 {threshold.low}% 恢复</small>}
  </div>
}

function Editor({ client, data, name, close, refresh }: { client: Client; data: SSHMetrics; name: string; close: () => void; refresh: () => void }) {
  const [v, edit] = useState(data.settings)
  const { busy, run, error } = useAction()
  const invalid = (v.enabled && !data.canCollect) || keys.some(k => v[k].high <= v[k].low || v[k].low < 1 || v[k].high > 99)
  const numberField = (label: string, value: number, min: number, max: number, save: (n: number) => void) =>
    <label className={s.field}>{label}<InputNumber aria-label={label} precision={0} value={value} min={min} max={max}
      onChange={n => save(n ?? min)} /></label>
  return <Modal open title={'监控设置 · ' + name} okText="保存设置" cancelText="取消" onCancel={close}
    confirmLoading={busy} okButtonProps={{ disabled: invalid }} onOk={() => void run(async () => {
      await client.call('sshMetricsSettings', v)
      refresh()
      close()
    })}>
    <div className={s.stack} inert={busy}>
      {error && <Alert type="error" title={error} />}
      <div className={s.actions}>定时采集与告警<Switch aria-label="定时采集与告警" checked={v.enabled} onChange={enabled => edit({ ...v, enabled })} /></div>
      <div className={s.fields}>
        {numberField('采样间隔（秒）', v.intervalSeconds, 30, 86400, intervalSeconds => edit({ ...v, intervalSeconds }))}
        {numberField('连续超限次数', v.consecutive, 1, 10, consecutive => edit({ ...v, consecutive }))}
      </div>
      {keys.map(k => <div className={s.fields} key={k}>
        {numberField((k === 'disk' ? '挂载点' : labels[k]) + '告警值（%）', v[k].high, 2, 99, high => edit({ ...v, [k]: { ...v[k], high } }))}
        {numberField((k === 'disk' ? '挂载点' : labels[k]) + '恢复值（%）', v[k].low, 1, 98, low => edit({ ...v, [k]: { ...v[k], low } }))}
      </div>)}
      <div className={s.muted}>每个可识别的可写挂载点分别累计，连续 {v.consecutive} 次超限才告警，连续 {v.consecutive} 次低于恢复值才恢复。</div>
      {invalid && <Alert type="warning" title={v.enabled && !data.canCollect ? '请先核对连接凭据并通过 SSH 连通测试。' : '恢复值必须低于告警值。'} />}
      <div className={s.note}>后台使用当前成员的授权和已核验连接采样。保存后重新累计持续次数，旧规则未恢复的告警将标记为策略结束。</div>
    </div>
  </Modal>
}

function Detail({ client, server, data, refresh, sources }: { sources: Sources; client: Client; server: Server; data: SSHMetrics; refresh: () => void }) {
  const [edit, open] = useState(false)
  const [range, change] = useState(0)
  const [until, setUntil] = useState(0)
  const [at, setAt] = useState('')
  const requestedEnd = new Date(at).getTime() + 59999
  const [mount, selectMount] = useState('')
  const [attribution, inspect] = useState<SSHMountQuery>()
  const [draft, selectNetwork] = useState<{ name: string; revision: number }>()
  const saveInterface = useAction()
  const preferred = data.preferred?.name ?? ''
  const revision = data.preferred?.revision ?? 0
  const network = draft?.name ?? preferred
  const { busy, run, error } = useAction()
  const v = data.settings, last = data.collection, sample = data.sample
  const history = useQuery(client, 'sshHistory', { target: v.target, hours: range, mount, interface: network, until },
    true, String(data.monitor?.revision) + '.' + (until || String(data.points.at(-1)?.at)))
  const detail = history.data
  const series = detail?.points ?? (!until && !range && !mount && !network ? data.points : [])
  const disks = [...new Set([mount, ...detail?.mounts ?? []])].filter(Boolean)
  const interfaces = [...new Set([network, preferred, ...detail?.interfaces ?? []])].filter(Boolean)
  const stale = !!last?.expiresAt && Date.now() >= last.expiresAt
  const inspectButton = (name: string) => {
    if (!data.inspections.canInspect) return null
    const sampledAt = last?.sampledAt
    const available = !stale && !!sampledAt && ['ready', 'partial'].includes(last?.status ?? '')
    return <Button size="small" disabled={!available} title={available ? '核对可见目录的实际占用' : '请先重新采样'}
      onClick={() => sampledAt && inspect({ target: v.target, mount: name, sampledAt })}>占用归因</Button>
  }
  const active = data.events.filter(e => !e.closedAt)
  const alerts = new Map(data.mountAlerts?.map(a => [a.mount, a]))
  return <>
    <Panel title="资源趋势" extra={<div className={s.actions}>
      {data.canManage && <Button onClick={() => open(true)}>监控设置</Button>}
      <Button type="primary" loading={busy || last?.status === 'running'} disabled={!data.canCollect} onClick={() => void run(async () => {
        await client.call('sshCollect', v.target)
        refresh()
      })}>立即采集</Button>
    </div>}>
      <div className={s.stack}>
        {error && <Alert type="error" title={error} />}
        <div className={s.actions}>
          <Tag color={v.enabled && data.nextAt && data.monitor?.enabled !== false ? 'green' : 'default'}>{!v.enabled ? '仅手动采集' :
            data.monitor?.enabled === false ? '空间定时采集已暂停' : !data.nextAt ? '定时采集已暂停' : '每 ' + v.intervalSeconds + ' 秒采集'}</Tag>
          {last && <Tag color={last.status === 'ready' && !stale ? 'green' : 'orange'}>{status[last.status] ?? '采集失败'}</Tag>}
          <span>最近样本 {when(last?.sampledAt)}{stale ? ' · 已过期' : ''}</span>
        </div>
        {(!data.canCollect || v.enabled && !data.nextAt) && <Alert type="warning" title="请核对 SSH 连通测试、成员授权和连接凭据，修复后重新保存监控设置。"
          action={<PageLink to="servers" params={{ server: server.id, tab: 'ssh' }} label="检查连接" />} />}
        <div className={s.actions}>
          <Select aria-label="趋势时间范围" value={range} onChange={change} options={[
            { value: 0, label: '最近 288 次' }, { value: 1, label: '最近 1 小时' }, { value: 6, label: '最近 6 小时' }, { value: 24, label: '最近 24 小时' },
          ]} />
          <span className={s.muted}>{!detail && !history.error ? '正在读取历史…' : series.length ?
            series.length + ' 条 · ' + when(series[0]?.at) + ' 至 ' + when(series.at(-1)?.at) : '暂无数据'} · 缺失读数断开显示</span>
        </div>
        {history.error && <Alert type="warning" title={history.error} action={<Button onClick={history.reload}>重读历史</Button>} />}
        <div className={s.actions}>
          <label>截止时间<Input aria-label="趋势截止时间" type="datetime-local" value={at} onChange={e => setAt(e.target.value)} /></label>
          <Button disabled={!Number.isFinite(requestedEnd) || requestedEnd < 1 || requestedEnd - 59999 > Date.now()}
            onClick={() => setUntil(Math.min(requestedEnd, Date.now()))}>查看该时段</Button>
          {!!until && <Button onClick={() => { setAt(''); setUntil(0) }}>回到最新采样</Button>}
          <span className={s.muted}>{data.monitor?.retentionDays ? '保留 ' + data.monitor.retentionDays + ' 天 · 每 24 小时最多 3200 条' : '保留最近 3200 条'}</span>
        </div>
        {detail?.limitReached && <Alert type="info" title="本次已显示 3200 条，可调整截止时间查看更早的采样。" />}
        {detail?.partial && <span className={s.muted}>部分网卡或挂载点读数缺失，历史中每次最多保留 64 个网卡和 64 个挂载点。</span>}
        <div className={s.fields}>
          <div className={s.field}>磁盘挂载点
            <Select aria-label="磁盘挂载点" value={mount} onChange={selectMount} showSearch={{ optionFilterProp: 'label' }}
              options={[{ value: '', label: '每次占用最高的挂载点' }, ...disks.map(value => ({ value, label: value }))]} />
          </div>
          {!!interfaces.length && <div className={s.field}>网络接口
            <Select aria-label="网络接口" value={network} disabled={saveInterface.busy}
              onChange={name => { selectNetwork(name === preferred ? undefined : { name, revision }); saveInterface.clear() }}
              options={[{ value: '', label: '自动选择' + (detail?.interface && !network ? ' · ' + detail.interface : '') },
                ...interfaces.map(value => ({ value, label: value }))]} />
            {data.canManage && !until && draft && network !== preferred && <Button size="small" loading={saveInterface.busy}
              disabled={draft.revision !== revision || !!network && !detail?.rxBytes}
              onClick={() => void saveInterface.run(async () => {
                await client.call('sshMetricInterface', { target: v.target, name: network, revision: draft.revision })
                refresh()
              })}>{network ? '设为首选网卡' : '恢复自动选择'}</Button>}
            {preferred && <span className={s.muted}>首选网卡 · {preferred}</span>}
            {draft && draft.revision !== revision && network !== preferred && <span className={s.problem}>首选网卡已更改，请重新选择。</span>}
            {saveInterface.error && <span className={s.problem}>{saveInterface.error}</span>}
          </div>}
        </div>
        {detail?.swapTotal != null && detail.swapFree != null && <span className={s.muted}>
          交换空间 · 已用 {bytes(detail.swapTotal - detail.swapFree)} / 总量 {bytes(detail.swapTotal)}
        </span>}
        <div className={s.fields}>{keys.map(metric => <Chart key={metric} metric={metric} points={series} settings={v} mount={mount} />)}</div>
        {!!detail?.interface && <>
          <span className={s.muted}>{detail.interface} · {detail.rxBytes != null && detail.txBytes != null ?
            '累计接收 ' + detail.rxBytes + ' B · 累计发送 ' + detail.txBytes + ' B' : '最近采样缺少此网卡读数'}</span>
          <div className={s.fields}>
            <Chart metric="rx" points={series} settings={v} />
            <Chart metric="tx" points={series} settings={v} />
          </div>
        </>}
      </div>
    </Panel>
    <Panel title={'异常事件 · ' + active.length + ' 项未恢复'}>
      {!data.events.length && <div className={s.muted}>{v.enabled ? '尚无超限事件。' : '开启定时采集后将按阈值记录事件。'}</div>}
      {data.events.map(e => <div key={e.id} className={s.row}>
        <div className={s.grow}>
          <strong>{e.metric === 'disk' ? '挂载点' : labels[e.metric as Metric] ?? e.metric} {e.mount}</strong> · 规则修订 {e.revision}
          <div>{when(e.openedAt)} · {percent(e.triggered)}，连续 {e.consecutive} 次高于 {e.limit.high}%</div>
          {e.closedAt && <div>{when(e.closedAt)} · {e.recovered == null ? ended[e.endReason ?? ''] ?? '策略已结束' : '恢复至 ' + percent(e.recovered) + '，低于 ' + e.limit.low + '%'}</div>}
        </div>
        <Tag color={!e.closedAt ? 'red' : e.recovered == null ? 'default' : 'green'}>{!e.closedAt ? '告警中' : e.recovered == null ? '已结束' : '已恢复'}</Tag>
        {!e.closedAt && e.metric === 'disk' && e.mount && sample?.disks.some(d => d.mount === e.mount) && inspectButton(e.mount)}
      </div>)}
    </Panel>
    <IncidentSnapshots key={v.target.revision} client={client} data={data} refresh={refresh} />
    <Panel title={'挂载容量 · ' + (sample?.disks.length ?? 0) + ' 个挂载点'}>
      {v.enabled && <div className={s.muted}>每个挂载点独立告警和恢复。采集不完整、维护期间、样本过期或无法识别可写挂载点时暂停判定。</div>}
      {!sample?.disks.length && <span className={s.muted}>尚未读到挂载点。</span>}
      {sample?.disks.map((d, i) => {
        const ratio = d.totalBytes ? 100 * d.usedBytes / d.totalBytes : undefined
        const a = stale ? undefined : alerts.get(d.mount)
        return <div key={i} className={s.row}>
          <div className={s.grow}>
            <strong>{d.mount}</strong> · 可用 {bytes(d.availableBytes)}
            {v.enabled && <Tag color={a?.status === 'open' ? 'red' : a?.status === 'normal' ? 'green' : a?.count ? 'orange' : 'default'}>
              {mountStates[a?.status ?? 'unknown'] ?? '未判定'}{a?.count ? ' ' + a.count + '/' + v.consecutive : ''}
            </Tag>}
            <div className={s.muted}>已用 {bytes(d.usedBytes)} · 总量 {bytes(d.totalBytes)}</div>
            <CapacityChange data={data} disk={d} points={mount === d.mount ? detail?.points : undefined} />
            <Progress percent={Math.round((ratio ?? 0) * 10) / 10} format={() => percent(ratio)}
              status={v.enabled && ratio != null && ratio > v.disk.high ? 'exception' : 'normal'} />
          </div>
          {inspectButton(d.mount)}
        </div>
      })}
      <DirectoryOwnership client={client} data={data} sources={sources} />
    </Panel>
    {attribution && data.inspections.canInspect && <MountAttribution query={attribution} client={client} server={server.name}
      sources={sources} close={() => inspect(undefined)} />}
    {edit && <Editor client={client} data={data} name={server.name} close={() => open(false)} refresh={refresh} />}
  </>
}

export default function ServerMonitoring(props: Props) {
  const { params } = useNavigation()
  if (params.get('view') === 'monitor-policy' && !params.has('server')) return <MonitorPolicy client={props.client} />
  if (params.get('view') === 'maintenance' && !params.has('server')) {
    return <MaintenanceWindows client={props.client} servers={props.servers} groups={props.groups ?? []} />
  }
  return <Metrics {...props} />
}

function Metrics({ client, servers, initial, groups = [], ...sources }: Props) {
  const { params, replaceQuery } = useNavigation()
  const compare = params.get('view') === 'compare'
  const group = compare && !initial.length ? groups.find(v => v.id === params.get('group')) : undefined
  const requested = group ? group.members.map(m => m.id) : initial
  const selected = [...new Set(requested)].filter(id => servers.some(v => v.id === id))
  const key = JSON.stringify(selected)
  const [version, update] = useState(0)
  const [stored, set] = useState<{ client: Client; key: string; rows: Snapshot[] }>()
  const rows = stored?.client === client && stored.key === key ? stored.rows : undefined
  const [reference, select] = useState('')
  const [focus, show] = useState('')
  const refresh = () => update(n => n + 1)
  useEffect(() => {
    let live = true, timer: number | undefined
    const ids = JSON.parse(key) as string[]
    async function read() {
      const rows: Snapshot[] = []
      for (let start = 0; start < ids.length; start += 3) {
        if (!live || client.signal.aborted) return
        rows.push(...await Promise.all(ids.slice(start, start + 3).map(async id => {
          try { return { id, data: await client.call('sshMetrics', { id }) } }
          catch (err) { return { id, error: reason(err) } }
        })))
      }
      if (!live || client.signal.aborted) return
      set({ client, key, rows })
      if (rows.some(v => v.data?.settings.enabled || v.data?.collection?.status === 'running'))
        timer = window.setTimeout(read, rows.some(v => v.data?.collection?.status === 'running') ? 2500 : 15000)
    }
    if (ids.length && ids.length <= 32) void read()
    return () => { live = false; window.clearTimeout(timer) }
  }, [client, key, version])
  const current = rows?.find(v => v.id === focus) ?? rows?.[0]
  const base = rows?.find(v => v.id === reference)?.data ?? rows?.find(v => v.data)?.data
  const name = (id: string) => servers.find(v => v.id === id)?.name ?? id
  const chosen = servers.find(v => v.id === current?.id)
  return <div className={s.stack}>
    <div className={s.actions}>
      {compare && !!groups.length && <Select aria-label="按组巡检" className={s.grow} allowClear value={group?.id} placeholder="选择服务器分组"
        options={groups.map(v => ({ value: v.id, label: v.name + ' · ' + v.members.length + ' 台', disabled: !v.members.length || v.members.length > 32 }))}
        onChange={id => replaceQuery(p => { p.delete('nodes'); if (id) p.set('group', id); else p.delete('group') })} />}
      {compare && <Select aria-label="比较服务器" className={s.grow} mode="multiple" showSearch={{ optionFilterProp: 'label' }} value={selected}
        placeholder="选择要比较的服务器" maxCount={32} options={servers.map(v => ({ value: v.id, label: v.name + ' · ' + v.id.slice(0, 6) }))}
        onChange={ids => replaceQuery(p => { p.delete('group'); if (ids.length) p.set('nodes', ids.join(',')); else p.delete('nodes') })} />}
      <Button onClick={refresh}>刷新数据</Button>
    </div>
    {requested.length !== selected.length && <Alert type="warning" title="部分目标重复或不可见，请重新选择。" />}
    {selected.length > 32 ? <Alert type="warning" title="每次最多比较 32 台服务器，请减少选择。" /> :
      !!selected.length && !rows && <span>正在读取资源历史…</span>}
    {compare && <Panel title="服务器对比">
      {base && <div className={s.actions}>参考机<Select aria-label="参考机" value={base.settings.target.nodeId} onChange={select}
        options={rows?.filter(v => v.data).map(v => ({ value: v.id, label: name(v.id) }))} /></div>}
      {!selected.length && <div>请先选择服务器。</div>}
      {rows?.map(({ id, data, error }) => {
        const v = data?.sample, ref = base?.sample
        return <div key={id} className={s.row}>
          <div className={s.grow}>
            <strong>{name(id)}</strong> · {when(data?.collection?.sampledAt)}
            {error ? <div className={s.problem}>{error}</div> : v ? <>
              <div className={v.system !== ref?.system || v.kernel !== ref?.kernel || v.arch !== ref?.arch ? s.problem : undefined}>
                {v.system} · {v.kernel} · {v.arch}
              </div>
              <div className={v.cpus !== ref?.cpus || v.memoryBytes !== ref?.memoryBytes ? s.problem : undefined}>
                {v.cpus ?? '未知'} 核 · {bytes(v.memoryBytes)} 内存 · {v.disks.length} 个挂载点
              </div>
              <div>{keys.map(k => labels[k] + ' ' + percent(data?.points.at(-1)?.usage?.[k])).join(' · ')}</div>
            </> : <span> 尚未采集</span>}
          </div>
          <Button onClick={() => show(id)} disabled={current?.id === id}>查看趋势</Button>
        </div>
      })}
    </Panel>}
    {group && !!rows?.length && requested.length === selected.length && rows.every(v => v.data) &&
      <GroupInspections key={group.id + group.revision + key} group={group} client={client} refresh={refresh}
        rows={rows.map(v => ({ id: v.id, name: name(v.id), data: v.data! }))} />}
    {!!rows?.length && requested.length === selected.length && rows.every(v => v.data) &&
      <Inspections client={client} key={key} refresh={refresh} referenceId={base?.settings.target.nodeId}
        rows={rows.map(v => ({ id: v.id, name: name(v.id), data: v.data! }))} />}
    {current?.error && <Alert type="warning" title="无法读取服务器监控" description={current.error}
      action={<PageLink to="servers" params={{ server: current.id, tab: 'ssh' }} label="核对 SSH 接入" />} />}
    {chosen && current?.data && <Detail sources={sources} key={chosen.id + '.' + current.data.settings.target.revision} client={client} server={chosen} data={current.data} refresh={refresh} />}
  </div>
}
