import { useState } from 'react'
import { Alert, Button, Select, Typography } from 'antd'
import type { Client } from '../../api/client'
import type { ContainerHost, ImageProductVersion } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { PageLink } from '../../patterns/Navigation'
import { imageProductPin, versionSource } from './imageProducts'
import s from '../../patterns/Fields.module.css'

type Base = { client: Client; projectId: string }
type Target = { source: 'local' | 'pull'; digest: string }
export function ImageProductSelect({ client, projectId, value, change, disabled, required }: Base & {
  value?: string; change: (value?: string) => void; disabled?: boolean; required?: boolean
}) {
  const { data, reload, error } = useQuery(client, 'deliveryProductDefinitions', { id: projectId })
  const options = data?.items.filter(v => v.product.kind === 'image').map(v => ({
    label: v.product.name + ' · 修订 ' + v.revision, value: imageProductPin(v.product.name, v.revision),
  }))
  return <div className={s.field}>
    <span>登记镜像产物{required ? ' · 必填' : ' · 可选'}</span>
    <Select aria-label="登记镜像产物" value={value} options={options || []} allowClear showSearch={{ optionFilterProp: 'label' }}
      disabled={disabled} loading={!data && !error} placeholder="选择已登记的镜像定义" onChange={v => change(v || undefined)} />
    {value && data && !options?.some(v => v.value === value) && <span role="alert">镜像定义已变化，请重新选择。</span>}
    {error && <span className={s.problem}>{error}</span>}
    <div className={s.actions}>
      <PageLink to="projects" params={{ project: projectId, tab: 'delivery', panel: 'artifacts' }} label="管理项目镜像定义" newTab />
      <Button size="small" disabled={disabled} onClick={reload}>刷新镜像定义</Button>
    </div>
  </div>
}

type HistoryProps = Base & {
  name?: string; id?: string; target?: ContainerHost; allowRegistry?: boolean; disabled?: boolean
  choose?: (source: Target, item: ImageProductVersion) => void
}
export function ImageVersions({ client, projectId, name, id, target, allowRegistry, choose, disabled }: HistoryProps) {
  const [offset, page] = useState(0)
  const { data, error, reload } = useQuery(client, 'imageProductVersions', { projectId, name, id, offset })
  return <div className={s.stack}>
    {error && <Alert type="error" title={error} action={<Button onClick={reload}>重新读取</Button>} />}
    {!error && !data && <span>正在读取镜像版本…</span>}
    {data && !data.items.length && <div>没有当前可见的镜像版本。请核对项目、执行图和原构建服务器的访问权限。</div>}
    {data?.items.map(item => {
      const source = target && versionSource(item, target, allowRegistry)
      return <div key={item.id} className={s.note}>
        <div className={s.row}><strong>{item.name} · {new Date(item.createdAt).toLocaleString()}</strong>
          <span>{item.host.name} · {item.host.platform} · {item.bytes.toLocaleString()} 字节</span></div>
        <div className={s.code}>本机镜像 · <Typography.Text copyable>{item.image}</Typography.Text></div>
        {item.manifest && <div className={s.code}>私库副本 · <Typography.Text copyable>{item.host.registry + '@' + item.manifest}</Typography.Text></div>}
        <div className={s.actions}>
          <PageLink to="projects" params={{ project: projectId, tab: 'delivery', panel: 'chains', chain: item.graph.id, run: item.runId, version: String(item.graph.version) }}
            label={'来源运行 · ' + item.runId.slice(0, 8)} newTab />
          {choose ? source ? <Button size="small" disabled={disabled} onClick={() => choose(source, item)}>
            {source.source === 'local' ? '使用本机镜像' : '使用私库副本'}</Button> :
            <span>{target ? '当前服务器没有可直接复用的同平台来源。可先从镜像管理转交。' : '先选择 Docker 服务器。'}</span> :
            <PageLink to="projects" params={{ project: projectId, tab: 'delivery', panel: 'chains', recipe: 'DEPLOY_IMAGE', imageVersion: item.id }}
              label="用此版本新建执行链" newTab />}
        </div>
      </div>
    })}
    {!id && (offset > 0 || data?.more) && <div className={s.actions}>
      <Button size="small" disabled={!offset} onClick={() => page(offset - 50)}>上一页</Button>
      <Button size="small" disabled={!data?.more} onClick={() => page(offset + 50)}>下一页</Button>
    </div>}
    <span className={s.muted}>版本记录保存构建时核对的镜像 ID 和可选私库摘要。运行时再检查所选来源。</span>
  </div>
}
