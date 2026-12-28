import { useState } from 'react'
import { Alert, Button, Input, Modal, Select } from 'antd'
import type { Client } from '../../api/client'
import type { OpsSavedTarget, Server } from '../../api/generated'
import { newRequestId } from '../../api/requestId'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { PageHeader, Panel } from '../../ui'
import s from '../../patterns/Fields.module.css'

const empty = (include: string[] = []): OpsSavedTarget => ({
  id: '', revision: 0, name: '', tags: [], include, exclude: [], requestId: newRequestId(),
})

// Resolve against the current authorized server list. Preserve pinned order,
// then append tag matches. The ordinary preview freezes the final selection.
export function resolveTarget(v: OpsSavedTarget, servers: Server[]) {
  const live = servers.filter(n => !n.retired)
  const byId = new Map(live.map(n => [n.id, n]))
  const lost = [...v.include, ...v.exclude].some(id => !byId.has(id))
  const pins = new Set(v.include)
  const skip = new Set(v.exclude)
  const rows = v.include.flatMap(id => byId.get(id) ?? [])
  if (v.tags.length) rows.push(...live.filter(n => !pins.has(n.id) && !skip.has(n.id) &&
    v.tags.every(tag => n.profile.tags.includes(tag))))
  return { rows, lost }
}

export function TargetDelta({ rule, servers, rows }: { rule: OpsSavedTarget; servers: Server[]; rows: Server[] }) {
  const live = new Map(servers.filter(v => !v.retired).map(v => [v.id, v]))
  if (rule.comparisonUnavailable || rule.confirmed?.some(id => !live.has(id))) {
    return <div className={s.note}>上次确认的名单已无法完整核验，请核对当前目标。</div>
  }
  if (!rule.confirmed) return <div className={s.muted}>首次完整提交运行或定时方案后，将以该次名单为比较基准。</div>
  const previous = new Set(rule.confirmed)
  const current = new Set(rows.map(v => v.id))
  const added = rows.filter(v => !previous.has(v.id))
  const removed = rule.confirmed.filter(id => !current.has(id)).map(id => live.get(id)!)
  const names = (items: Server[]) => items.map(v => v.name + ' · ' + v.id.slice(0, 6)).join('、')
  return <div className={s.note}>
    <div>与上次确认相比 · 新增 {added.length} 台 · 移除 {removed.length} 台</div>
    {!!rule.confirmedAt && <div className={s.muted}>上次确认于 {new Date(rule.confirmedAt).toLocaleString()}</div>}
    {!!added.length && <div>新增　{names(added)}</div>}
    {!!removed.length && <div>移除　{names(removed)}</div>}
  </div>
}

function Preview({ value, servers }: { value: OpsSavedTarget; servers: Server[] }) {
  const { rows, lost } = resolveTarget(value, servers)
  return <div className={s.stack}>
    <strong>当前匹配 {rows.length} 台</strong>
    {value.id && !value.remove && <TargetDelta rule={value} servers={servers} rows={rows} />}
    {!!rows.length && <div className={s.code}>{rows.map(n => n.name + ' · ' + n.id.slice(0, 6)).join('、')}</div>}
    {lost && <Alert type="warning" title="固定包含或排除的服务器已不可用，请编辑并重新核对名单。" />}
    {rows.length > 32 && <Alert type="warning" title="当前超过单次 32 台上限。请在新建方案中从常用目标分批选取。" />}
  </div>
}

type Props = {
  client: Client; rules: OpsSavedTarget[]; servers: Server[]; initial?: string[]; kinds: string[]; reload: () => Promise<void>
}

