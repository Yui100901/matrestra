import { useState } from 'react'
import { Alert, Button } from 'antd'
import type { Client } from '../../api/client'
import type { Artifact } from '../../api/generated'
import type { ResourceSelection } from '../engine/projectPlan'
import { PageLink } from '../../patterns/Navigation'
import CopyableID from '../../patterns/CopyableID'
import { productLabel } from '../../api/productPorts'
import { useQuery } from '../../patterns/useQuery'
import { BuildRecord } from './BuildRecord'
import EditorModal from '../../patterns/EditorModal'
import DeploymentDetail from './DeploymentDetail'
import s from '../../patterns/Fields.module.css'

export function ProjectChainsAttempt({ client, projectId, id, run, build, iteration }: {
  client: Client; projectId: string; id: string; run: string; build: boolean; iteration: number
}) {
  const [open, show] = useState(false)
  const ref = { projectId, id }
  const result = useQuery(client, 'deliveryBuildDetail', ref, open && build)
  const v = result.data
  return <>
    <Button size="small" onClick={() => show(true)}>{build ? '查看构建日志' : '查看部署详情'} · 第 {iteration} 次</Button>
    {open && (!build ? <DeploymentDetail client={client} target={ref} close={() => show(false)} /> :
      <EditorModal title="构建日志" onCancel={() => show(false)}
        footer={<div className={s.actions}><Button onClick={result.reload}>刷新日志</Button><Button onClick={() => show(false)}>关闭日志</Button></div>}>
        {result.error ? <Alert type="warning" title={result.error} description="若构建在执行前被拒绝，请核对步骤失败原因和服务器授权。" /> :
          !v ? '正在读取…' : v.id !== id || v.projectId !== projectId || v.runId !== run ? '构建与本次运行不匹配。' :
          <BuildRecord v={v} expand />}
      </EditorModal>)}
  </>
}

export function ArtifactSummary({ artifact }: { artifact: Artifact }) {
  return <div className={s.note}>
    <strong>{productLabel(artifact.product)} · {artifact.platform}{artifact.executable && ' · 可执行'}</strong>
    <div>{artifact.bytes.toLocaleString()} 字节 · {new Date(artifact.createdAt).toLocaleString()}</div>
    <div>产物 <CopyableID value={artifact.id} label="复制产物编号" /></div>
    <div>摘要 <CopyableID value={artifact.digest} label="复制产物摘要" /></div>
    {(artifact.pins ?? []).map(p => <div key={p.alias} className={s.code}>{p.alias} · {p.ref} · {p.commit}</div>)}
    <PageLink to="engine" newTab params={{ graph: artifact.graphId, run: artifact.runId, version: String(artifact.version) }}
      label={'查看构建来源 · v' + artifact.version + ' · ' + artifact.step} />
  </div>
}

export async function verifySelections(client: Client, projectId: string, items: ResourceSelection[]) {
  const source = items.some(v => v.kind === 'repository') ? await client.call('repositories', { id: projectId }) : undefined
  const rows = []
  let blocked = false
  for (const { kind, id, labels, executable, platforms } of items) {
    const lock = kind === 'repository' ? source?.locks.find(v => v.id === id) : undefined
    const artifact = kind === 'artifact' ? (await client.call('deliveryArtifacts', { projectId, offset: 0, id }))
      .items.find(v => v.id === id && v.projectId === projectId) : undefined
    let issue = ''
    if (kind === 'artifact' && !artifact) issue = '产物不可见或已清理，请返回重新选择。'
    else if (artifact && executable && (!artifact.executable || artifact.product.kind !== 'file')) issue = '构建镜像需要可执行文件。'
    else if (artifact && platforms.some(p => p !== artifact.platform)) issue = '产物与镜像构建服务器平台不符，请选择 ' + platforms.join('、') + ' 的产物。'
    else if (lock && lock.revision !== source?.set.revision) issue = '仓库配置已变更，请重新锁定提交。'
    if (issue) blocked = true
    rows.push(<div className={s.note} key={kind + '/' + id}>
      <strong>{kind === 'artifact' ? '历史产物' : '锁定提交'} · {labels.join('、')}</strong>
      {artifact && <ArtifactSummary artifact={artifact} />}
      {lock?.pins.map(p => <div key={p.alias} className={s.code}>{p.alias} · {p.ref} · {p.commit}</div>)}
      {kind === 'repository' && !lock && <Alert type="warning" title="该编号不在最近 50 条锁定记录中。运行时将再次校验仓库版本和权限。" />}
      {issue && <Alert type="error" title={issue} />}
    </div>)
  }
  return { blocked, rows }
}
