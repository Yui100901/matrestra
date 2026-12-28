import { useState } from 'react'
import { Alert, Button, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { ServiceVersionReport, VersionCounts, VersionReportRow } from '../../api/generated'
import CopyableID from '../../patterns/CopyableID'
import DeploymentDetail from './DeploymentDetail'
import s from '../../patterns/Fields.module.css'

export const date = (at: number) => at ? new Date(at).toLocaleString() : '时间未知'
const states: Record<keyof VersionCounts, string> = {
  match: '一致', different: '不一致', unreachable: '不可达', unknown: '无法确认', empty: '无发布基线', stale: '已过期',
}
const labels: Record<string, string> = {
  ...states, missing: '实机未找到', stopped: '未运行', untracked: '未找到本实例的激活记录',
}
const color = (state: string) => ({
  match: 'success', different: 'error', unreachable: 'warning', stopped: 'warning', missing: 'error',
} as Record<string, string>)[state] || 'default'

function Machine({ row, label, inspect }: { row: VersionReportRow; label: string; inspect: (id: string) => void }) {
  const { file, previous } = row
  const expected = file.expected
  return <div className={s.row}>
    <div className={s.grow}>
      <div className={s.actions}>
        <strong className={s.wrap}>{label}</strong>
        <Tag color={color(row.state)}>{labels[row.state]}</Tag>
      </div>
      {file.state !== 'not_checked' && <>
        <div className={s.muted}>文件目录 · {file.platform || '平台未知'} · {date(file.checkedAt)} · {labels[file.state]}</div>
        {expected && <>
          <div className={s.actions}>
            预期版本 <CopyableID value={expected.slot} label="复制预期版本编号" />
            <Button size="small" type="link" onClick={() => inspect(expected.slot)}>查看部署</Button>
            {file.artifactId && <>发布产物 <CopyableID value={file.artifactId} label="复制已发布产物编号" /></>}
            {file.deployedAt && <span className={s.muted}>{date(file.deployedAt)}</span>}
          </div>
          <div className={s.code}>{expected.digest}</div>
        </>}
        {file.actual && <>
          <div className={s.actions}>实机版本 <CopyableID value={file.actual.slot} label="复制实机版本编号" /></div>
          <div className={s.code}>{file.actual.digest}</div>
        </>}
        {!file.actual && file.state === 'different' && <div className={s.muted}>实机版本未对应到可见的发布记录。</div>}
        {previous && <div className={s.muted}>
          上次成功读取 · {date(previous.checkedAt)} · 仅供追溯
          <div className={s.code}>{previous.actual.digest}</div>
        </div>}
      </>}
      {row.images?.map(image => <div key={image.name}>
        <div className={s.actions}>
          <span className={s.wrap}>{image.stack ? 'Compose · ' + image.stack + ' / ' + image.service : 'Docker'} · {image.name}</span>
          <Tag color={color(image.state)}>{labels[image.state]}</Tag>
          <span className={s.muted}>{image.platform} · {date(image.checkedAt)}</span>
        </div>
        <div className={s.code}>预期镜像 {image.expected}</div>
        {image.actual && <div className={s.code}>实机镜像 {image.actual}</div>}
        {image.previous && <div className={s.muted}>
          上次成功读取 · {date(image.previous.checkedAt)} · 仅供追溯
          <div className={s.code}>{image.previous.actual}</div>
        </div>}
      </div>)}
    </div>
  </div>
}

export default function VersionEvidence({ report, client, names }: {
  report: ServiceVersionReport; client: Client; names: Map<string, string>
}) {
  const [state, filter] = useState('')
  const [deployment, inspect] = useState('')
  return <>
    {report.mixed && <Alert type="warning" title="混合版本" description="不同服务器上同一组件的实测摘要不同，请核对是否正在分批发布。" />}
    <div className={s.actions}>
      <Button size="small" type={!state ? 'primary' : 'default'} onClick={() => filter('')}>全部 {report.rows.length}</Button>
      {(Object.keys(states) as (keyof VersionCounts)[]).map(key => !!report.counts[key] &&
        <Button size="small" key={key} type={state === key ? 'primary' : 'default'} onClick={() => filter(key)}>
          {states[key]} {report.counts[key]}
        </Button>)}
    </div>
    {report.counts.stale > 0 && <div className={s.muted}>过期记录显示当时的读取结果。目标、已激活版本或最新核对记录已更新。</div>}
    {report.rows.filter(row => !state || row.state === state).map(row =>
      <Machine key={row.targetId} row={row} label={names.get(row.targetId) || row.serverId} inspect={inspect} />)}
    {deployment && <DeploymentDetail client={client} target={{ projectId: report.projectId, id: deployment }} close={() => inspect('')} />}
  </>
}
