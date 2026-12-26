import { useState } from 'react'
import { Alert, Button } from 'antd'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import CopyableID from '../../patterns/CopyableID'
import { targetParam } from '../../patterns/targetParam'
import { useQuery } from '../../patterns/useQuery'
import { describe } from '../account/moduleGuide'
import type { Context } from '../account/Workspace'
import Catalog from './Catalog'
import { Labels, ProfileEditor } from './CatalogFields'
import Documents from './Documents'
import { kinds } from './labels'
import s from '../../patterns/Fields.module.css'

export default function CatalogEntry(props: Context) {
  const { params } = useNavigation()
  const id = targetParam(params, 'resource')
  return id === undefined ? <Catalog {...props} /> : <ResourceDetail key={id} {...props} id={id} />
}

function ResourceDetail({ client, account, id }: Context & { id: string | null }) {
  const { data, reload, error } = useQuery(client, 'catalogSearch', {
    id: id ?? '', keyword: '', kind: '', includeRetired: true, limit: 1, offset: 0,
  }, !!id)
  const [editor, edit] = useState<'profile' | 'documents'>()
  const item = data?.items.find(v => v.id === id)
  const profile = data?.profiles?.find(v => v.id === id)
  return <div className={s.stack}>
    <PageHeader title="资源详情" actions={<PageLink to="catalog" label="资源目录" />} />
    {!id || error || data && !item ? <Alert type="warning" title="当前资源不可用或链接不明确，请重新选择资源。"
      action={id && <Button onClick={reload}>重新核对</Button>} /> :
      !item || !data ? <LoadState state="loading" /> : <Panel title={item.name}>
        <div className={s.stack}>
          <CopyableID value={item.id} label="复制资源编号" />
          <div className={s.actions}>
            <Status>{item.retired ? '已删除' : item.historical ? '历史摘要' : '在册'}</Status>
            <span>{item.kind === 'service' ? '服务' : kinds[item.kind] ?? item.kind} · {describe(item.owner).title} · 修订 {item.revision}</span>
          </div>
          {data.schema && <Labels schema={data.schema} values={profile?.values ?? []} />}
          {item.historical || item.retired ? <span>历史记录仅可查看摘要。</span> :
            <div className={s.actions}>
              {profile?.editable && <Button onClick={() => edit('profile')}>设置属性</Button>}
              {data.documentTargets?.includes(item.id) && <Button onClick={() => edit('documents')}>文档与附件</Button>}
            </div>}
          {editor === 'profile' && data.schema && profile?.editable &&
            <ProfileEditor client={client} page={data} schema={data.schema} items={[item]}
              close={() => edit(undefined)} saved={() => { edit(undefined); reload() }} />}
          {editor === 'documents' && data.documentTargets?.includes(item.id) &&
            <Documents client={client} account={account} resource={item.id} close={() => edit(undefined)} />}
        </div>
      </Panel>}
  </div>
}
