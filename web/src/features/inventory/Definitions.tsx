import { useState } from 'react'
import { Alert, Button, InputNumber } from 'antd'
import type { NodeType } from '../../api/generated'
import { useRead } from '../../patterns/useRead'
import CopyableID from '../../patterns/CopyableID'
import { parkedForm } from '../../patterns/parked'
import { typeChanges, typeDraft } from './typeDraft'
import { LoadState, PageHeader, Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import { kinds, summary, typeNames } from './labels'
import { Contract } from './Schema'
import TypeEditor, { blankType, mayDefine, useTypeEditor } from './TypeEditor'
import s from '../../patterns/Fields.module.css'

const useTypeDraft = parkedForm(typeDraft, '只暂存类型名称、类别和字段定义，不保留预览结果。', mayDefine)

export default function Definitions({ client, account }: Context) {
  const allTypes = useRead(client, 'nodeTypes')
  const list = { ...allTypes, data: allTypes.data?.filter(t => t.kind !== 'server') }
  const [draft, edit] = useState<NodeType | undefined>(() => {
    const kind = new URLSearchParams(location.search).get('kind')
    return mayDefine(account) && kind === 'device' ? { ...blankType, kind } : undefined
  })
  const [detail, view] = useState<NodeType>()
  const editor = useTypeEditor(client)
  const { busy, clear, error, preview, run } = editor
  const canEdit = mayDefine(account)
  const parked = useTypeDraft({ account, client, draft, locked: busy || !!preview,
    close: () => { edit(undefined); clear() },
    check: async (me, saved) => {
      if (!mayDefine(me)) return
      const types = await client.call('nodeTypes', undefined)
      if (saved.id) {
        const current = types.find(t => t.id === saved.id)
        if (!current) return
        if (current.version !== saved.version) return { changes: typeChanges(saved, current) }
      }
      return { resume: () => { edit(saved); view(undefined); clear() } }
    },
  })
  const typeTitle = typeNames(list.data)
  const latest = list.data?.find(t => t.id === detail?.id)
  return <div className={s.stack}>
    <PageHeader title="节点类型" description="发布后保留每个版本。已有节点继续使用登记时的版本。"
      actions={canEdit && !draft && !parked.pending && <Button type="primary" onClick={() => { edit(blankType); view(undefined); clear() }}>新建类型</Button>} />
    {parked.prompt}
    {parked.panel}
    {draft ? <TypeEditor draft={draft} edit={edit} editor={editor} parked={parked}
      close={() => { edit(undefined); if (editor.uncertain) void list.reload() }}
      published={next => { edit(undefined); view(next); void list.reload() }} /> : <>
      {error && <Alert type="error" showIcon title={error} />}
      {list.error ? <LoadState state="error" retry={list.reload} /> : !list.data ? <LoadState state="loading" /> :
        <Panel title="已发布类型" extra={<Button onClick={list.reload}>刷新</Button>}>
          {!list.data.length && <LoadState state="empty" />}
          {list.data.map(t => <div key={t.id} className={s.row}>
            <div className={s.grow}><strong>{typeTitle(t)}</strong> · {kinds[t.kind]} · 版本 {t.version}<div className={s.muted}>{summary(t.schema)}</div></div>
            <Button disabled={busy} onClick={() => { view(t); clear() }}>查看版本</Button>
            {canEdit && !t.builtin && !parked.pending && <Button disabled={busy} onClick={() => { edit(t); view(undefined); clear() }}>起草新版本</Button>}
          </div>)}
        </Panel>}
      {detail && latest && <Panel title={typeTitle(detail) + ' · 版本 ' + detail.version}>
        <div className={s.stack}>
          <div>类型编号 <CopyableID value={detail.id} label="复制类型标识" /></div>
          {detail.builtin && <span>系统内置类型，只读。</span>}
          <Contract value={detail.schema} />
          <div className={s.actions}>查看版本
            <InputNumber aria-label="查看版本号" min={1} max={latest.version} value={detail.version} precision={0} disabled={busy}
              onChange={version => { if (version) void run(async () => view(await client.call('nodeVersion', { id: detail.id, version }))) }} />
          </div>
        </div>
      </Panel>}
    </>}
  </div>
}
