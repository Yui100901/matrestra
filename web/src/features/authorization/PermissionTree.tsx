import { PageLink } from '../../patterns/Navigation'
import { useState } from 'react'
import { Alert, Button, Checkbox, Input, Select } from 'antd'
import { CheckCircleFilled, MinusCircleOutlined, SearchOutlined } from '@ant-design/icons'
import type { AvailablePermission } from '../../api/generated'
import { searchPermissions } from './permissionSearch'
import { moduleName } from '../account/moduleGuide'
import { delegation } from './delegation'
import { Review } from '../../patterns/Review'
import { LoadState, Status } from '../../ui'
import { pointName, type Directory } from './shared'
import s from './access.module.css'

type Props = { data: Directory | undefined; selected: string[]; readOnly?: boolean; initialQuery?: string; edit?: (points: string[]) => void }

function dependencies(ids: string[], points: AvailablePermission[]) {
  const seen = new Set(ids)
  for (const id of seen) for (const dep of points.find(p => p.id === id)?.requires ?? []) seen.add(dep)
  return [...seen].filter(id => !ids.includes(id))
}

export default function PermissionTree({ data, selected, edit, readOnly = false, initialQuery = '' }: Props) {
  const [query, search] = useState(initialQuery)
  const [risk, high] = useState(false)
  const [only, filter] = useState(readOnly)
  const [duty, choose] = useState<string>()
  const [pending, set] = useState<string[]>()
  // Suspend the choices during a directory check without losing filters.
  if (!data) return null
  if (readOnly && data.state === 'failed') return <span role="status">权限目录读取失败，请重试后核对已授予权限。</span>
  const points = data.permissions
  const chosen = new Set(selected)
  const visible = searchPermissions(points, query).filter(p => (!risk || p.risk === 'high') && (!only || chosen.has(p.id)) &&
    (!duty || p.duties.includes(duty)))
  const grants = points.filter(p => chosen.has(p.id))
  const known = new Set(grants.map(p => p.id))
  const absent = selected.filter(id => !known.has(id))
  const byModule = new Map<string, number>()
  for (const grant of chosen) {
    const id = grant.split('.')[0]!
    byModule.set(id, (byModule.get(id) ?? 0) + 1)
  }
  const modules = [...new Set(visible.map(p => p.id.split('.')[0]!))]
  const missing = dependencies(selected, points)
  const unavailable = visible.filter(p => p.enabled && !p.assignable)
  function counts(rows: AvailablePermission[]) {
    const selectable = edit ? rows.filter(p => p.assignable).length : 0
    const checked = rows.filter(p => chosen.has(p.id)).length
    const blocked = rows.filter(p => p.enabled && !p.assignable).length
    const off = rows.filter(p => !p.enabled).length
    return `匹配 ${rows.length} · 可选 ${selectable} · 已选 ${checked} · 不可委派 ${blocked}` + (off ? ` · 已停用 ${off}` : '')
  }
  const canAdd = (ids: string[]) => ids.every(id => points.some(p => p.id === id && p.assignable))
  const risky = pending?.filter(id => points.some(p => p.id === id && p.risk === 'high')) ?? []
  const names = (ids: string[]) => ids.map(id => pointName(data, id)).join('、')
  const detail = (p: AvailablePermission) => <>
    {p.label}<div className={s.id}>{p.id} · v{p.version}</div>
    {p.enabled && (!p.assignable || p.delegation === 'limited') &&
      <div className={s.id}>{!p.assignable && '不可委派 · '}{delegation(p)}</div>}
  </>
  const add = (ids: string[]) => canAdd(ids) && edit?.([...new Set([...selected, ...ids])])
  function toggle(ids: string[], check: boolean) {
    if (!edit) return
    if (!check) return edit(selected.filter(id => !ids.includes(id)))
    const extra = ids.filter(id => !selected.includes(id))
    if (!canAdd(extra)) return
    if (points.some(p => extra.includes(p.id) && p.risk === 'high')) set(extra)
    else add(extra)
  }

  return <div className={s.tree}>
    <div className={s.head}>
      <strong>权限点 · 已选 {selected.length} / {points.length}</strong>
      {edit && <span className={s.muted}>勾选模块只影响当前筛选中的可选项</span>}
    </div>
    {readOnly && <div className={s.stack}>
      {chosen.size === 1 && grants[0] && <strong>{grants[0].label} · {grants[0].scope === 'space' ? '全空间' : '按资源'}</strong>}
      <div className={s.muted}>角色定义包含全空间 {grants.filter(p => p.scope === 'space').length} 项、按资源 {grants.filter(p => p.scope !== 'space').length} 项。
        {absent.length > 0 && '另有 ' + absent.length + ' 项暂时无法确定范围。'}
        成员的实际权限还取决于授权范围、有效期和模块状态。</div>
      <div className={s.bar}>{[...byModule].map(([id, count]) => <Status key={id}>{moduleName(id)} · {count} 项</Status>)}</div>
      {data.state === 'ready' && absent.length > 0 && <Alert type="warning" title="以下权限已授予，当前安装的权限目录未提供对应定义"
        description={<div className={s.id}>{absent.join('、')}</div>} />}
    </div>}
    <div className={s.fields}>
      <Input allowClear aria-label="搜索权限" prefix={<SearchOutlined />} placeholder="名称、说明或标识，空格组合" value={query} onChange={e => search(e.target.value)} />
      <Select allowClear aria-label="按职责筛选" placeholder="全部职责" value={duty} onChange={choose}
        options={data.roles.filter(r => r.builtin).map(r => ({ label: r.name, value: r.builtin }))} />
    </div>
    <div className={s.bar}>
      <Checkbox checked={risk} onChange={e => high(e.target.checked)}>仅高风险</Checkbox>
      <Checkbox checked={only} onChange={e => filter(e.target.checked)}>{edit ? '仅已选' : '仅看已授予'}</Checkbox>
      {readOnly && <Button onClick={() => { search(''); choose(undefined); high(false); filter(false) }}>查看全部权限</Button>}
    </div>
    <div role="status">当前筛选 · {counts(visible)}</div>
    {unavailable.length > 0 && <details className={s.id}>
      <summary>{unavailable.length} 项当前不可委派 · 查看处理方法</summary>
      <p>请有资格的管理员核对委派范围和有效期。若升级后缺少新业务权限的上限，需由维护人员停机后按权限标识和版本逐项运行 adopt-permission。此操作不会授予业务执行权。平台和身份权限不支持离线追加。</p>
      <PageLink to="delegation" label="核对委派上限" />
    </details>}
    {edit && missing.length > 0 && <Alert type="warning" showIcon title={'缺少前置权限 · ' + names(missing)}
      action={<Button disabled={!canAdd(missing)} onClick={() => set(missing)}>核对依赖</Button>} />}
    {!modules.length && (readOnly && data.state === 'ready' ?
      <span role="status">{!selected.length && only ? '此角色尚未授予权限。' : only && selected.length === absent.length ?
        '当前目录没有可展示的已授予权限。' : '没有匹配当前筛选的权限。'}</span> : <LoadState state="empty" />)}
    {modules.map(module => {
      const rows = visible.filter(p => p.id.startsWith(module + '.'))
      const enabled = rows.filter(p => p.assignable).map(p => p.id)
      const count = enabled.filter(id => selected.includes(id)).length
      return <div key={module} className={s.group} role="group" aria-label={module}>
        <div className={s.branch}>
          {edit ? <Checkbox disabled={!enabled.length} checked={!!count && count === enabled.length}
            aria-label={'选择当前筛选的 ' + module} indeterminate={count > 0 && count < enabled.length}
            onChange={e => toggle(enabled, e.target.checked)}>
            <strong>{moduleName(module)}</strong>
          </Checkbox> : <strong>{moduleName(module)}</strong>}
          <div className={s.muted}>{counts(rows)}</div>
        </div>
        {rows.map(p => <div className={s.point} key={p.id}>
          {edit ? <Checkbox aria-label={p.label} disabled={!p.assignable && !selected.includes(p.id)} checked={selected.includes(p.id)}
            onChange={e => toggle([p.id], e.target.checked)}>{detail(p)}</Checkbox> :
            <div className={s.readPoint}>
              {selected.includes(p.id)
                ? <span className={s.granted}><CheckCircleFilled aria-hidden="true" /> 已授予</span>
                : <span className={s.muted}><MinusCircleOutlined aria-hidden="true" /> 未授予</span>}
              <div>{detail(p)}</div>
            </div>}
          <div className={s.bar}>
            {!p.enabled && <Status>已停用</Status>}
            {p.risk === 'high' && <Status tone="danger">高风险</Status>}
            <span className={s.muted}>{p.scope === 'space' ? '全空间' : '按资源'}</span>
          </div>
        </div>)}
      </div>
    })}
    <Review open={!!pending} disabled={!!pending && !canAdd(pending)} title={pending?.some(id => missing.includes(id)) ? '核对前置权限' : '核对所选权限'}
      action="确认加入" danger={risky.length ? '高风险权限 · ' + names(risky) : undefined}
      close={() => set(undefined)} confirm={() => { if (pending) add(pending); set(undefined) }}>
      {pending && !canAdd(pending) && <Alert type="warning" title="委派资格已变化，请取消并重新核对。" />}
      {pending && <div>本次加入 {pending.length} 项 · {names(pending)}</div>}
    </Review>
  </div>
}
