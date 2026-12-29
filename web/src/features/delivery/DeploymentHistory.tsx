import { useState } from 'react'
import { Alert, Button, Modal } from 'antd'
import type { Client } from '../../api/client'
import type { Deployment, DeployTarget } from '../../api/generated'
import CopyableID from '../../patterns/CopyableID'
import { shortID } from '../../patterns/identifier'
import { useQuery } from '../../patterns/useQuery'
import { LoadState } from '../../ui'
import DeploymentDetail from './DeploymentDetail'
import { AttemptStatus } from './ReleaseStatus'
import s from '../../patterns/Fields.module.css'
import css from './Delivery.module.css'

function cutover(v: Deployment) {
  if (v.status === 'review') return '回执待核对，切换结果不明'
  if (v.phase === 'confirmed' && v.after.slot === v.id) {
    if (v.reason === 'health_failed') return '已切换，健康检查未通过'
    if (v.healthy) return v.target.probe ? '已切换，健康检查通过' : '已切换，完整性核验通过'
    return '已切换，健康状态未知'
  }
  if (v.phase === 'aborted' || v.phase === 'blocked' || v.phase === 'skipped') return '未切换'
  return '尚无切换回执'
}

function entryMatches(d: Deployment, t: DeployTarget) {
  return d.input.projectId === t.projectId && d.input.targetId === t.id &&
    d.target.id === t.id && d.target.projectId === t.projectId && d.target.service === t.service &&
    d.target.machine.target === t.machine.target && d.target.machine.environment === t.machine.environment &&
    d.target.fingerprint === t.fingerprint && d.target.path === t.path
}

export default function DeploymentHistory({ client, target, close }: {
  client: Client; target: DeployTarget; close: () => void
}) {
  const [offset, page] = useState(0)
  const [selected, inspect] = useState('')
  const { projectId, id: targetId, revision } = target
  const history = useQuery(client, 'deployHistory', { projectId, targetId, revision, offset }, !selected)
  const rows = history.data?.items
  const failed = !!history.error || rows?.some(d => !entryMatches(d, target))
  if (selected) return <DeploymentDetail client={client} target={{ projectId, id: selected }} close={() => inspect('')} />
  return <Modal open width={830} title={'部署历史 · ' + target.name} onCancel={close} footer={null}>
    <div className={s.stack}>
      <div className={s.actions}>
        <span className={s.grow}>服务器 <CopyableID value={target.machine.target} label="复制服务器编号" /></span>
        <Button size="small" onClick={history.reload}>刷新历史</Button>
        {offset > 0 && <Button size="small" onClick={() => page(Math.max(0, offset - 50))}>上一页</Button>}
        {!failed && history.data?.more && <Button size="small" onClick={() => page(offset + 50)}>下一页</Button>}
      </div>
      <div className={s.muted}>仅显示此实例和目录的部署回执。健康结果取自发布当时，查看历史不会连接服务器。</div>
      {failed ? <Alert type="warning" title="无法读取部署历史，请刷新实例并核对项目和服务器授权。" /> :
        !rows ? <LoadState state="loading" /> : !rows.length ? <div>本页没有可见的部署记录。</div> :
          <div key={offset} className={css.receipts} role="region" aria-label="部署回执" tabIndex={0}>
            {rows.map(v => <article className={s.row} key={v.id} aria-label={'部署 ' + v.id}>
              <div className={s.grow}>
                <div className={s.actions}>
                  <time dateTime={new Date(v.createdAt).toISOString()}>{new Date(v.createdAt).toLocaleString()}</time>
                  <AttemptStatus value={v.status} />
                  <strong className={v.reason === 'health_failed' ? s.problem : undefined}>{cutover(v)}</strong>
                </div>
                <div className={s.actions}>
                  <span>部署 <CopyableID value={v.id} label="复制部署编号" /></span>
                  <span>原件 <CopyableID value={v.artifact.id} label="复制原件编号" /></span>
                  {v.artifact.buildId && <span>构建 <CopyableID value={v.artifact.buildId} label="复制构建编号" /></span>}
                </div>
                <div className={s.code}>版本槽　<span title={v.before.slot}>{shortID(v.before.slot) || '无'}</span> → {' '}
                  <span title={v.after.slot}>{v.status === 'review' ? '待核对' : shortID(v.after.slot) || '未记录'}</span></div>
              </div>
              <Button size="small" onClick={() => inspect(v.id)}>查看回执</Button>
            </article>)}
          </div>}
    </div>
  </Modal>
}
