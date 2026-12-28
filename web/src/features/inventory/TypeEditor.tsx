import { useState, type ReactNode } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import type { NodeType, TypeImpact } from '../../api/generated'
import { Failure, type Client } from '../../api/client'
import { Review } from '../../patterns/Review'
import { useAction } from '../../patterns/useAction'
import { Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { has, kinds, options } from './labels'
import Schema, { Contract } from './Schema'
import s from '../../patterns/Fields.module.css'

export const blankType: NodeType = { id: '', name: '', kind: 'device', version: 0, schema: { properties: [], events: [], actions: [] } }
export const mayDefine = (me: Context['account']) => has(me, 'nodes.types') && has(me, 'nodes.define')

type Preview = { definition: NodeType; impact: TypeImpact }

export function useTypeEditor(client: Client) {
  const [preview, show] = useState<Preview>()
  const action = useAction()
  const compare = (definition: NodeType) => action.run(async () =>
    show({ definition, impact: await client.call('nodeCompare', definition) }))
  const [uncertain, warn] = useState(false)
  async function publish(plan: Preview) {
    try {
      const result = await client.call('nodePublish', { definition: plan.definition, reviewed: plan.impact.breaking })
      warn(false)
      return result
    } catch (err) {
      // A lost reply may follow a commit. Never replay a publish request.
      // Comparing again checks name uniqueness and the original head revision.
      show(undefined)
      warn(!(err instanceof Failure) || err.status >= 500)
      window.scrollTo(0, 0)
      throw err
    }
  }
  return { ...action, preview, show, compare, publish, uncertain, clear: () => { warn(false); action.clear() } }
}

type Props = {
  editor: ReturnType<typeof useTypeEditor>
  draft: NodeType
  edit: (next: NodeType) => void
  close: () => void
  published: (next: NodeType) => void
  fixedKind?: boolean
  parked?: { restored: boolean; hint: ReactNode; button: ReactNode }
}

export default function TypeEditor({ editor, draft, edit, close, published, fixedKind, parked }: Props) {
  const { error, busy, run, clear, preview, show, compare, publish } = editor
  return <>
    {editor.uncertain ? <Alert type="warning" showIcon title="发布结果未确认，请先核对已发布的类型和版本，避免重复发布。"
      description={<div className={s.actions}>
        <Button onClick={() => { clear(); close() }}>返回核对已发布类型</Button>
        <Button onClick={clear}>已核实未发布</Button>
      </div>} /> : error && !preview && <Alert type="error" showIcon title={error} />}
    <Panel title={draft.id ? '从版本 ' + draft.version + ' 起草' : '定义新类型'}>
      <div className={s.stack} inert={busy}>
        {parked?.restored && <div role="status" className={s.note}>已恢复类型名称、类别和字段定义。请重新比较并预览，再确认发布。</div>}
        <div className={s.fields}>
          <label className={s.field}>类型名称<Input aria-label="类型名称" maxLength={80} value={draft.name}
            onChange={e => edit({ ...draft, name: e.target.value })} /></label>
          <label className={s.field}>节点类别<Select aria-label="节点类别" options={options(kinds).filter(o => o.value !== 'server')} disabled={!!draft.id || fixedKind}
            value={draft.kind} onChange={kind => edit({ ...draft, kind })} /></label>
        </div>
        <Schema value={draft.schema} change={schema => edit({ ...draft, schema })} />
        {parked?.hint}
        <div className={s.actions}>
          <Button type="primary" loading={busy} disabled={!draft.name.trim() || editor.uncertain} onClick={() => void compare(draft)}>比较并预览</Button>
          {parked?.button}
          <Button disabled={busy} onClick={() => { clear(); close() }}>取消</Button>
        </div>
      </div>
    </Panel>
    {preview && <Review open title={'发布版本 ' + preview.impact.nextVersion} action="确认发布"
      danger={preview.impact.breaking.length ? '存在兼容性变化，请逐项核对。' : undefined} disabled={busy} error={error}
      close={() => { if (!busy) { show(undefined); clear() } }}
      confirm={() => void run(async () => {
        const next = await publish(preview)
        show(undefined)
        published(next)
      })}>
      <strong>{preview.definition.name} · {kinds[preview.definition.kind]}</strong>
      {preview.impact.breaking.length ? <ul>{preview.impact.breaking.map(item => <li key={item}>{item}</li>)}</ul> : '未发现不兼容变化'}
      <Contract value={preview.definition.schema} />
    </Review>}
  </>
}
