import { useEffect, useState } from 'react'
import { Alert, Button } from 'antd'
import type { Client } from '../../api/client'
import type { DeployRetryPreview, GraphRun, StepAttempt } from '../../api/generated'
import { productLabel } from '../../api/productPorts'
import { PageLink } from '../../patterns/Navigation'
import Sensitive from '../../patterns/Sensitive'
import { runStatus } from '../../patterns/runStatus'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import type { ChainScope } from './ProjectScope'
import { matchesRetry, retryFailure, retrySource } from './retry'
import s from '../../patterns/Fields.module.css'

type Props = {
  client: Client
  project: ChainScope
  run: GraphRun
  attempt: StepAttempt
  current: boolean
  target?: string
  started: (operation: string, next: GraphRun) => void
}

export default function RetryDeployment({ client, project, run, attempt, current, target, started }: Props) {
  const action = useAction()
  const [preview, show] = useState<DeployRetryPreview>()
  const ref = { runId: run.id, operation: attempt.operation }
  const id = attempt.retryRunId
  const child = useQuery(client, 'graphProgress', { id: id ?? '' }, !!id)
  const batch = run.source === retrySource ? run.parent : run.id
  const result = child.data?.run
  const linked = result && result.id === id && result.source === retrySource && result.graphId === run.graphId &&
    result.version === run.version && result.parent === batch && child.data?.retryOf?.operation === ref.operation &&
    child.data?.retryOf?.runId === ref.runId ? result : undefined
  useEffect(() => {
    if (linked?.status !== 'running') return
    const timer = window.setTimeout(child.reload, 2000)
    return () => window.clearTimeout(timer)
  }, [linked])
  if (id) return <div className={s.actions}>
    {linked && <span>补发{runStatus(linked.status)}</span>}
    <PageLink to="projects" newTab label="查看补发运行" params={{ project: project.id, tab: 'delivery', panel: 'chains',
      chain: run.graphId, version: String(run.version), run: id }} />
  </div>
  if (!retryFailure(run, attempt) || !project.canReadArtifacts) return null
  if (!current) return <span className={s.muted}>执行链已发布新版本，请按新版本重新核对目标。</span>
  if (project.loading) return null
  const machine = project.targets.find(v => v.id + '@' + v.revision === target)
  if (!machine) return <span className={s.muted}>原目标已变更或不可见，请重新核对部署服务。</span>
  if (machine.stage === 'production' ? !project.canExecute : !project.canDeploy) return null

  async function inspect() {
    const p = await client.call('graphRetryPreview', ref)
    if (!matchesRetry(p, project.id, run, attempt) || p.previous.target.id + '@' + p.previous.target.revision !== target)
      throw new Error('原部署与当前选择不一致。')
    show(p)
  }
  const d = preview?.previous
  return <>
    <Button size="small" loading={action.busy} onClick={() => void action.run(inspect)}>仅重试该机</Button>
    {action.error && <Alert type="warning" title="暂时无法补发" description={action.error +
      '。请刷新原批次并核对部署回执、权限和当前版本。目标或配置已变更时，请用原产物重新配置部署。'} />}
    {preview && d && <Sensitive client={client} title="核对单机补发"
      danger={'仅向下方' + (d.target.stage === 'production' ? '生产' : '测试') + '服务器重新传送并切换原产物。不会重新构建、启动其他机器或继续后续批次。'}
      acknowledge={() => client.call('graphRetryReview', ref)}
      unchanged={async () => JSON.stringify(await client.call('graphRetryPreview', ref)) === JSON.stringify(preview)}
      close={() => show(undefined)}
      submit={async token => {
        const next = await client.call('graphRetryDeploy', { ref, token })
        if (next.parent !== preview.batch || next.graphId !== run.graphId || next.version !== run.version ||
          next.source !== retrySource) throw new Error('请刷新原批次核对补发结果。')
        started(ref.operation, next)
      }}>
      <div className={s.stack}>
        <strong>{d.target.name} · {project.machineName(d.target.machine)}</strong>
        <div>{d.target.service} · 环境 {d.target.machine.environment}{d.runAs && ' · 执行用户 ' + d.runAs}</div>
        <div className={s.code}>{d.target.machine.target} · {d.target.path}</div>
        <div>执行链 v{preview.version} · {preview.node} · 目标修订 {d.target.revision} · 凭据 v{d.target.credentialVersion}</div>
        <div className={s.code}>批次 {preview.batch}</div>
        <div className={s.code}>原部署 {d.id}</div>
        <div>{d.phase === 'confirmed' ? '上次已切换，健康检查失败。请先排查服务异常。' : '上次已确认未切换。'}</div>
        <div className={s.code}>预期当前版本 {d.after.slot || '尚未部署'}</div>
        <div className={s.code}>{productLabel(d.artifact.product)} · {d.artifact.platform} · {d.artifact.id}</div>
        <div className={s.code}>摘要 {d.artifact.digest}</div>
        {(d.artifact.pins ?? []).map(pin => <div key={pin.alias} className={s.code}>{pin.alias} · {pin.ref} · {pin.commit}</div>)}
        <span>执行前会重新读取实机版本，变化时停止补发。</span>
      </div>
    </Sensitive>}
  </>
}
