import { features } from '@features'
import { ImageVersions } from '../engine/ImageProductFields'
import { useState } from 'react'
import { Alert, Button, Input, Modal, Popconfirm, Select, Tag } from 'antd'
import { PlusOutlined } from '@ant-design/icons'
import type { Client } from '../../api/client'
import type { ProductDefinition } from '../../api/generated'
import { productIssues } from '../../api/productPorts'
import { useQuery } from '../../patterns/useQuery'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { useNavigation } from '../../patterns/Navigation'
import { LoadState, Panel } from '../../ui'
import s from '../../patterns/Fields.module.css'

export default function ProductDefinitions({ client, projectId }: { client: Client; projectId: string }) {
  const { data, error, reload } = useQuery(client, 'deliveryProductDefinitions', { id: projectId })
  const { params, replaceQuery } = useNavigation()
  const focus = params.getAll('focusProduct').length === 1 && params.get('project') === projectId ? params.get('focusProduct') : null
  const items = data?.items.filter(v => !focus || v.product.name === focus)
  const [versions, history] = useState<string>()
  const images = features.some(v => v.id === 'containers')
  const [draft, edit] = useState<ProductDefinition>()
  const [notice, notify] = useState('')
  const action = useAction()
  useDraft(!!draft || action.busy)
  const p = draft?.product
  const issue = p && productIssues([p])[0]
  const duplicate = !draft?.revision && data?.items.some(v => v.product.name === p?.name)
  const image = p?.kind === 'image'
  const disabled = !!issue?.name || !image && !!issue?.path || !!duplicate
  function start(v?: ProductDefinition) {
    action.clear(); notify('')
    edit(v ?? { projectId, description:'', revision:0, product:{ name:'', kind:'file', path:'' } })
  }
  function apply(v: ProductDefinition, remove = false) {
    return action.run(async () => {
      await client.call('deliveryProductApply', { ...v, remove })
      edit(undefined); reload()
      notify((remove ? '已移除登记' : '已保存产物') + '「' + v.product.name + '」')
    })
  }
  return <Panel title="产物登记" extra={data?.canManage && <Button type="primary" icon={<PlusOutlined />} onClick={() => start()}>登记产物</Button>}>
    <div className={s.stack}>
      {notice && <Alert type="success" title={notice} closable={{ onClose: () => notify('') }} />}
      {(error || !draft && action.error) && <Alert type="error" title={error || action.error}
        action={<Button onClick={() => { action.clear(); reload() }}>重新读取</Button>} />}
      {!data && !error && <LoadState state="loading" />}
      {focus && data && <div className={s.actions}>
        {!items?.length && <span role="alert">该产物已移除或不可见。</span>}
        <Button size="small" onClick={() => replaceQuery(q => q.delete('focusProduct'))}>显示全部产物</Button>
      </div>}
      {!focus && !data?.items.length && data && <div className={s.muted}>登记文件、目录{images && '或镜像'}后，在执行图选择构建结果。登记不会运行脚本。</div>}
      {items?.map(v => <div className={s.row} key={v.product.name}>
        <div className={s.grow}>
          <strong>{v.product.name}</strong>　<Tag>{v.product.kind === 'image' ? '镜像' : v.product.kind === 'directory' ? '目录' : '文件'}</Tag>
          {v.product.kind === 'image' ? <div className={s.muted}>定义修订 {v.revision} · 版本来自执行图构建</div> :
            <div className={s.code}>{v.product.path}</div>}
          {v.description && <span className={s.muted}>{v.description}</span>}
        </div>
        {v.product.kind === 'image' && images && <Button onClick={() => history(v.product.name)}>镜像版本</Button>}
        {data?.canManage && <div className={s.actions}>
          <Button disabled={action.busy} onClick={() => start(v)}>编辑</Button>
          <Popconfirm title={'移除「' + v.product.name + '」的登记？'} description="保留已有执行图与历史记录。使用该定义的登记节点需更新后再运行。"
            okText="移除" cancelText="取消" onConfirm={() => apply(v, true)}>
            <Button disabled={action.busy} type="text" danger>移除</Button>
          </Popconfirm>
        </div>}
      </div>)}
    </div>
    {versions && <Modal open title={'镜像版本 · ' + versions} footer={null} width={780} onCancel={() => history(undefined)}>
      <ImageVersions client={client} projectId={projectId} name={versions} />
    </Modal>}
    {draft && p && <Modal open title={draft.revision ? '编辑产物' : '登记产物'} okText="保存产物" cancelText="取消"
      onCancel={() => edit(undefined)} confirmLoading={action.busy} okButtonProps={{ disabled }} onOk={() => !disabled && apply(draft)}>
      <div className={s.stack} inert={action.busy}>
        <label className={s.field}>产物名称<Input autoFocus aria-label="产物名称" maxLength={40} placeholder="例如 web_app"
          value={p.name} disabled={!!draft.revision} onChange={e => edit({ ...draft, product: { ...p, name:e.target.value.trim() } })} />
          {duplicate && <span className={s.problem}>该名称已登记，请使用其他名称。</span>}
          {p.name && issue?.name && <span className={s.problem}>{issue.name}</span>}
        </label>
        <div className={s.field}>类型<Select aria-label="产物类型" value={p.kind} disabled={!!draft.revision && image}
          options={[{ value:'file', label:'文件' }, { value:'directory', label:'目录' },
            ...((images && !draft.revision) || image ? [{ value:'image', label:'镜像' }] : [])]}
          onChange={kind => edit({ ...draft, product:{ ...p, kind, path: kind === 'image' ? '' : p.path } })} /></div>
        {image ? <div className={s.note}>在执行图的「构建镜像」中选用此定义，构建后登记镜像 ID。若同时推送到私库，还会登记私库副本的摘要。</div> :
        <label className={s.field}>工作区相对路径<Input aria-label="产物路径" value={p.path} placeholder={p.kind === 'directory' ? 'dist' : 'bin/app'}
          onChange={e => edit({ ...draft, product:{ ...p, path:e.target.value } })} />
          {p.kind === 'directory' && <span className={s.muted}>填 . 可归档整个工作区供后续构建使用，包含源码。请先排除密钥等敏感文件。</span>}
          {p.path && issue?.path && <span className={s.problem}>{issue.path}</span>}
        </label>}
        <label className={s.field}>说明<Input maxLength={100} aria-label="产物说明" value={draft.description} placeholder="可选"
          onChange={e => edit({ ...draft, description:e.target.value })} /></label>
        {!!draft.revision && image && <div className={s.muted}>修改后请在镜像登记节点重新选择定义。历史版本保留。</div>}
        {!!draft.revision && !image && <div className={s.muted}>已发布的执行图继续使用原路径。如需使用新路径，请在构建节点中重新选择。</div>}
        {action.error && <Alert type="error" title={action.error} />}
      </div>
    </Modal>}
  </Panel>
}