export default function SavedTargets({ client, rules, servers, initial, kinds, reload }: Props) {
  const { replaceQuery } = useNavigation()
  const { busy, run, error, clear } = useAction()
  const [draft, edit] = useState<OpsSavedTarget | undefined>(() => initial && empty(initial))
  const [message, report] = useState('')
  useDraft(!!draft)
  const live = servers.filter(v => !v.retired)
  const options = live.map(v => ({ label: v.name + ' · ' + v.id.slice(0, 6), value: v.id }))
  const tags = [...new Set(live.flatMap(v => v.profile.tags))].sort()
  const invalid = !draft || (!draft.remove && (!draft.name.trim() || !draft.tags.length && !draft.include.length ||
    draft.include.length + draft.exclude.length > 500 || resolveTarget(draft, live).lost))
  function open(v?: OpsSavedTarget) {
    clear()
    report('')
    edit(v)
    if (!v && initial) replaceQuery(q => q.delete('nodes'))
  }
  function save() {
    if (!draft || invalid) return
    void run(async () => {
      await client.call('opsTargetSave', { ...draft, name: draft.name.trim() })
      open()
      await reload()
      report(draft.remove ? '已移除常用目标，保留原有服务器与运维方案。' : '已保存常用目标。')
    })
  }
  return <div className={s.stack}>
    <PageHeader title="常用目标" description="保存个人筛选条件，复用时重新匹配当前可见的服务器。已创建的方案和定时任务仍按原名单执行。"
      actions={<div className={s.actions}>
        <PageLink to="servers" label="服务器管理" /><PageLink to="ops" label="分批运维" />
        <Button onClick={() => void reload()}>刷新名单</Button>
        <Button type="primary" onClick={() => open(empty())}>新建常用目标</Button>
      </div>} />
    {message && <Alert type="success" title={message} />}
    {!rules.length && <Alert type="info" title="还没有常用目标" description="可以从服务器管理勾选多台服务器保存，或按标签建立动态清单。" />}
    {rules.map(v => {
      const { rows, lost } = resolveTarget(v, live)
      return <Panel key={v.id} title={v.name}>
        <div className={s.stack}>
          <div>{v.tags.length ? '同时包含标签 ' + v.tags.join('、') : '固定清单'} · 固定加入 {v.include.length} 台 · 排除 {v.exclude.length} 台</div>
          <Preview value={v} servers={live} />
          <div className={s.actions}>
            {!lost && rows.length > 0 && rows.length <= 32 && kinds.filter(k => ['command', 'read', 'write'].includes(k)).map(kind =>
              <PageLink key={kind} to="ops" params={{ saved: v.id, savedRevision: String(v.revision), kind }}
                label={kind === 'command' ? '批量命令' : kind === 'read' ? '读取配置' : '分发配置'} />)}
            <Button onClick={() => open(v)}>编辑</Button>
            <Button danger onClick={() => open({ ...v, remove: true })}>移除</Button>
          </div>
        </div>
      </Panel>
    })}
    {draft && <Modal open title={draft.remove ? '移除常用目标' : draft.id ? '编辑常用目标' : '新建常用目标'}
      cancelText="取消" okText={draft.remove ? '确认移除' : '保存常用目标'} onCancel={busy ? undefined : () => open()}
      okButtonProps={{ disabled: invalid, danger: draft.remove }} onOk={save} confirmLoading={busy}>
      <div className={s.stack}>
        {error && <Alert type="error" title={error} />}
        {draft.remove ? <div>移除「{draft.name}」的个人筛选条件。保留原有服务器、方案和定时任务。</div> : <>
          <label className={s.field}>名称<Input aria-label="常用目标名称" autoFocus maxLength={80} disabled={busy}
            value={draft.name} onChange={e => edit({ ...draft, name: e.target.value })} /></label>
          <div className={s.field}>同时包含以下标签<Select mode="multiple" maxCount={32} aria-label="匹配全部标签"
            placeholder="不选标签时只使用固定加入的服务器" value={draft.tags} disabled={busy}
            options={tags.map(tag => ({ label: tag, value: tag }))}
            onChange={tags => edit({ ...draft, tags, exclude: tags.length ? draft.exclude : [] })} /></div>
          <div className={s.field}>固定加入<Select mode="multiple" showSearch={{ optionFilterProp: 'label' }}
            aria-label="固定加入服务器" placeholder="不受标签限制" value={draft.include} disabled={busy}
            options={options.filter(n => !draft.exclude.includes(n.value))} onChange={include => edit({ ...draft, include })} /></div>
          <div className={s.field}>始终排除<Select mode="multiple" showSearch={{ optionFilterProp: 'label' }}
            aria-label="排除服务器" placeholder="即使标签匹配也不加入" value={draft.exclude} disabled={!draft.tags.length || busy}
            options={options.filter(n => !draft.include.includes(n.value))} onChange={exclude => edit({ ...draft, exclude })} /></div>
          <Preview value={draft} servers={live} />
          <div className={s.muted}>固定加入和排除合计最多 500 台。操作前仍需逐台预检权限、凭据和连接。</div>
        </>}
      </div>
    </Modal>}
  </div>
}
