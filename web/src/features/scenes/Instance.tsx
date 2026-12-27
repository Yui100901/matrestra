import { useState } from 'react'
import { Button } from 'antd'
import type { SceneChange, SceneInstance, SceneOperation } from '../../api/generated'
import CopyableID from '../../patterns/CopyableID'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import { Panel, Status } from '../../ui'
import { current, empty, keyOf, sources, templateFor, version, type Data } from './common'
import { Calls, Invoke } from './Calls'
import { Description } from './Editor'
import { fresh } from './Operation'
import s from '../../patterns/Fields.module.css'

export default function Instance({ data, item: v, edit, history, invocation }: {
  data: Data; item: SceneInstance; edit: (change: SceneChange) => void; history: boolean; invocation: string
}) {
  const { replaceQuery } = useNavigation()
  const [invoke, prepare] = useState<SceneOperation>()
  const { client, detail, catalog } = data
  const t = templateFor(catalog.templates, v)
  const rights = catalog.access.find(a => a.instanceId === v.id)
  const publish = rights?.publish, run = rights?.run
  const items = catalog.operations.filter(o => o.ref.instanceId === v.id)
  const scene = { project: v.projectId, scene: v.id }
  return <>
    <Panel title={v.name} extra={<Status tone={v.disabled ? 'neutral' : 'success'}>{v.disabled ? '已停用' : '已绑定'}</Status>}>
      <div className={s.stack}>
        <div>{(history || invocation) && '当前绑定 · '}{detail.environments.find(e => e.id === v.environment)?.name ?? '环境不可见'} · {t?.name} v{v.templateVersion} · 绑定修订 {v.revision}</div>
        <div>实例编号 <CopyableID value={v.id} label="复制实例编号" /></div>
        <div className={s.actions} data-list-row="scope">
          {history ? <PageLink to="scenes" params={scene} label="查看实例" /> : <>
            {!v.disabled && catalog.canBind && <Button onClick={() => edit({ ...empty, action: 'bind', instance: v })}>编辑绑定</Button>}
            {t && <PageLink to="scenes" params={{ project: v.projectId, template: t.id, version: String(t.version) }} label="查看模板" />}
            <PageLink to="scenes" params={{ ...scene, view: 'history' }} label="调用记录" />
            {!v.disabled && catalog.canBind && <Button danger onClick={() => edit({ ...empty, action: 'retire', instance: v })}>停用实例</Button>}
          </>}
        </div>
        {!history && v.bindings?.map(b => <div className={s.row} key={b.reference}>
          <strong>{b.role}</strong><span>{detail.references.find(x => x.id === b.reference)?.resource.name ?? b.target}</span>
          <span className={s.muted}>修订 {b.targetRevision} · {b.entry}</span>
          <PageLink to="device-overview" params={{ node: b.target }} label="查看绑定设备" />
        </div>)}
        {!history && t && <details><summary>模板参数与输出</summary>
          <div className={s.note}>
            {t.inputs?.map(f => <div key={f.key}>输入 · {f.key} · {f.type} {f.unit}</div>)}
            {t.outputs?.map(f => <div key={f.key}>输出 · {f.key} · {f.type} {f.unit}</div>)}
            {!t.inputs?.length && !t.outputs?.length && '此模板没有输入或输出字段。'}
          </div>
        </details>}
      </div>
    </Panel>
    {!history && <Panel title="项目操作" extra={!v.disabled && publish && t && <Button type="primary"
        disabled={!catalog.flows && !t.roles?.some(r => r.count === 1 && r.fields.some(f => f.startsWith('action.')))}
        onClick={() => edit({ ...empty,action: 'publish', operation: fresh(v,t,catalog.devices) })}>新建操作</Button>}>
        {!catalog.flows && publish && !v.disabled && <p className={s.muted}>当前安装未提供执行图。发布固定流程操作需要先安装并启用执行图模块。</p>}
        {!items.length && <p className={s.muted}>可按调用来源发布独立的操作版本。</p>}
        {items.map(o => {
          const active = current(v,o)
          return <article key={keyOf(o.ref)} className={s.row} aria-label={version(o.ref)} data-list-row={keyOf(o.ref)}>
            <div className={s.grow}>
              <strong>{o.name} · {version(o.ref)}</strong>
              <div>{sources[o.source]} · {o.kind === 'flow' ? '流程 v' + o.graphVersion : '单台动作'} · {o.entry} · 修订 {o.bindingRevision}</div>
              {o.kind === 'flow' && <PageLink to="engine" params={{ graph: o.graphId, version: String(o.graphVersion) }} label="查看固定流程" />}
              <details><summary>操作范围</summary><Description item={o} /></details>
            </div>
            <Status tone={active ? 'success' : 'neutral'}>{active ? '已发布' : o.disabled || v.disabled ? '已停用' : '绑定已变化'}</Status>
            {run && active && o.source === 'API' && <Button onClick={() => prepare(o)}>调用操作</Button>}
            {publish && !v.disabled && !items.some(x => x.ref.key === o.ref.key && x.ref.version > o.ref.version) &&
              <Button onClick={() => edit({ ...empty, action: 'publish', operation: { ...o, disabled: false, bindingRevision: v.revision, ref: { ...o.ref, version: o.ref.version + 1 } } })}>编辑新版操作</Button>}
            {rights?.disable && !o.disabled && <Button danger onClick={() => edit({ ...empty,action: 'disable',ref: o.ref })}>停用操作</Button>}
          </article>
        })}
      </Panel>}
    <Calls key={v.id + invocation} client={client} instanceId={v.id} project={v.projectId}
      selected={invocation} operations={catalog.operations} />
    {invoke && <Invoke item={invoke} name={v.name} client={client} close={() => prepare(undefined)}
      accepted={value => {
        prepare(undefined)
        replaceQuery(q => q.set('invocation', value.id))
      }} />}
  </>
}
