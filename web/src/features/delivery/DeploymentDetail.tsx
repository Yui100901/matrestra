import { useState } from 'react'
import { Alert, Button, Modal } from 'antd'
import type { Client } from '../../api/client'
import Sensitive from '../../patterns/Sensitive'
import { useAction } from '../../patterns/useAction'
import type { DeployBaseline, DeployRef, Deployment } from '../../api/generated'
import { useQuery } from '../../patterns/useQuery'
import { useDeliveryScope } from './Prerequisites'
import { PageLink } from '../../patterns/Navigation'
import { LoadState } from '../../ui'
import { PlanFacts, Progress } from './Plans'
import s from '../../patterns/Fields.module.css'

export function Reconcile({ client, item, reload }: { client: Client, item: Deployment, reload: () => void }) {
  const [review, inspect] = useState<Deployment>()
  const { busy, error, run } = useAction()
  const ref = { projectId: item.input.projectId, id: item.id }
  return <>
    <Button loading={busy} onClick={() => void run(async () => inspect(await client.call('deployInspect', ref)))}>核对目标</Button>
    {error && <Alert type="error" title={error} />}
    {review && !review.reconcile && <Alert type="warning" title="暂时无法核对。请刷新记录，确认作业已退出、目标仍需核对且当前账号有权连接。" />}
    {review?.reconcile && <Sensitive client={client} title="核对部署回执" danger="未切换的版本会作废。已切换的版本将核对摘要与健康记录，不会再次切换或重跑检查。"
      acknowledge={() => client.call('deployCheckReview', { ref })}
      unchanged={async () => JSON.stringify(await client.call('deployInspect', ref)) === JSON.stringify(review)}
      submit={async token => { await client.call('deployCheck', { ref, token }); reload() }} close={() => inspect(undefined)}>
      <Progress item={review} compact />
      <PlanFacts plan={review} />
      <div className={s.code}>核对成员 {review.reconcile.member} · SSH 账号 {review.reconcile.user} · 凭据 v{review.reconcile.credentialVersion}</div>
    </Sensitive>}
  </>
}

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

export default function DeploymentDetail({ client, target, expectedRun, close }: { client: Client; target: DeployRef; expectedRun?: string; close: () => void }) {
  const scope = useDeliveryScope(target.projectId)
  const valid = !!target.projectId && validDeploymentId(target.id)
  const { data, error, reload } = useQuery(client, 'deployInspect', target, valid)
  const v = data?.id === target.id && data.input.projectId === target.projectId &&
    (!expectedRun || data.runId === expectedRun) ? data : undefined
  const unavailable = !valid || !!error || !!data && !v
  return <Modal open title="部署详情" width={760} onCancel={close}
    footer={<div className={s.actions}><Button disabled={!valid} onClick={reload}>刷新详情</Button><Button onClick={close}>关闭详情</Button></div>}>
    {unavailable ? <Alert type="warning" title="无法查看该部署，请核对项目、部署编号及当前权限。" /> :
      !v ? <LoadState state="loading" /> : <div className={s.stack}>
        <Progress item={v} compact />
        {v.reconcile && <Reconcile client={client} item={v} reload={reload} />}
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
