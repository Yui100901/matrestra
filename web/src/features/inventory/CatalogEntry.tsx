import { useState } from 'react'
import { Alert, Button } from 'antd'
import type { CatalogRelation } from '../../api/generated'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import { NodeLink, PageLink, useNavigation } from '../../patterns/Navigation'
import CopyableID from '../../patterns/CopyableID'
import { targetParam } from '../../patterns/targetParam'
import { useQuery } from '../../patterns/useQuery'
import { describe } from '../account/moduleGuide'
import type { Context } from '../account/Workspace'
import Catalog from './Catalog'
import { FieldEditor, Labels, ProfileEditor } from './CatalogFields'
import Documents from './Documents'
import { kinds } from './labels'
import s from '../../patterns/Fields.module.css'

export default function CatalogEntry(props: Context) {
  const { params } = useNavigation()
  const id = targetParam(params, 'resource')
  const section = targetParam(params, 'section')
  if (section === 'fields' && id === undefined) return <Definitions {...props} />
  if (section !== undefined && (section !== 'documents' || !id)) return <div className={s.stack}>
    <PageHeader title="资源目录" actions={<PageLink to="catalog" label="返回目录" />} />
    <Alert type="warning" title="资源链接不明确，请从目录重新打开。" />
  </div>
  return id === undefined ? <Catalog {...props} /> :
    <ResourceDetail key={id} {...props} id={id} documents={section === 'documents'} />
}

function Definitions({ client, account }: Context) {
  const { navigate, returnPath } = useNavigation()
  const canDefine = account.permissions.includes('catalog.define')
  const { data, error, reload } = useQuery(client, 'catalogSearch', {
    keyword: '', kind: '', includeRetired: false, offset: 0, limit: 1,
  }, canDefine)
  const [notice, report] = useState('')
  const close = () => returnPath === '/console/catalog' ? history.back() : navigate('/console/catalog')
  return <div className={s.stack}>
    <PageHeader title="管理属性与标签" />
    {notice && <Alert type="success" title={notice} />}
    {!canDefine || data && !data.schema ? <LoadState state="forbidden" /> :
      error ? <LoadState state="error" retry={reload} /> :
      data?.schema ? <Panel title="空间字段定义">
        <FieldEditor key={data.schema.revision} client={client} schema={data.schema} close={close}
          saved={message => { report(message); reload() }} />
      </Panel> : <LoadState state="loading" />}
  </div>
}

function Association({ link, resource }: { link: CatalogRelation; resource: string }) {
  return <div className={s.row}>
    <div className={s.grow}>
      <strong>{link.name}</strong>{link.environment && ' · ' + link.environment}
      <div className={s.code}>{link.id}</div>
    </div>
    {link.kind === 'project' && <PageLink to="projects" params={{ project: link.id,
      ...(link.environmentId && { environment: link.environmentId }), tab: 'resources' }} label="查看项目资源" />}
    {link.kind === 'product' && <PageLink to="products" params={{ product: link.id }} label="查看安装产品" />}
    {link.kind === 'device' && <NodeLink to="devices" node={resource} label="设备接入" />}
  </div>
}

function ResourceDetail({ client, account, id, documents }: Context & { id: string | null; documents: boolean }) {
  const { returnPath, replaceQuery, navigate } = useNavigation()
  const { data, reload, error } = useQuery(client, 'catalogSearch', {
    id: id ?? '', keyword: '', kind: '', includeRetired: true, limit: 1, offset: 0,
  }, !!id)
  const [editor, edit] = useState(false)
  const [notice, report] = useState('')
  const item = data?.items.find(v => v.id === id)
  const profile = data?.profiles?.find(v => v.id === id)
  const directory = returnPath !== '/console/catalog' && <PageLink to="catalog" label="资源目录" />
  const canReadFiles = item && !item.historical && !item.retired && data?.documentTargets?.includes(item.id)
  function closeDocs() {
    if (returnPath === '/console/catalog') history.back()
    else replaceQuery(q => q.delete('section'))
  }
  if (documents && item && canReadFiles) return <Documents client={client} account={account} resource={item.id} close={closeDocs} />
  return <div className={s.stack}>
    <PageHeader title={documents ? '文档与附件' : '资源详情'} actions={directory} />
    {notice && <Alert type="success" title={notice} />}
    {!id || error || data && !item ? <Alert type="warning" title="当前资源不可用或链接不明确，请重新选择资源。"
      action={id && <Button onClick={reload}>重新核对</Button>} /> :
      !item || !data ? <LoadState state="loading" /> :
      documents ? <Alert type="warning" title="当前无法查看该资源的文档。"
        action={<Button onClick={closeDocs}>关闭文档</Button>} /> : <>
      <Panel title={item.name}>
        <div className={s.stack}>
          <CopyableID value={item.id} label="复制资源编号" />
          <div className={s.actions}>
            <Status>{item.retired ? '已删除' : item.historical ? '历史摘要' : '在册'}</Status>
            <span>{item.kind === 'service' ? '服务' : kinds[item.kind] ?? item.kind} · {describe(item.owner).title} · 修订 {item.revision}</span>
            <span className={s.muted}>{item.updatedAt ? '更新于 ' + new Date(item.updatedAt).toLocaleString() : '更新时间未知'}</span>
          </div>
          {data.schema && <Labels schema={data.schema} values={profile?.values ?? []} />}
          {item.historical || item.retired ? <span>历史记录仅可查看摘要。</span> :
            <div className={s.actions}>
              {profile?.editable && <Button onClick={() => edit(true)}>设置属性</Button>}
              {canReadFiles && <Button onClick={() => navigate('/console/catalog?' +
                new URLSearchParams({ resource: item.id, section: 'documents' }))}>文档与附件</Button>}
              {data.openOwner && item.owner === 'nodes' && <NodeLink to="nodes" node={item.id} label="节点详情" />}
              {data.openOwner && item.owner === 'services' &&
                <PageLink to="services" params={{ service: item.id }} label="服务详情" />}
            </div>}
          {editor && data.schema && profile?.editable &&
            <ProfileEditor client={client} page={data} schema={data.schema} items={[item]}
              close={() => edit(false)} saved={message => { edit(false); report(message); reload() }} />}
        </div>
      </Panel>
      {!!data.related?.length && <Panel title="关联对象">
        {data.related.map(link => <Association key={link.kind + '/' + link.id + '/' + (link.environmentId ?? '')}
          link={link} resource={item.id} />)}
      </Panel>}
    </>}
  </div>
}
