import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Select } from 'antd'
import type { Client } from '../../api/client'
import type { GraphPort } from '../../api/generated'
import { productLabel } from '../../api/productPorts'
import { useQuery } from '../../patterns/useQuery'
import { useAction } from '../../patterns/useAction'
import { checkoutFailure } from './Capacity'
import s from '../../patterns/Fields.module.css'

type Props = {
  client: Client; projectId: string; port: GraphPort; value?: string
  change: (v?: string) => void; busy: boolean; executable?: boolean
}

export function ProjectChainsInputs({ client, projectId, port, value, change, busy, executable }: Props) {
  const repo = port.kind === 'repository'
  const [offset, move] = useState(0)
  const source = useQuery(client, 'repositories', { id: projectId }, repo)
  const artifacts = useQuery(client, 'deliveryArtifacts', { projectId, offset }, !repo)
  const action = useAction()
  const latest = useRef(change)
  useEffect(() => {
    latest.current = change
    return () => { latest.current = () => {} }
  }, [change])
  const options = repo ? source.data?.locks.filter(v => v.revision === source.data?.set.revision).map(v => ({
    value: v.id, label: v.pins.map(p => p.alias + ' · ' + p.ref + '@' + p.commit.slice(0, 8)).join('，') + ' · ' + new Date(v.createdAt).toLocaleString(),
  })) : artifacts.data?.items.filter(v => !executable || v.executable).map(v => ({
    value: v.id, label: productLabel(v.product) + ' · ' + new Date(v.createdAt).toLocaleString() + ' · ' + v.id,
  }))
  const error = action.error || source.error || artifacts.error
  const refresh = repo ? source.reload : artifacts.reload
  const disabled = busy || action.busy
  return <>
    <Select aria-label={'选择' + (repo ? '仓库提交' : '部署产物') + ' ' + port.name} showSearch={{ optionFilterProp: 'label' }}
      placeholder={repo ? '选择已锁定提交或拉取当前版本' : '选择当前项目的历史产物'} loading={!options && !error}
      value={value} options={options ?? []} allowClear onChange={change} disabled={disabled} />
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
      {!repo && (!!offset || artifacts.data?.more) && <>
        <Button size="small" disabled={disabled || !offset} onClick={() => { move(offset - 50); change() }}>上一批</Button>
        <Button size="small" disabled={disabled || !artifacts.data?.more} onClick={() => { move(offset + 50); change() }}>下一批</Button>
      </>}
      <Button size="small" onClick={refresh} disabled={disabled}>刷新版本</Button>
    </div>
  </>
}
