import { useState } from 'react'
import { Alert, Button } from 'antd'
import type { Client } from '../../api/client'
import type { Artifact } from '../../api/generated'
import type { ResourceSelection } from '../engine/projectPlan'
import { PageLink, useNavigation } from '../../patterns/Navigation'
import CopyableID from '../../patterns/CopyableID'
import { sameProduct } from '../engine/artifactBuilds'
import { productLabel, wholeWorkspace } from '../../api/productPorts'
import { excludedWorkspace, WorkspaceArchive } from './WorkspaceArchive'
import { useQuery } from '../../patterns/useQuery'
import { BuildRecord } from './BuildRecord'
import EditorModal from '../../patterns/EditorModal'
import DeploymentDetail from './DeploymentDetail'
import s from '../../patterns/Fields.module.css'

export function ProjectChainsAttempt({ client, projectId, id, run, build, iteration }: {
  client: Client; projectId: string; id: string; run: string; build: boolean; iteration: number
}) {
  const { params, replaceQuery } = useNavigation()
  // This component exists only for an attempt contained in the authorized
  // run and its actual version. A URL alone must never trigger a log read.
  const pinned = params.get('project') === projectId && params.get('run') === run && params.get('attempt') === id
  const [open, show] = useState(pinned)
  function close() {
    show(false)
    if (pinned) replaceQuery(q => q.delete('attempt'))
  }
  const ref = { projectId, id }
  const result = useQuery(client, 'deliveryBuildDetail', ref, open && build)
  const v = result.data
  return <>
    <Button size="small" onClick={() => show(true)}>{build ? '查看构建日志' : '查看部署详情'} · 第 {iteration} 次</Button>
    {open && (!build ? <DeploymentDetail client={client} target={ref} expectedRun={run} close={close} /> :
      <EditorModal title="构建日志" onCancel={close}
        footer={<div className={s.actions}><Button onClick={result.reload}>刷新日志</Button><Button onClick={close}>关闭日志</Button></div>}>
        {result.error ? <Alert type="warning" title={result.error} description="若构建在执行前被拒绝，请核对步骤失败原因和服务器授权。" /> :
          !v ? '正在读取…' : v.id !== id || v.projectId !== projectId || v.runId !== run || v.iteration !== iteration ? '构建与本次运行不匹配。' :
          <BuildRecord v={v} expand />}
      </EditorModal>)}
  </>
}

export function ArtifactSummary({ artifact, rearchive }: { artifact: Artifact; rearchive?: boolean }) {
  return <div className={s.note}>
    <strong>{productLabel(artifact.product)} · {artifact.platform}{artifact.executable && ' · 可执行'}</strong>
    <div>{artifact.bytes.toLocaleString()} 字节 · {new Date(artifact.createdAt).toLocaleString()}</div>
    <WorkspaceArchive artifact={artifact} rearchive={rearchive} />
    {artifact.workspaceArtifact && <div>工作目录来源 <CopyableID value={artifact.workspaceArtifact} label="复制工作目录原件编号" /></div>}
    <div>产物 <CopyableID value={artifact.id} label="复制产物编号" /></div>
    <div>摘要 <CopyableID value={artifact.digest} label="复制产物摘要" /></div>
    {(artifact.pins ?? []).map(p => <div key={p.alias} className={s.code}>{p.alias} · {p.ref} · {p.commit}</div>)}
    <PageLink to="engine" newTab params={{ graph: artifact.graphId, run: artifact.runId, version: String(artifact.version) }}
      label={'查看构建来源 · v' + artifact.version + ' · ' + artifact.step} />
  </div>
}

export async function verifySelections(client: Client, projectId: string, items: ResourceSelection[]) {
  const rows = []
  let blocked = false
  for (const { kind, id, labels, executable, directory, platforms, products } of items) {
    const lock = kind === 'repository' ? (await client.call('repoHistory', { projectId, offset: 0, id, forRun: true }))
      .items.find(v => v.id === id && v.projectId === projectId) : undefined
    const artifact = kind === 'artifact' ? (await client.call('deliveryArtifacts', { projectId, offset: 0, id }))
      .items.find(v => v.id === id && v.projectId === projectId) : undefined
    let issue = ''
    let rearchive = false
    if (kind === 'artifact' && !artifact) issue = '产物不可见或已清理，请返回重新选择。'
    else if (artifact && products?.some(p => !sameProduct(p, artifact.product))) issue = '产物与入口限定的名称、类型或路径不匹配。'
    else if (artifact && directory && artifact.product.kind !== 'directory') issue = '需要目录产物。'
    else if (artifact && executable && (!artifact.executable || artifact.product.kind !== 'file')) issue = '构建镜像需要可执行文件。'
    else if (artifact && platforms.some(p => p !== artifact.platform)) issue = '产物与镜像构建服务器平台不符，请选择 ' + platforms.join('、') + ' 的产物。'
    else if (kind === 'repository' && !lock) issue = '仓库版本已变化或不属于当前操作人，请重新锁定提交。'
    if (!issue && artifact && wholeWorkspace([artifact.product])) {
      // Manual preflight. Re-read the original under the current project grant
      // before offering an old workspace to the build or deployment.
      const checked = await client.call('deliveryVerify', { projectId, id })
      if (checked.id !== id || checked.projectId !== projectId || checked.digest !== artifact.digest ||
        !sameProduct(checked.product, artifact.product)) issue = '工作目录登记已变化，请重新选择。'
      else if (!checked.valid) {
        issue = checked.invalidReason === 'workspace_excluded' ? excludedWorkspace : '工作目录原件未通过完整性验证，请重新归档。'
        rearchive = true
      }
    }
    if (issue) blocked = true
    rows.push(<div className={s.note} key={kind + '/' + id}>
      <strong>{directory ? platforms.length ? '历史目录产物' : '历史工作目录' : kind === 'artifact' ? '历史产物' : '锁定提交'} · {labels.join('、')}</strong>
      {artifact && <ArtifactSummary artifact={artifact} rearchive={rearchive} />}
      {lock?.pins.map(p => <div key={p.alias} className={s.code}>{p.alias} · {p.ref} · {p.commit}</div>)}
      {issue && <Alert type="error" title={issue} />}
    </div>)
  }
  return { blocked, rows }
}
