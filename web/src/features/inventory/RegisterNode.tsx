import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Input, Select, type InputRef } from 'antd'
import type { Node, NodeChange, NodeType, TypeRef } from '../../api/generated'
import { Failure } from '../../api/client'
import EditorModal from '../../patterns/EditorModal'
import { Review } from '../../patterns/Review'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { useQuery } from '../../patterns/useQuery'
import { Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import EndpointFields, { ServerAddress } from './EndpointFields'
import { has, kinds, typeTitle } from './labels'
import { Addresses } from './NodeProfile'
import { Contract } from './Schema'
import TypeEditor, { blankType, mayDefine, useTypeEditor } from './TypeEditor'
import s from '../../patterns/Fields.module.css'

export type Intake = { kind?: string; same?: TypeRef }

// Start from an allow list, never a copy of the previous node or its endpoints.
function fresh(ref?: TypeRef): NodeChange {
  return { action: 'create', id: '', revision: 0, name: '', typeId: ref?.id ?? '', version: ref?.version ?? 0, endpoints: [] }
}
const versionKey = (t: TypeRef) => t.id + '/' + t.version
const label = (t: NodeType) => typeTitle(t) + ' · 版本 ' + t.version

export default function RegisterNode({ client, account, intake: { kind, same }, close, saved }: Pick<Context, 'client' | 'account'> & {
  intake: Intake; close: (refresh: boolean) => void; saved: (node: Node, more: boolean) => void
}) {
  const [draft, edit] = useState(() => fresh(same))
  const [initial, reset] = useState(same)
  const [catalog, list] = useState<NodeType[]>()
  const [definition, define] = useState<NodeType>()
  const editor = useTypeEditor(client)
  const { run, busy, error, clear } = useAction()
  const [switchTo, ask] = useState<NodeType>()
  const [review, show] = useState(false)
  const [uncertain, warn] = useState(false)
  const [checked, acknowledge] = useState<number>()
  const [message, note] = useState('')
  const name = useRef<InputRef>(null)
  const nextEntry = useRef(false)
  const canDefine = mayDefine(account)
  const canRead = has(account, 'nodes.read')
  const latest = catalog?.find(t => t.id === draft.typeId)
  const typeChanged = draft.typeId !== (initial?.id ?? '') || draft.version !== (initial?.version ?? 0)
  const typeDraft = definition && (definition.name || definition.kind !== (kind ?? latest?.kind ?? blankType.kind) ||
    definition.schema.properties.length || definition.schema.events.length || definition.schema.actions.length)
  useDraft(!!(draft.name || draft.endpoints.length || typeChanged || typeDraft || uncertain || editor.uncertain))

  async function refresh() {
    const types = await client.call('nodeTypes', undefined)
    const choices = types.filter(t => !kind || t.kind === kind)
    list(choices)
    const builtin = kind === 'server' && choices.find(t => t.builtin)
    if (builtin) edit(current => current.typeId ? current : { ...current, typeId: builtin.id, version: builtin.version })
    return choices
  }
  useEffect(() => { void run(async () => { await refresh() }) }, [client])
  useEffect(() => {
    if (!busy && nextEntry.current) {
      nextEntry.current = false
      name.current?.focus({ preventScroll: true })
      window.scrollTo(0, 0)
    }
  }, [busy])
  const selectedKey = versionKey({ id: draft.typeId, version: draft.version })
  const previous = !!latest && draft.version !== latest.version
  const pinned = useQuery(client, 'nodeVersion', { id: draft.typeId, version: draft.version }, previous)
  const type = previous ? pinned.data : latest
  const ready = !!type && versionKey(type) === selectedKey && (!previous || checked === latest.version)
  const changingKind = !!switchTo && latest?.kind !== switchTo.kind

  function select(t: NodeType) {
    const different = !!draft.typeId && latest?.kind !== t.kind
    const reset = draft.typeId !== t.id || draft.version !== t.version
    edit({ ...draft, typeId: t.id, version: t.version, endpoints: different ? [] :
      reset ? draft.endpoints.map(e => ({ ...e, capabilities: [] })) : draft.endpoints })
    acknowledge(undefined)
    ask(undefined)
    clear()
    note(different ? '已切换类别，请重新填写端点并核对类型。' : '')
  }

  function choose(t: NodeType) {
    const switchesKind = draft.typeId && latest?.kind !== t.kind
    const clearsBindings = (t.id !== draft.typeId || t.version !== draft.version) && draft.endpoints.some(e => e.capabilities.length)
    if (switchesKind || clearsBindings) ask(t)
    else select(t)
  }

  // The directory only lists heads. Keep an older immutable release pinned
  // until the operator deliberately chooses the newer version or accepts it.
  async function verify() {
    if (uncertain || !ready || !latest) return false
    const current = (await refresh()).find(t => t.id === latest.id)
    if (!current || current.version !== latest.version || current.kind !== latest.kind) {
      acknowledge(undefined)
      show(false)
      note('可用类型已经变化，请重新核对版本。')
      window.scrollTo(0, 0)
      return false
    }
    return true
  }
  async function preview() {
    if (!await verify()) return
    await client.call('nodePreview', draft)
    show(true)
  }
  async function submit(more: boolean) {
    if (!await verify()) return
    let result: Node
    try {
      result = await client.call('nodeSave', { change: draft, token: '' })
    } catch (err) {
      show(false)
      warn(!(err instanceof Failure) || err.status >= 500)
      window.scrollTo(0, 0)
      throw err
    }
    show(false)
    if (more) {
      const preset = { id: result.typeId, version: result.version }
      reset(preset)
      edit(fresh(preset))
      note('已登记「' + result.name + '」。已保留类型和版本，请填写下一台节点。')
      nextEntry.current = true
    }
    saved(result, more)
  }
  if (definition && canDefine) return <>
    <div className={s.note}>当前节点资料已保留。发布新类型后返回登记，仍需单独确认节点。</div>
    <TypeEditor editor={editor} draft={definition} edit={define} fixedKind={!!kind}
      close={() => { define(undefined); void run(async () => { await refresh() }) }}
      published={next => {
        define(undefined)
        list([...(catalog ?? []), next])
        choose(next)
        window.scrollTo(0, 0)
      }} />
  </>
  return <Panel title="新节点">
    <div className={s.stack} inert={busy}>
      {kind && <Alert type="info" title={'正在登记' + kinds[kind] + '节点' + (kind === 'server' ? '，可先建档，也可填写 SSH 地址和端口。' : '。')} />}
      {message && <Alert showIcon type="info" title={message} />}
      {uncertain ? <Alert type="warning" showIcon
        title={canRead ? '登记结果未确认，请先核对节点清单，避免重复登记。' : '登记结果未确认，请联系有查看权限的成员核对节点清单，避免重复登记。'}
        description={<div className={s.actions}>
          {canRead && <Button onClick={() => close(true)}>返回核对</Button>}
          <Button onClick={() => { warn(false); clear() }}>已核实未登记</Button>
        </div>} /> : error && !review && <Alert type="error" title={error} showIcon />}
      <div className={s.fields}>
        <label className={s.field}>节点名称<Input ref={name} aria-label="节点名称" maxLength={80} value={draft.name}
          onChange={e => edit({ ...draft, name: e.target.value })} /></label>
        <label className={s.field}>节点类型<Select aria-label="选择节点类型" value={latest ? selectedKey : undefined}
          loading={!catalog && busy} disabled={!catalog?.length}
          placeholder={!catalog ? busy ? '正在读取类型' : '请刷新类型' : catalog.length ? '选择已发布的类型' : '请先发布类型'}
          options={[...(previous ? [{ value: selectedKey, label: type ? label(type) : '原选版本 ' + draft.version, disabled: true }] : []),
            ...(catalog ?? []).map(t => ({ value: versionKey(t), label: label(t) }))]}
          onChange={id => { const t = catalog?.find(v => versionKey(v) === id); if (t) choose(t) }} /></label>
      </div>
      <div className={s.actions}>
        {canDefine ? <Button onClick={() => {
          clear()
          define({ ...blankType, kind: kind ?? latest?.kind ?? 'device' })
          window.scrollTo(0, 0)
        }}>{kind ? '创建' + kinds[kind] + '类型' : '新建类型'}</Button> :
          <span className={s.muted}>没有发布类型权限。可选已发布的类型，缺少时请联系管理员。</span>}
        <Button onClick={() => void run(async () => { await refresh() })}>刷新类型</Button>
      </div>
      {catalog && !catalog.length && <Alert type="info" showIcon title={'还没有已发布的' + (kind ? kinds[kind] : '节点') + '类型'} />}
      {catalog && draft.typeId && !latest && <Alert type="warning" showIcon title="原类型不可用，请重新选择已发布的类型。" />}
      {latest && previous && <Alert showIcon type="warning"
        title={'原选版本 ' + draft.version + '，最新版本 ' + latest.version + (ready ? '。已核对并沿用原版本。' : '。请重新核对。')}
        description={<div className={s.actions}>
          {pinned.error && <>无法核对原版本，请重试或改用最新版本。<Button onClick={pinned.reload}>重新核对原版本</Button></>}
          {type && !ready && <Button onClick={() => acknowledge(latest.version)}>沿用版本 {draft.version}</Button>}
          <Button onClick={() => choose(latest)}>改用版本 {latest.version}</Button>
        </div>} />}
      {type && <>
        <strong>{kinds[type.kind]} · {label(type)}</strong>
        <Contract value={type.schema} />
      </>}
      {type?.builtin ? <ServerAddress endpoints={draft.endpoints} change={endpoints => edit({ ...draft, endpoints })} /> :
        <EndpointFields endpoints={draft.endpoints} schema={type?.schema} ssh={type?.kind === 'server' || kind === 'server'}
          change={endpoints => edit({ ...draft, endpoints })} />}
      <div className={s.actions}>
        <Button type="primary" loading={busy} disabled={!draft.name.trim() || !ready || uncertain} onClick={() => void run(preview)}>预览登记影响</Button>
        <Button disabled={busy} onClick={() => close(uncertain)}>取消</Button>
      </div>
    </div>
    {switchTo && <Review open title="核对类型变化" action="确认切换" close={() => ask(undefined)} confirm={() => select(switchTo)}
      danger={changingKind ? '切换类别会清空本次填写的所有端点。' : '切换类型后需要重新绑定端点能力。'}>
      {kinds[switchTo.kind]} · {label(switchTo)}
    </Review>}
    {review && type && <EditorModal title="登记预览" confirmLoading={busy} onCancel={() => { if (!busy) { clear(); show(false) } }}
      footer={<div className={s.actions}>
        <Button disabled={busy} onClick={() => { clear(); show(false) }}>取消</Button>
        <Button disabled={busy} onClick={() => void run(() => submit(true))}>登记并继续</Button>
        <Button disabled={busy} type="primary" onClick={() => void run(() => submit(false))}>确认登记</Button>
      </div>}>
      <div className={s.stack}>
        <strong>{draft.name} · {kinds[type.kind]} · {label(type)}</strong>
        <Addresses endpoints={draft.endpoints} />
        <div>登记并继续只沿用类型和版本，不复制名称、端点或身份。</div>
        {error && <Alert type="error" title={error} showIcon />}
      </div>
    </EditorModal>}
  </Panel>
}
