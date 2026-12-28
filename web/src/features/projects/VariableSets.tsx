import { useState } from 'react'
import { Alert, Button, Input, Popconfirm, Select, Tag } from 'antd'
import { PlusOutlined } from '@ant-design/icons'
import type { VariableSet, VariableSetChange } from '../../api/generated'
import type { Context } from '../account/Workspace'
import { useAction } from '../../patterns/useAction'
import { useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { requestLeave, useDraft } from '../../patterns/useDraft'
import EditorModal from '../../patterns/EditorModal'
import { Panel, LoadState } from '../../ui'
import { Values } from './Settings'
import s from '../../patterns/Fields.module.css'

type Props = Pick<Context, 'account' | 'client'> & { projectId: string; initial?: boolean }

export default function VariableSets({ client, account, projectId, initial }: Props) {
  const { params, replaceQuery } = useNavigation()
  const selected = params.get('variableSet') ?? 'all'
  const query = useQuery(client, 'variableSets', { id: projectId })
  const [editing, edit] = useState<VariableSet | 'create'>()
  const { busy, error, run, clear } = useAction()
  const choose = (id: string) => requestLeave(() => {
    clear()
    replaceQuery(q => id ? q.set('variableSet', id) : q.delete('variableSet'))
  })
  const data = query.data
  const bar = <div className={s.actions}>
    {!initial && <Button onClick={() => choose('')}>返回项目与环境变量</Button>}
    {initial && selected !== 'all' && <Button onClick={() => choose('')}>全部集合</Button>}
    {data?.editable && <Button type="primary" onClick={() => edit('create')} icon={<PlusOutlined />}>新建变量集合</Button>}
  </div>
  if (!data) return <>{bar}<LoadState state={query.error ? 'error' : 'loading'} retry={query.reload} /></>
  const item = data.items.find(v => v.id === selected)
  const save = (action: 'archive' | 'restore', target: VariableSet) => void run(async () => {
    await client.call('variableSetChange', { action, id: target.id, projectId, revision: target.revision, name: '', description: '' })
    query.reload()
  })
  return <div className={s.stack}>
    <Panel title="变量集合" extra={bar}>
      <div className={s.stack}>
        <span className={s.muted}>按用途保存多组参数。集合继承项目变量，在执行图入口按需选用，不改变服务器所属环境。</span>
        <div className={s.actions}>
          <Select aria-label="项目变量集合" className={s.grow} value={item?.id} placeholder="选择变量集合" showSearch={{ optionFilterProp: 'label' }}
            options={data.items.map(v => ({ value: v.id, label: v.name + (v.archived ? '（已归档）' : '') }))} onChange={choose} />
          {item && <Tag>修订 {item.revision} · {item.count} 个自定义变量</Tag>}
          {item && data.editable && <>
            {!item.archived && <Button onClick={() => edit(item)}>编辑集合</Button>}
            <Popconfirm title={item.archived ? '恢复此集合？' : '归档此集合？'}
              description={item.archived ? '恢复后可修改并在新执行图中引用。' : '归档后只读，已有执行图仍使用固定的变量版本。'}
              okText={item.archived ? '确认恢复' : '确认归档'} cancelText="取消"
              onConfirm={() => save(item.archived ? 'restore' : 'archive', item)}>
              <Button disabled={busy} danger={!item.archived}>{item.archived ? '恢复集合' : '归档集合'}</Button>
            </Popconfirm>
          </>}
          <Button onClick={() => requestLeave(query.reload)}>刷新集合</Button>
        </div>
        {item?.description && <div className={s.wrap}>{item.description}</div>}
        {error && <Alert type="error" title={error} description="请刷新集合，并核对是否存在同名的在用集合。" />}
        {!item && selected !== 'all' && <Alert type="warning" title="该集合不可用，请重新选择。" />}
        {!data.items.length && <span>暂无变量集合。可先新建集合，再导入 .env 文件。</span>}
        {!item && data.items.map(v => <div className={s.row} key={v.id}>
          <div className={s.grow}><strong>{v.name}</strong>{v.archived && ' · 已归档'}<div className={s.muted}>{v.description}</div></div>
          <span>{v.count} 项 · 修订 {v.revision}</span><Button onClick={() => choose(v.id)}>打开集合</Button>
        </div>)}
      </div>
    </Panel>
    {item && <Values key={item.id} client={client} account={account} label={'变量集合 · ' + item.name}
      scope={{ projectId, environment: '', setId: item.id }} onSaved={query.reload} />}
    {editing && <SetEditor client={client} projectId={projectId} item={editing} close={() => edit(undefined)}
      saved={value => { edit(undefined); clear(); query.reload(); replaceQuery(q => q.set('variableSet', value.id)) }} />}
  </div>
}

function SetEditor({ client, projectId, item, close, saved }: Pick<Props, 'client' | 'projectId'> & {
  item: VariableSet | 'create'; close: () => void; saved: (v: VariableSet) => void
}) {
  const create = item === 'create'
  const [name, rename] = useState(create ? '' : item.name)
  const [description, describe] = useState(create ? '' : item.description)
  const dirty = name !== (create ? '' : item.name) || description !== (create ? '' : item.description)
  const discard = useDraft(dirty)
  const { run, busy, error } = useAction()
  const change: VariableSetChange = { action: create ? 'create' : 'edit', id: create ? '' : item.id,
    projectId, revision: create ? 0 : item.revision, name: name.trim(), description: description.trim() }
  return <EditorModal title={create ? '新建变量集合' : '编辑变量集合'} okText="保存集合" confirmLoading={busy}
    okButtonProps={{ disabled: !dirty || !name.trim() }} onCancel={() => { if (!busy) dirty ? discard(close) : close() }}
    onOk={() => void run(async () => saved(await client.call('variableSetChange', change)))}>
    <div className={s.stack} inert={busy}>
      <label className={s.field}>集合名称<Input maxLength={80} placeholder="例如，灰度发布" value={name} onChange={e => rename(e.target.value)} /></label>
      <label className={s.field}>集合说明<Input.TextArea rows={3} maxLength={500} value={description} onChange={e => describe(e.target.value)} /></label>
      {error && <Alert type="error" title={error} description="请核对集合名称是否重复，或是否已有其他人修改了集合。" />}
    </div>
  </EditorModal>
}
