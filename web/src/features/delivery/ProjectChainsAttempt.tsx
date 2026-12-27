import { useState } from 'react'
import { Alert, Button } from 'antd'
import type { Client } from '../../api/client'
import { productLabel } from '../../api/productPorts'
import { useQuery } from '../../patterns/useQuery'
import { runStatus } from '../../patterns/runStatus'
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
          <div className={s.stack}>
            <strong>{v.step} · {runStatus(v.status)} · 退出码 {v.exit}</strong>
            <span>第 {v.iteration} 次 · {new Date(v.startedAt).toLocaleString()}</span>
            {v.failure && <Alert type="error" title={'产物登记失败 · ' + v.failure} />}
            {v.progress && <div>接收产物 {v.progress.completed} / {v.progress.total} · {v.progress.product}</div>}
            {v.output && <div className={s.code}>{v.output}</div>}
            {v.artifacts?.map((item, i) => <div key={item}>{v.productNames?.[i] ?? '产物'} · {item}</div>)}
            <pre className={s.wrap}>{v.log || '暂无可见日志。'}</pre>
          </div>}
      </EditorModal>)}
  </>
}

export function ProjectChainsSelection({ client, projectId, id, kind }: {
  client: Client; projectId: string; id: string; kind: string
}) {
  const repo = kind === 'repository'
  const source = useQuery(client, 'repositories', { id: projectId }, repo)
  const artifacts = useQuery(client, 'deliveryArtifacts', { projectId, offset: 0, id }, !repo)
  const lock = source.data?.locks.find(v => v.id === id)
  const artifact = artifacts.data?.items.find(v => v.id === id && v.projectId === projectId)
  if (source.error || artifacts.error) return <span role="alert">{source.error || artifacts.error}</span>
  if (!source.data && !artifacts.data) return <span>正在核对版本…</span>
  if (!lock && !artifact) return <span role="alert">版本已不可见，请返回重新选择。</span>
  return <div className={s.note}>
    {artifact && <div>{productLabel(artifact.product)} · {new Date(artifact.createdAt).toLocaleString()}</div>}
    {lock && lock.revision !== source.data?.set.revision && <span role="alert">仓库配置已变更，请重新锁定提交。</span>}
    {(lock?.pins ?? artifact?.pins ?? []).map(p => <div key={p.alias} className={s.code}>{p.alias} · {p.ref} · {p.commit}</div>)}
  </div>
}
