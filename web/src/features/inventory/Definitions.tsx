import { useState } from 'react'
import { Alert, Button, Input, InputNumber, Select } from 'antd'
import type { NodeType, TypeImpact } from '../../api/generated'
import { reason } from '../../api/client'
import { useRead } from '../../patterns/useRead'
import CopyableID from '../../patterns/CopyableID'
import { parkedForm } from '../../patterns/parked'
import { typeChanges, typeDraft } from './typeDraft'
import { Review } from '../../patterns/Review'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { has, kinds, options, summary } from './labels'
import Schema, { Contract } from './Schema'
import s from '../../patterns/Fields.module.css'

const blank: NodeType = { id: '', name: '', kind: 'device', version: 0, schema: { properties: [], events: [], actions: [] } }
const mayDefine = (me: Context['account']) => has(me, 'nodes.types') && has(me, 'nodes.define')
const useTypeDraft = parkedForm(typeDraft, '只暂存类型名称、类别和字段定义，不保留预览结果。', mayDefine)

export default function Definitions({ client, account }: Context) {
  const list = useRead(client, 'nodeTypes')
  const [draft, edit] = useState<NodeType | undefined>(() => {
    const kind = new URLSearchParams(location.search).get('kind')
    return mayDefine(account) && (kind === 'server' || kind === 'device') ? { ...blank, kind } : undefined
  })
  const [detail, view] = useState<NodeType>()
  const [preview, show] = useState<{ definition: NodeType; impact: TypeImpact }>()
  const [error, fail] = useState('')
  const [busy, pending] = useState(false)
  const canEdit = has(account, 'nodes.define')
  const parked = useTypeDraft({ account, client, draft, locked: busy || !!preview,
    close: () => { edit(undefined); fail('') },
    check: async (me, saved) => {
      if (!mayDefine(me)) return
      const types = await client.call('nodeTypes', undefined)
      if (saved.id) {
        const current = types.find(t => t.id === saved.id)
        if (!current) return
        if (current.version !== saved.version) return { changes: typeChanges(saved, current) }
      }
      return { resume: () => { edit(saved); view(undefined); fail('') } }
    },
  })
  async function run(fn: () => Promise<void>) {
    if (busy) return
    pending(true)
    fail('')
    try { await fn() } catch (err) { fail(reason(err)) } finally { pending(false) }
  }
  const latest = list.data?.find(t => t.id === detail?.id)
  return <div className={s.stack}>
    <PageHeader title="节点类型" description="发布后保留每个版本。已有节点继续使用登记时的版本。"
      actions={canEdit && !draft && !parked.pending && <Button type="primary" onClick={() => { edit(blank); view(undefined); fail('') }}>新建类型</Button>} />
    {parked.prompt}
    {parked.panel}
    {error && !preview && <Alert type="error" showIcon title={error} />}
    {draft ? <Panel title={draft.id ? '从版本 ' + draft.version + ' 起草' : '定义新类型'}>
      <div className={s.stack}>
        {parked.restored && <div role="status" className={s.note}>已恢复类型名称、类别和字段定义。请重新比较并预览，再确认发布。</div>}
        <div className={s.fields}>
          <label className={s.field}>类型名称<Input aria-label="类型名称" maxLength={80} value={draft.name}
            onChange={e => edit({ ...draft, name: e.target.value })} /></label>
          <label className={s.field}>节点类别<Select aria-label="节点类别" options={options(kinds)} disabled={!!draft.id}
            value={draft.kind} onChange={kind => edit({ ...draft, kind })} /></label>
        </div>
        <Schema value={draft.schema} change={schema => edit({ ...draft, schema })} />
        {parked.hint}
        <div className={s.actions}>
          <Button type="primary" loading={busy} disabled={!draft.name.trim()} onClick={() => void run(async () =>
            show({ definition: draft, impact: await client.call('nodeCompare', draft) }))}>比较并预览</Button>
          {parked.button}
          <Button disabled={busy} onClick={() => { edit(undefined); fail('') }}>取消</Button>
        </div>
      </div>
    </Panel> : <>
      {list.error ? <LoadState state="error" retry={list.reload} /> : !list.data ? <LoadState state="loading" /> :
        <Panel title="已发布类型" extra={<Button onClick={list.reload}>刷新</Button>}>
          {!list.data.length && <LoadState state="empty" />}
          {list.data.map(t => <div key={t.id} className={s.row}>
            <div className={s.grow}><strong>{t.name}</strong> · {kinds[t.kind]} · 版本 {t.version}<div className={s.muted}>{summary(t.schema)}</div></div>
            <Button disabled={busy} onClick={() => { view(t); fail('') }}>查看版本</Button>
            {canEdit && !parked.pending && <Button disabled={busy} onClick={() => { edit(t); view(undefined); fail('') }}>起草新版本</Button>}
          </div>)}
        </Panel>}
      {detail && latest && <Panel title={detail.name + ' · 版本 ' + detail.version}>
        <div className={s.stack}>
          <div>类型编号 <CopyableID value={detail.id} label="复制类型标识" /></div>
          <Contract value={detail.schema} />
          <div className={s.actions}>查看版本
            <InputNumber aria-label="查看版本号" min={1} max={latest.version} value={detail.version} precision={0} disabled={busy}
              onChange={version => { if (version) void run(async () => view(await client.call('nodeVersion', { id: detail.id, version }))) }} />
          </div>
        </div>
      </Panel>}
    </>}
    {preview && <Review open title={'发布版本 ' + preview.impact.nextVersion} action="确认发布"
      danger={preview.impact.breaking.length ? '存在兼容性变化，请逐项核对。' : undefined} disabled={busy} error={error}
      close={() => { if (!busy) { show(undefined); fail('') } }}
      confirm={() => void run(async () => {
        const next = await client.call('nodePublish', { definition: preview.definition, reviewed: preview.impact.breaking })
        show(undefined)
        edit(undefined)
        view(next)
        await list.reload()
      })}>
      <strong>{preview.definition.name} · {kinds[preview.definition.kind]}</strong>
      {preview.impact.breaking.length ? <ul>{preview.impact.breaking.map(item => <li key={item}>{item}</li>)}</ul> : '未发现不兼容变化'}
      <Contract value={preview.definition.schema} />
    </Review>}
  </div>
}
