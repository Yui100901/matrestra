import { Alert, Button, Modal } from 'antd'
import type { Client } from '../../api/client'
import type { DeployBaseline, DeployRef } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { useDeliveryScope } from './Prerequisites'
import { PageLink } from '../../patterns/Navigation'
import { LoadState } from '../../ui'
import { PlanFacts, Progress } from './Plans'
import s from '../../patterns/Fields.module.css'

function Baseline({ value, title }: { value: DeployBaseline; title: string }) {
  return <div className={s.note}>
    <strong>{title}</strong>
    <div>平台 {value.platform || '未记录'} · 类型 {value.kind || '未记录'}</div>
    <div className={s.code}>版本槽 {value.slot || '无'}</div>
    <div className={s.code}>摘要 {value.digest || '无'}</div>
    <div>可执行 {value.kind ? value.executable ? '是' : '否' : '未记录'}</div>
  </div>
}

export function validDeploymentId(value: string) {
  return /^[A-Za-z0-9_.:-]{1,128}$/.test(value)
}

export default function DeploymentDetail({ client, target, close }: { client: Client; target: DeployRef; close: () => void }) {
  const scope = useDeliveryScope(target.projectId)
  const valid = !!target.projectId && validDeploymentId(target.id)
  const { data, error, reload } = useQuery(client, 'deployInspect', target, valid)
  const v = data?.id === target.id && data.input.projectId === target.projectId ? data : undefined
  const unavailable = !valid || !!error || !!data && !v
  return <Modal open title="部署详情" width={760} onCancel={close}
    footer={<div className={s.actions}><Button disabled={!valid} onClick={reload}>刷新详情</Button><Button onClick={close}>关闭详情</Button></div>}>
    {unavailable ? <Alert type="warning" title="无法查看该部署，请核对项目、部署编号及当前权限。" /> :
      !v ? <LoadState state="loading" /> : <div className={s.stack}>
        <Progress item={v} compact />
        <div className={s.fields}>
          <Baseline title="部署前基线" value={v.before} />
          <Baseline title="部署后基线" value={v.after} />
        </div>
        <div>核验结果 · {v.healthy ? (v.target.probe ? '健康检查通过' : '完整性核验通过') :
          ['running', 'pending', 'review'].includes(v.status) ? '待确认' : '未通过或未完成'}
          <div>{v.finishedAt ? '完成于 ' + new Date(v.finishedAt).toLocaleString() : '尚无完成回执'}</div>
        </div>
        <PlanFacts plan={v} />
        <div className={s.code}>构建 {v.artifact.buildId || '未关联'} · 目标节点 {v.target.machine.target} · 操作成员 {v.member}</div>
        <div className={s.actions}>
          {v.artifact.buildId && <PageLink to="delivery" label="关联构建" params={{ ...scope, panel: 'builds', build: v.artifact.buildId }} />}
          {v.artifact.graphId && v.artifact.runId && <PageLink to="engine" label="产物来源运行" params={{ graph: v.artifact.graphId, run: v.artifact.runId }} />}
        </div>
      </div>}
  </Modal>
}
