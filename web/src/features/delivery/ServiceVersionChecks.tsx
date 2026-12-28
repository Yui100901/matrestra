import { useState } from 'react'
import { Alert, Button, Modal, Popconfirm, Select } from 'antd'
import type { Client } from '../../api/client'
import type { DeployTarget, ProjectDetail, ProjectService } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { LoadState } from '../../ui'
import { machines } from './machines'
import VersionEvidence, { date } from './VersionEvidence'
import s from '../../patterns/Fields.module.css'

type Props = {
  client: Client
  service: ProjectService
  detail: ProjectDetail
  targets: DeployTarget[]
  environment?: string
  sourceTarget?: string
  canExecute: boolean
  canDeploy: boolean
  close: () => void
}

function Checks({ client, service, detail, targets, environment, sourceTarget, canDeploy, canExecute, action }:
  Props & { environment: string; action: ReturnType<typeof useAction> }) {
  const { run, error, busy } = action
  const refs = new Map(machines(detail).map(m => [m.value, m.label]))
  const names = new Map(targets.map(t => [t.id, [refs.get(t.machine.reference) || t.machine.target, t.name].join(' · ')]))
  const allowed = targets.filter(t => t.stage === 'production' ? canExecute : t.stage === 'test' && canDeploy)
  const all = [...new Map(allowed.map(t => [t.machine.target, t.id])).values()]
  const ambiguous = all.length !== allowed.length
  const [selection, select] = useState<string[]>(() => all.length > 100 || ambiguous ? [] : all)
  const [offset, page] = useState(0)
  const [chosen, show] = useState('')
  const scope = { projectId: service.projectId, service: service.service, environment }
  const reportScope = sourceTarget ? { ...scope, targetId: sourceTarget } : scope
  const history = useQuery(client, 'serviceVersionReports', { ...reportScope, offset })
  const items = history.data?.items
  const id = items?.find(item => item.id === chosen)?.id || items?.[0]?.id || ''
  const current = useQuery(client, 'serviceVersionReport', { ...reportScope, id }, !!id)
  const selected = allowed.filter(t => selection.includes(t.id))
  const servers = new Set(selected.map(t => t.machine.target))

  function refresh(id = '') {
    page(0)
    show(id)
    history.reload()
    current.reload()
  }
  const check = () => run(async () => {
    let id = ''
    try {
      const result = await client.call('serviceVersionCheckBatch', {
        ...scope, targets: selected.map(t => ({ targetId: t.id, revision: t.revision, serverId: t.machine.target })),
      })
      id = result.id
    } finally {
      refresh(id)
    }
  })
  const remove = () => run(async () => {
    try {
      await client.call('serviceVersionReportRemove', { ...reportScope, id })
    } finally {
      refresh()
    }
  })

  return <>
    {sourceTarget && <div className={s.note}>已定位到 {names.get(sourceTarget)}。仅核对此目标，历史报告仅显示这台服务器的结果。</div>}
    {allowed.length ? <div className={s.actions}>
      {!sourceTarget && <Select className={s.grow} mode="multiple" aria-label="核对服务器" maxTagCount={2} maxCount={100} allowClear
        value={selection} disabled={busy} placeholder="选择服务器" onChange={select}
        options={targets.map(t => ({
          label: names.get(t.id), value: t.id, disabled: !allowed.includes(t) ||
            (!selection.includes(t.id) && servers.has(t.machine.target)),
        }))} />}
      {!sourceTarget && all.length <= 100 && !ambiguous && <Button disabled={busy} onClick={() => select(all)}>全选</Button>}
      <Button loading={busy} type="primary" disabled={!selected.length || servers.size !== selected.length}
        onClick={() => void check()}>核对实机版本 · {selected.length} 台</Button>
    </div> : <div className={s.note}>当前仅可查看历史报告。发起核对需要对应环境的测试部署或生产执行权限。</div>}
    {all.length > 100 && <div className={s.muted}>单次最多核对 100 台服务器。</div>}
    {ambiguous && <div className={s.muted}>同一服务器绑定了多个目标，请为每台服务器选择一个目标。</div>}
    {error && <Alert type="error" title={error} description="请核对目标版本、授权和连接，部署期间需等待完成后重试。" />}
    <div className={s.actions}>
      <strong>核对报告</strong>
      {!!items?.length && <Select className={s.grow} aria-label="历史核对报告" value={id} onChange={show} disabled={busy}
        options={items.map(item => ({ value: item.id, label: [date(item.finishedAt),
          Object.values(item.counts).reduce((a, b) => a + b, 0) + ' 台', item.mixed && '混合版本', item.id.slice(-6)].filter(Boolean).join(' · ') }))} />}
      {offset > 0 && <Button size="small" disabled={busy} onClick={() => page(offset - 20)}>上一页</Button>}
      {history.data?.more && <Button size="small" disabled={busy} onClick={() => page(offset + 20)}>下一页</Button>}
      <Button size="small" disabled={busy} onClick={() => refresh()}>刷新报告</Button>
      {current.data?.canRemove && <Popconfirm title="移除这份核对报告？" description="只移除报告，服务器和已发布版本不受影响。"
        okText="确认移除" cancelText="取消" onConfirm={remove}>
        <Button disabled={busy} size="small" danger>移除报告</Button>
      </Popconfirm>}
    </div>
    {history.error || current.error ? <Alert type="error" title={history.error || current.error} /> :
      current.data ? <VersionEvidence key={id} client={client} report={current.data} names={names} /> :
        items && !items.length ? <div className={s.muted}>暂无可见的核对报告。</div> : <LoadState state="loading" />}
  </>
}

export default function ServiceVersionChecks(props: Props) {
  const { detail, targets, service, close } = props
  const environments = [...new Set(targets.map(t => t.machine.environment))]
  const [env, choose] = useState(props.environment || (environments.length === 1 ? environments[0] : undefined))
  const action = useAction()
  const scoped = targets.filter(t => t.machine.environment === env)
  return <Modal open width={870} title={service.name + ' · 实机版本核对'} onCancel={close} footer={null}
    keyboard={!action.busy} closable={!action.busy} maskClosable={!action.busy}>
    <div className={s.stack}>
      <div className={s.actions}>环境
        <Select aria-label="核对环境" className={s.grow} value={env} disabled={action.busy || !!props.sourceTarget} placeholder="选择环境"
          options={[...new Set([...(props.environment ? [props.environment] : []), ...environments])].map(value =>
            ({ value, label: detail.environments.find(v => v.id === value)?.name || value }))}
          onChange={value => { action.clear(); choose(value) }} />
      </div>
      <div className={s.muted}>按已激活版本核对部署目录。已授权的受管容器会读取当前镜像。全程只读，不重启服务。</div>
      {env && (scoped.length ? <Checks {...props} key={env + scoped.map(t => t.id + '@' + t.revision).join('/')}
        action={action} targets={scoped} environment={env} /> : <div className={s.note}>当前环境没有可见的服务器。</div>)}
    </div>
  </Modal>
}
