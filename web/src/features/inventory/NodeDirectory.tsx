import { useRef, useState } from 'react'
import CollectionStatus from './CollectionStatus'
import { Alert, Button, Checkbox, Dropdown, Input, Select } from 'antd'
import { MoreOutlined, SearchOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { Node, NodeGroup } from '../../api/generated'
import CopyableID from '../../patterns/CopyableID'
import { PageLink } from '../../patterns/Navigation'
import NameEditor from '../../patterns/NameEditor'
import { useAction } from '../../patterns/useAction'
import { LoadState, Status } from '../../ui'
import GroupChange, { type GroupPlan } from './GroupChange'
import type { NodeDirectory } from './useNodeDirectory'
import s from '../../patterns/Fields.module.css'
import css from './Nodes.module.css'

export function EmptyGroup({ client, saved, disabled }: { client: Client; saved: (v: NodeGroup) => void; disabled: boolean }) {
  const [name, enter] = useState<string>()
  const [plan, review] = useState<GroupPlan>()
  const { busy, run, error, clear } = useAction()
  return <>
    <Button disabled={disabled} onClick={() => { clear(); enter('') }}>新建分组</Button>
    {name !== undefined && !plan && <NameEditor title="新建分组" label="组名" limit={80} value={name}
      change={value => { clear(); enter(value) }} busy={busy} error={error} close={() => enter(undefined)}
      action="预览分组变更" submit={() => void run(async () => {
        const group = { id: '', name: name.trim(), revision: 0, members: [], retired: false }
        review({ group, impact: await client.call('nodeGroupPreview', group) })
      })}>
      <span className={s.muted}>稍后可在清单勾选节点加入此组。</span>
    </NameEditor>}
    {plan && <GroupChange client={client} plan={plan} nodes={new Map()} close={() => review(undefined)}
      saved={value => { enter(undefined); review(undefined); saved(value) }} />}
  </>
}

type Props = {
  directory: NodeDirectory; count: number; canCreate: boolean; group: boolean; fromBatches: boolean
  keyword: string; search: (value: string) => void; manageable: Set<string>; busy: boolean
  picked: Set<string>; toggle: (n: Node, checked: boolean) => void; start: (n: Node) => void; retire: (n: Node) => void
}

export default function Directory({ directory: d, count, canCreate, group, fromBatches, keyword, search, manageable,
  busy, picked, toggle, start, retire }: Props) {
  const heading = useRef<HTMLDivElement>(null)
  function jump(page: number) {
    d.choose('page', page > 1 ? String(page) : '')
    heading.current?.focus({ preventScroll: true })
    heading.current?.scrollIntoView({ block: 'start' })
  }
  const ungrouped = count - d.memberships.size
  const names = d.groups.data ?? []
  const filters = !!(d.type || d.group || d.state || keyword)
  return <div className={s.stack}>
    {d.groups.data && <div className={s.stack}>
      <div className={css.groups} role="group" aria-label="按可见分组筛选">
        <Button type={d.group ? 'default' : 'primary'} aria-pressed={!d.group} onClick={() => d.choose('group')}>全部 · {count}</Button>
        <Button type={d.group === 'none' ? 'primary' : 'default'} aria-pressed={d.group === 'none'}
          onClick={() => d.choose('group', 'none')}>未分组 · {Math.max(0, ungrouped)}</Button>
        {names.slice(0, 6).map(g => <Button key={g.id} aria-pressed={d.group === g.id}
          type={d.group === g.id ? 'primary' : 'default'} onClick={() => d.choose('group', g.id)}>{g.name} · {g.members.length}</Button>)}
      </div>
      {names.length > 6 && <Select aria-label="筛选分组" allowClear placeholder="搜索全部可见分组" value={d.selected?.id}
        showSearch={{ optionFilterProp: 'label' }} onChange={value => d.choose('group', value)}
        options={names.map(g => ({ value: g.id, label: g.name + ' · ' + g.members.length + ' · ' + g.id }))} />}
      {d.selected ? <div className={css.selected}>
        <strong>{d.selected.name} · {d.selected.members.length} 个节点</strong>
        <PageLink to="node-groups" params={{ group: d.selected.id }} label="成员与快照" />
        {group && d.selected.members.every(m => manageable.has(m.id)) &&
          <PageLink to="node-groups" params={{ group: d.selected.id, edit: '1' }} label="编辑分组" />}
      </div> : d.group === 'none' ? <span className={s.muted}>只按当前可见分组判断。</span> : d.group &&
        <Alert type="warning" title="分组已删除或不在当前可见范围内" />}
    </div>}
    <div ref={heading} tabIndex={-1} className={css.filters}>
      <Input aria-label="搜索节点" placeholder="名称或标识" prefix={<SearchOutlined />} allowClear value={keyword}
        onChange={e => { search(e.target.value); d.choose('page') }} />
      <Select aria-label="筛选节点类型" allowClear placeholder="全部类型" value={d.type || undefined}
        options={d.types} onChange={v => d.choose('type', v)} />
      <Select aria-label="筛选节点状态" allowClear placeholder="全部状态" value={d.state || undefined}
        options={d.statuses} onChange={v => d.choose('state', v)} />
    </div>
    <div className={css.total}>
      <span aria-live="polite">匹配 {d.matches?.length ?? 0} 台 · 第 {d.page} / {d.pages} 页</span>
      {filters && <Button onClick={() => { search(''); d.clear() }}>清除筛选</Button>}
    </div>
    {d.error && <Alert type="warning" title={d.error} showIcon action={<Button onClick={() => void d.reload()}>重读摘要</Button>} />}
    {!d.ready ? <LoadState state="loading" /> : !d.items?.length ?
      <div className={s.note}>{filters ? '当前筛选没有匹配的节点。' : canCreate ? '还没有节点。可登记服务器，或选择节点类型开始登记。' :
        '没有可见节点，请联系管理员核对节点读取范围。'}</div> :
      <div className={css.rows}>{d.items.map(n => {
        const description = d.details.get(n.id)!
        const active = picked.has(n.id)
        const groups = d.memberships.get(n.id) ?? []
        const manage = manageable.has(n.id)
        return <article key={n.id} aria-label={n.name} data-list-row={n.id} className={css.item} data-selected={active}
          onClick={event => {
            const target = event.target
            if (busy || !(target instanceof Element) || !event.currentTarget.contains(target) ||
              target.closest('button, a, input, label, code, [role="menu"]') || window.getSelection()?.toString()) return
            d.open(n)
          }}>
          <div className={css.identity}>
            {group && manage && (!fromBatches || n.kind === 'device') &&
              <Checkbox aria-label={'选择节点 ' + n.name} checked={active} disabled={busy || !active && picked.size >= 500}
                onChange={e => toggle(n, e.target.checked)} />}
            <div className={s.grow}>
              <button type="button" className={css.title} disabled={busy} onClick={() => d.open(n)}>{n.name}</button>
              <div>{description.typeName} · 版本 {n.version} · 修订 {n.revision}</div>
              <CopyableID value={n.id} label="复制节点标识" />
            </div>
          </div>
          <div className={css.summary}>
            <div className={s.actions}>
              <Status tone={description.state === 'issue' ? 'warning' :
                ['connected', 'online'].includes(description.state) ? 'success' : 'neutral'}>{description.label}</Status>
              {!!description.at && <span className={s.muted}>{new Date(description.at).toLocaleString('zh-CN')}</span>}
            </div>
            {description.collection && <CollectionStatus value={description.collection} />}
            {d.groups.data && <div className={s.muted}>{groups.map(g => g.name).join('、') || '未分组'}</div>}
          </div>
          <div className={s.actions}>
            {canCreate && <Button disabled={busy} onClick={() => start(n)}>按同类新增</Button>}
            <Button disabled={busy} onClick={() => d.open(n)}>节点详情</Button>
            {manage && <Dropdown trigger={['click']} placement="bottomRight" menu={{
              items: [{ key: 'edit', label: '编辑节点' }, { key: 'retire', label: '删除节点', danger: true }],
              onClick: ({ key }) => key === 'edit' ? d.open(n, true) : retire(n),
            }}><Button aria-label={'管理节点 ' + n.name} disabled={busy} icon={<MoreOutlined aria-hidden="true" />} /></Dropdown>}
          </div>
        </article>
      })}</div>}
    {d.pages > 1 && <div className={css.pager}>
      <Button disabled={d.page === 1} onClick={() => jump(d.page - 1)}>上一页</Button>
      <span>{d.page} / {d.pages}</span>
      <Button disabled={d.page === d.pages} onClick={() => jump(d.page + 1)}>下一页</Button>
    </div>}
  </div>
}
