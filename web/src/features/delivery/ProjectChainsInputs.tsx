import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Select } from 'antd'
import type { Client } from '../../api/client'
import type { GraphPort } from '../../api/generated'
import { productLabel } from '../../api/productPorts'
import { useQuery } from '../../patterns/useQuery'
import { useAction } from '../../patterns/useAction'
import { checkoutFailure } from './Capacity'
import { ArtifactSummary } from './ProjectChainsAttempt'
import s from '../../patterns/Fields.module.css'

type Props = {
  client: Client; projectId: string; port: GraphPort; value?: string
  change: (v?: string) => void; busy: boolean; executable?: boolean
}

export function ProjectChainsInputs({ client, projectId, port, value, change, busy, executable }: Props) {
  const repo = port.kind === 'repository'
  const [offset, move] = useState(0)
  const [search, find] = useState('')
  const source = useQuery(client, 'repositories', { id: projectId }, repo)
  const exact = /^[A-Z2-7]{26}$/.test(search.trim()) ? search.trim() : ''
  const artifacts = useQuery(client, 'deliveryArtifacts', exact ? { projectId, offset: 0, id: exact } : { projectId, offset }, !repo)
  const items = artifacts.data?.items ?? []
  const local = items.find(v => v.id === value)
  const remote = useQuery(client, 'deliveryArtifacts', { projectId, offset: 0, id: value },
    !repo && !!value && !!artifacts.data && !local)
  const selected = local ?? remote.data?.items.find(v => v.id === value && v.projectId === projectId)
  const action = useAction()
  const latest = useRef(change)
  useEffect(() => {
    latest.current = change
    return () => { latest.current = () => {} }
  }, [change])
  const options = repo ? source.data?.locks.filter(v => v.revision === source.data?.set.revision).map(v => ({
    value: v.id, label: v.pins.map(p => p.alias + ' · ' + p.ref + '@' + p.commit.slice(0, 8)).join('，') + ' · ' + new Date(v.createdAt).toLocaleString(),
  })) : (selected && !local ? [selected, ...items] : items).filter(v => !executable || v.executable && v.product.kind === 'file').map(v => ({
    value: v.id, label: [productLabel(v.product), v.platform, 'v' + v.version, new Date(v.createdAt).toLocaleString(),
      ...(v.pins ?? []).map(p => p.ref + '@' + p.commit.slice(0, 8)), v.id].join(' · '),
  }))
  const error = action.error || source.error || artifacts.error || remote.error
  const refresh = repo ? source.reload : () => { artifacts.reload(); remote.reload() }
  const disabled = busy || action.busy
  return <>
    <Select aria-label={'选择' + (repo ? '仓库提交' : '部署产物') + ' ' + port.name}
      showSearch={{ optionFilterProp: 'label', onSearch: find }} onOpenChange={open => { if (!open) find('') }}
      placeholder={repo ? '选择已锁定提交或拉取当前版本' : '按名称、平台、提交搜索，或粘贴完整产物编号'}
      loading={!(repo ? source.data : artifacts.data) && !error}
      value={value} options={options ?? []} allowClear onChange={change} disabled={disabled} />
    {!repo && <span className={s.muted}>{executable && '仅显示可执行文件。'}搜索当前批次，输入完整编号可跨批次查找。</span>}
    {selected && <ArtifactSummary artifact={selected} />}
    {selected && executable && (!selected.executable || selected.product.kind !== 'file') &&
      <Alert type="warning" title="该产物无法构建镜像，请改选可执行文件。" />}
    {remote.data && !selected && <Alert type="warning" title="指定产物不存在或已清理，请重新选择。" />}
    {error && <Alert type="error" title={error} />}
    <div className={s.actions}>
      {repo && source.data?.canCheckout && !!source.data.set.items.length && <Button loading={action.busy} disabled={busy}
        onClick={() => void action.run(async () => {
          const revision = source.data!.set.revision
          change()
          const lock = await client.call('repoLock', { projectId, revision }).catch(checkoutFailure)
          latest.current(lock.id)
          refresh()
        })}>拉取并选择最新提交</Button>}
      {repo && source.data && !source.data.set.items.length &&
        <a href={'/console/projects?tab=delivery&project=' + encodeURIComponent(projectId) + '&panel=repos'} target="_blank" rel="noopener noreferrer">登记仓库</a>}
      {!repo && !exact && (!!offset || artifacts.data?.more) && <>
        <Button size="small" disabled={disabled || !offset} onClick={() => move(offset - 50)}>上一批</Button>
        <span>第 {1 + offset / 50} 批</span>
        <Button size="small" disabled={disabled || !artifacts.data?.more} onClick={() => move(offset + 50)}>下一批</Button>
      </>}
      <Button size="small" onClick={refresh} disabled={disabled}>刷新版本</Button>
    </div>
  </>
}
