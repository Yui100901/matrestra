import { useEffect, useId, useLayoutEffect, useRef, useState, type CSSProperties } from 'react'
import { Alert, Button, Modal, Select, type GetRef } from 'antd'
import { ReloadOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { ComparisonField, ObservationSource, Reading, ReadingSeries } from '../../api/generated'
import { actionName, fieldName } from '../../patterns/deviceFields'
import CopyableID from '../../patterns/CopyableID'
import { useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { LoadState, Panel, Status } from '../../ui'
import Timeline from '../actions/Timeline'
import { ErrorLine, Pager, stamp, time } from './common'
import Trend, { color } from './Trend'
import s from '../../patterns/Fields.module.css'
import c from './Comparison.module.css'

const reasons: Record<string, string> = {
  missing: '时段内无样本', history: '仅有存档样本', stale: '读数已过期', quality: '质量未达标', invalid: '数值超出计算范围',
  retained: '保留消息', order: '乱序',
}
const quality: Record<string, string> = { good: '良好', uncertain: '不确定', bad: '不良' }
const option = (v: ComparisonField) => ({ value: v.key, label: fieldName(v.key) + ' (' + v.unit + ')' })
type Props = { client: Client; peers: { id: string; name: string }[]; initial?: string; actions: Set<string>; refresh: () => void; block: (v: boolean) => void }

export default function Comparison({ client, peers, initial, actions, refresh, block }: Props) {
  const { workspace } = useNavigation()
  const picker = useRef<GetRef<typeof Select>>(null)
  const [picking, openPicker] = useState(false)
  const [epoch, reset] = useState(0)
  const requested = useRef(false)
  const [collapsed, collapse] = useState(false)
  const [selected, select] = useState(() => workspace.comparison?.ids ??
    (initial && peers.some(p => p.id === initial) ? [initial] : []))
  const [keys, set] = useState<Record<string, string>>(() => workspace.comparison?.keys ?? {})
  const [minutes, period] = useState(() => workspace.comparison?.minutes ?? 15)
  const [visible, display] = useState(!document.hidden)
  useEffect(() => {
    const update = () => display(!document.hidden)
    document.addEventListener('visibilitychange', update)
    return () => document.removeEventListener('visibilitychange', update)
  }, [])
  const ids = selected.filter(id => peers.some(p => p.id === id))
  // Rebuild names, available fields and readings from current authorization.
  // Remember only the selection, never samples or action details.
  useLayoutEffect(() => {
    if (!ids.length) { delete workspace.comparison; return }
    workspace.comparison = { ids, minutes, open: true,
      keys: Object.fromEntries(Object.entries(keys).filter(([id]) => ids.includes(id))) }
  }, [workspace, peers, selected, keys, minutes])
  function changeDevices(next: string[]) {
    select(next)
    if (focus && !next.includes(focus)) isolate(undefined)
    collapse(false)
    set(prev => Object.fromEntries(Object.entries(prev).filter(([id]) => next.includes(id))))
  }
  const fields = useQuery(client, 'telemetryFields', { nodeIds: ids }, visible && ids.length > 0)
  useEffect(() => { if (fields.denied) block(true) }, [fields.denied, block])
  const first = fields.data?.[0]
  const anchor = first?.fields.find(f => f.key === keys[first.nodeId]) ?? first?.fields[0]
  const rows = (fields.data ?? []).map((node, i) => {
    const choices = i ? node.fields.filter(f => f.unit === anchor?.unit) : node.fields
    const choice = choices.find(f => f.key === keys[node.nodeId]) ?? choices.find(f => f.key === anchor?.key)
    return { node, choice, choices }
  })
  const sources = rows.map(({ node, choice }) => ({ nodeId: node.nodeId, revision: node.revision, key: choice?.key ?? '' }))
  const enabled = sources.length > 1 && sources.every(v => !!v.key)
  // Hiding the tab unmounts Results and discards its readings. Keep only
  // the inspected timestamp for an identical selection after revalidation.
  const scope = JSON.stringify([sources, minutes])
  const [focus, isolate] = useState<string>()
  const [pin, inspect] = useState<{ scope: string; at: number }>()
  useEffect(() => {
    if (pin && (fields.data || !ids.length) && pin.scope !== scope) inspect(undefined)
  }, [fields.data, ids.length, pin, scope])
  function refreshComparison() {
    if (!enabled) { refresh(); fields.reload(); return }
    // Recheck the complete selection first. Updating the picker first could
    // silently drop a revoked peer before the server validates the comparison.
    requested.current = true
    reset(n => n + 1)
  }
  function revalidated() {
    if (!requested.current) return
    requested.current = false
    refresh()
  }
  return <div className={s.stack}>
    <Panel title="同单位读数对比" extra={<div className={s.actions}>
      {enabled && <Button aria-expanded={!collapsed} onClick={() => collapse(!collapsed)}>
        {collapsed ? '展开设备和属性' : '收起设备和属性'}
      </Button>}
      <Button icon={<ReloadOutlined aria-hidden="true" />} onClick={refreshComparison}>刷新对比</Button>
    </div>}>
      <div className={s.stack}>
        <div className={s.fields + ' ' + c.filters}>
          <div className={s.field} data-picking={picking}>设备（2 至 8 台）
            <Select ref={picker} aria-label="对比设备" showSearch={{ optionFilterProp: 'label' }} mode="multiple" maxCount={8}
              onOpenChange={openPicker} listHeight={184}
              maxTagCount={0} maxTagPlaceholder={items => '已选 ' + items.length + ' 台'}
              placeholder="按名称或编号选取设备" value={ids} allowClear options={peers.map(v => ({ value: v.id, label: v.name + ' · ' + v.id }))}
              optionRender={item => <span className={c.option}>{item.label}</span>} onChange={changeDevices} />
          </div>
          <div className={s.field}>采样时段
            <Select aria-label="采样时段" value={minutes} onChange={period} options={[
              { value: 15, label: '最近 15 分钟' }, { value: 60, label: '最近 1 小时' },
              { value: 360, label: '最近 6 小时' }, { value: 1440, label: '最近 24 小时' }]} />
          </div>
        </div>
        {ids.length < 2 && <div className={s.note}>请选择至少两台有历史查看权限的设备。以第一台的属性为准，其余设备可选择单位一致的数值属性。</div>}
        {ids.length !== selected.length && <Alert type="warning" title="已移除不可见设备，请重新核对选择。" />}
        {fields.error ? <ErrorLine error={fields.error} retry={fields.reload} /> : ids.length > 0 && !fields.data ? <LoadState state="loading" /> :
          !(enabled && collapsed) && <div className={c.cards}>
            {rows.map(({ node, choice, choices }, i) => <div key={node.nodeId} className={s.field + ' ' + c.device}>
              <div>
                <div className={c.heading}>
                  <span>{i + 1} · {node.name}{!i && '（基准）'}</span>
                  <Button type="link" size="small" aria-label={'移除第 ' + (i + 1) + ' 台 ' + node.name}
                    onClick={() => { changeDevices(ids.filter(id => id !== node.nodeId)); picker.current?.focus() }}>移除</Button>
                </div>
                <div><CopyableID value={node.nodeId} label="复制节点标识" /></div>
              </div>
              {choices.length ? <Select aria-label={'对比属性 ' + (i + 1)} options={choices.map(option)} value={choice?.key}
                placeholder="请选择同单位属性" onChange={key => set(i ? { ...keys, [node.nodeId]: key } : { [node.nodeId]: key })} />
                : <span className={s.problem}>{i ? '找不到同单位属性，请移除此设备或切换基准。' : '无已标明单位的数值属性，请更换基准。'}</span>}
            </div>)}
          </div>}
        {anchor && sources.some(v => v.key && v.key !== anchor.key) &&
          <Alert type="warning" title="属性名称不同，请先核对读数含义。平台只校验单位一致，不换算单位。" />}
      </div>
    </Panel>
    {enabled && <Results key={epoch + scope} revalidated={revalidated} client={client} sources={sources}
      focus={focus} isolate={isolate}
      cursor={pin?.scope === scope ? pin.at : undefined} move={at => inspect(at == null ? undefined : { scope, at })}
      minutes={minutes} actions={actions} update={fields.reload} block={block} />}
  </div>
}

type ResultProps = {
  client: Client; sources: ObservationSource[]; minutes: number; actions: Set<string>; update: () => void
  focus?: string; isolate: (id: string | undefined) => void
  cursor: number | undefined; move: (at: number | undefined) => void
  block: (v: boolean) => void
  revalidated: () => void
}
type Related = { nodeId: string; readingId: string }

function Results({ revalidated, focus, isolate, client, sources, minutes, actions, update, block, cursor, move }: ResultProps) {
  const { data, error, reload, denied } = useQuery(client, 'telemetryCompare', { sources, minutes })
  useEffect(() => { if (denied) block(true) }, [denied, block])
  const [expanded, expand] = useState('')
  const uid = useId()
  const reveal = useRef(false)
  const samples = useRef<HTMLElement>(null)
  useLayoutEffect(() => {
    if (reveal.current && samples.current) {
      reveal.current = false
      samples.current.focus({ preventScroll: true })
      samples.current.scrollIntoView({ block: 'start' })
    }
  }, [expanded, data])
  function collapse() {
    expand('')
    const trigger = document.getElementById(uid + expanded)
    trigger?.focus({ preventScroll: true })
    trigger?.scrollIntoView({ block: 'nearest' })
  }
  const [related, show] = useState<Related>()
  useEffect(() => {
    if (!data) return
    revalidated()
    const next = data.series.flatMap(v => !v.excluded && v.current ? [v.current.freshUntil - data.to] : [])
    const timer = window.setTimeout(reload, Math.max(250, Math.min(30000, ...next)))
    window.addEventListener('focus', reload)
    return () => { window.clearTimeout(timer); window.removeEventListener('focus', reload) }
  }, [data])
  if (denied) return null
  if (error) return <ErrorLine error={error + '。请检查所选设备的历史权限和修订。'} retry={update} />
  if (!data) return <LoadState state="loading" />
  const unit = data.unit === '%' ? ' 个百分点' : ' ' + data.unit
  const title = data.count < 2 ? '有效读数不足，无法计算差值' : '最大差值 ' + data.difference + unit
  const raw = data.series.find(v => v.nodeId === expanded)
  return <>
    <Panel title={title}>
      <div className={s.stack}>
        <div className={s.muted}>截至 {time(data.to)}，最近有效值参与对比 {data.count} / {sources.length}。每 30 秒及读数过期时复核。</div>
        <div className={s.muted}>差值按各台最近有效读数计算，采样时间可能不同。逐个时刻请看下方趋势。</div>
        <div className={c.cards}>
          {data.series.map((line, i) => <div key={line.nodeId} className={c.card} style={{ '--series': color(i) } as CSSProperties}>
            <div className={s.field}>
              <strong>{i + 1} · {line.name}</strong>
              <span>{fieldName(line.key)}</span>
              <strong className={c.value}>{line.current ? line.current.valueJson + data.unit : '—'}</strong>
              {line.excluded ? <Status tone="warning">{reasons[line.excluded]} · 不参与</Status> : <Status tone="success">质量良好 · 有效</Status>}
              {line.current && <span className={c.time}>采样 {stamp(line.current.sampledAt)}</span>}
              <div className={s.actions}>
                <Button id={uid + line.nodeId} aria-label={'查看原始读数 ' + (i + 1)} disabled={!line.samples.length}
                  aria-expanded={expanded === line.nodeId} aria-controls={expanded === line.nodeId ? uid : undefined}
                  onClick={() => {
                    if (expanded === line.nodeId) collapse()
                    else { reveal.current = true; expand(line.nodeId) }
                  }}>{expanded === line.nodeId ? '收起读数' : '原始读数'}</Button>
                {actions.has(line.nodeId) && line.current?.disposition === 'current' &&
                  <Button onClick={() => show({ nodeId: line.nodeId, readingId: line.current!.id })}>关联动作</Button>}
              </div>
            </div>
          </div>)}
        </div>
        {raw && <section ref={samples} id={uid} className={c.expanded} aria-label="原始读数记录" tabIndex={-1}
          onKeyDown={e => { if (e.key === 'Escape' && !related) collapse() }}>
          <div className={s.actions}><strong className={s.wrap}>{raw.name} · {fieldName(raw.key)} · {raw.more ? '最近 60 个样本' : raw.samples.length + ' 个样本'}</strong>
            <Button onClick={collapse}>收起并返回设备</Button></div>
          <Samples line={raw} unit={data.unit} show={actions.has(raw.nodeId) ? show : undefined} />
        </section>}
        <Trend data={data} cursor={cursor} move={move} focus={focus} isolate={isolate} />
      </div>
    </Panel>
    {related && actions.has(related.nodeId) && <Actions client={client} target={related} close={() => show(undefined)} />}
  </>
}

function Samples({ line, unit, show }: { line: ReadingSeries; unit: string; show?: (v: Related) => void }) {
  const explain = (v: Reading) => v.reason === 'history' ? '历史补报' : reasons[v.reason] ?? v.reason
  return <>
    {line.samples.map(v => <div className={s.row} key={v.id}>
      <div className={s.grow}>
        <strong>{v.valueJson}{unit}</strong> · 质量{quality[v.quality]}{v.stale ? ' · 已过期' : ''}
        {v.reason && <div>仅存档 · {explain(v)}</div>}
        <div className={c.time}>采样 {stamp(v.sampledAt)} · 接收 {stamp(v.receivedAt)}</div>
        <div className={c.time}>代次 {v.generation} · 序号 {v.sequence}</div>
      </div>
      {show && v.disposition === 'current' && <Button onClick={() => show({ nodeId: line.nodeId, readingId: v.id })}>查看关联动作</Button>}
    </div>)}
  </>
}

function Actions({ client, target, close }: { client: Client; target: Related; close: () => void }) {
  const [before, jump] = useState(0)
  const { data, error, reload } = useQuery(client, 'actionList', { ...target, before })
  return <Modal open title="此读数确认的动作" footer={<Button onClick={close}>关闭记录</Button>} onCancel={close}>
    {error ? <ErrorLine error={error} retry={reload} /> : !data ? <LoadState state="loading" /> : <div className={s.stack}>
      <div>读数 <CopyableID value={target.readingId} label="复制读数编号" /></div>
      {!data.items.length && <div>没有动作使用此读数确认状态。时间接近的操作不会自动关联。</div>}
      {data.items.map(v => <article key={v.id} className={s.stack}>
        <strong>{actionName(v.preview.intent.action)}</strong>
        <div>操作号 <CopyableID value={v.id} label="复制操作号" /></div>
        <Timeline item={v} />
      </article>)}
      <Pager before={before} next={data.next} jump={jump} />
    </div>}
  </Modal>
}
