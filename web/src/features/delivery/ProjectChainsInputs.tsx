import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Select } from 'antd'
import type { Client } from '../../api/client'
import type { GraphPort } from '../../api/generated'
import { sameProduct } from '../engine/artifactBuilds'
import { productLabel } from '../../api/productPorts'
import { useQuery } from '../../patterns/useQuery'
import { useAction } from '../../patterns/useAction'
import { checkoutFailure } from './Capacity'
import { RepositoryCheckout } from './RepositoryCheckout'
import { ArtifactSummary } from './ProjectChainsAttempt'
import s from '../../patterns/Fields.module.css'

type Props = {
  client: Client; projectId: string; port: GraphPort; value?: string
  inline?: boolean
  change: (v?: string) => void; busy: boolean; executable?: boolean; directory?: boolean; onlyRepository?: (id: string) => void
}

export function ProjectChainsInputs({ client, projectId, port, value, change, busy, executable, onlyRepository, inline, directory = port.name === 'workspace' }: Props) {
  const repo = port.kind === 'repository'
  const [offset, move] = useState(0)
  const [search, find] = useState('')
  const source = useQuery(client, 'repositories', { id: projectId }, repo)
  const exact = /^[A-Z2-7]{26}$/.test(search.trim()) ? search.trim() : ''
  const checkout = repo && !!source.data?.canCheckout && !!source.data.set.items.length
  const history = useQuery(client, 'repoHistory', { projectId, id: exact, offset: exact ? 0 : offset, forRun: true }, checkout)
  const locks = history.data?.items ?? []
  // Only the initial unfiltered page can provide an unambiguous suggestion.
  // Clearing a choice or refreshing the list must never select it again.
  const offered = useRef(false)
  useEffect(() => {
    if (!onlyRepository || offered.current || !history.data || busy) return
    offered.current = true
    const { items, more } = history.data
    if (!value && !search && !offset && !more && items.length === 1) onlyRepository(items[0]!.id)
  }, [onlyRepository, history.data, busy, value, search, offset])
  const found = locks.find(v => v.id === value)
  const pinned = useQuery(client, 'repoHistory', { projectId, id: value, offset: 0, forRun: true }, checkout && !!value && !!history.data && !found)
  const selection = found ?? pinned.data?.items.find(v => v.id === value)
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
  const options = repo ? (selection && !found ? [selection, ...locks] : locks).map(v => ({
    value: v.id, label: v.pins.map(p => p.alias + ' · ' + p.ref + '@' + p.commit.slice(0, 8)).join('，') + ' · ' + new Date(v.createdAt).toLocaleString() + ' · ' + v.id,
  })) : (selected && !local ? [selected, ...items] : items).filter(v =>
    (v.product.kind === 'directory' || v.product.kind === 'file') &&
    (!port.product || sameProduct(port.product, v.product)) && (!directory || v.product.kind === 'directory') && (!executable || v.executable && v.product.kind === 'file')).map(v => ({
    value: v.id, label: [productLabel(v.product), v.platform, 'v' + v.version, new Date(v.createdAt).toLocaleString(),
      ...(v.pins ?? []).map(p => p.ref + '@' + p.commit.slice(0, 8)), v.id].join(' · '),
  }))
  const error = action.error || source.error || history.error || pinned.error || artifacts.error || remote.error
  const refresh = repo ? () => { source.reload(); history.reload(); pinned.reload() } : () => { artifacts.reload(); remote.reload() }
  const locked = (id: string) => { latest.current(id); move(0); find(''); history.reload(); pinned.reload() }
  const disabled = busy || action.busy
  return <>
    <Select aria-label={'选择' + (repo ? '仓库提交' : directory ? port.name === 'workspace' ? '历史工作目录' : '目录产物' : '部署产物') + ' ' + port.name}
      showSearch={{ optionFilterProp: 'label', onSearch: find }} onOpenChange={open => { if (!open) find('') }}
      placeholder={repo ? '选择已锁定提交或拉取当前版本' : '按名称、平台、提交搜索，或粘贴完整产物编号'}
      loading={!(repo ? checkout ? history.data : source.data : artifacts.data) && !error}
      value={value} options={options ?? []} allowClear onChange={change} disabled={disabled} />
    <span className={s.muted}>{repo ? '仅列出本人在当前仓库和授权下可用的提交。' : directory ? port.name === 'workspace' ? '目录内的文件会还原到独立工作区，构建脚本从这里开始执行。' : '仅显示目录产物。' : executable && '仅显示可执行文件。'}搜索当前批次，输入完整编号可跨批次查找。</span>
    {onlyRepository && !search && !offset && !history.data?.more && locks.length === 1 && selection && found &&
      <span className={s.note}>当前仅有一个可用提交，已选中。请核对下方版本，也可拉取新提交。</span>}
    {onlyRepository && checkout && !search && !offset && history.data && !locks.length && !value &&
      <span className={s.note}>还没有可用的提交。请拉取最新提交，或按分支、标签或提交号锁定版本。</span>}
    {selection?.pins.map(v => <span key={v.alias} className={s.code}>{v.alias} · {v.ref} · {v.commit}</span>)}
    {pinned.data && !selection && <Alert type="warning" title="该锁定版本已失效或不属于当前操作人，请重新选择。" />}
    {port.product && <span>限定项目产物 · {productLabel(port.product)}</span>}
    {selected && port.product && !sameProduct(port.product, selected.product) && <Alert type="warning" title="产物与入口要求不匹配，请重新选择。" />}
    {selected && <ArtifactSummary artifact={selected} />}
    {selected && directory && selected.product.kind !== 'directory' &&
      <Alert type="warning" title="请改选目录产物。" />}
    {selected && executable && (!selected.executable || selected.product.kind !== 'file') &&
      <Alert type="warning" title="该产物无法构建镜像，请改选可执行文件。" />}
    {remote.data && !selected && <Alert type="warning" title="指定产物不存在或已清理，请重新选择。" />}
    {error && <Alert type="error" title={error} />}
    <div className={s.actions}>
      {repo && source.data?.canCheckout && !!source.data.set.items.length && <Button loading={action.busy} disabled={busy}
        onClick={() => void action.run(async () => {
          const revision = source.data!.set.revision
          const lock = await client.call('repoLock', { projectId, revision }).catch(checkoutFailure)
          locked(lock.id)
        })}>拉取并选择最新提交</Button>}
      {repo && !inline && source.data && !source.data.set.items.length &&
        <a href={'/console/projects?tab=delivery&project=' + encodeURIComponent(projectId) + '&panel=repos'} target="_blank" rel="noopener noreferrer">登记仓库</a>}
      {!exact && (!!offset || (repo ? history.data?.more : artifacts.data?.more)) && <>
        <Button size="small" disabled={disabled || !offset} onClick={() => move(offset - 50)}>上一批</Button>
        <span>第 {1 + offset / 50} 批</span>
        <Button size="small" disabled={disabled || !(repo ? history.data?.more : artifacts.data?.more)} onClick={() => move(offset + 50)}>下一批</Button>
      </>}
      <Button size="small" onClick={refresh} disabled={disabled}>刷新版本</Button>
    </div>
    {checkout && source.data && <RepositoryCheckout key={source.data.set.revision} client={client} page={source.data} busy={disabled} locked={locked} />}
  </>
}
