import { Alert, Button, Tag } from 'antd'
import type { BuildResult, Project } from '../../api/generated'
import type { Client } from '../../api/client'
import { capacityMessage } from './Capacity'
import { useQuery } from '../../patterns/useQuery'
import CopyableID from '../../patterns/CopyableID'
import { PageLink } from '../../patterns/Navigation'
import { LoadState, Panel } from '../../ui'
import { ProjectLink } from './ProjectLink'
import s from '../../patterns/Fields.module.css'

const labels: Record<string, string> = { success: '成功', failed: '失败', timeout: '超时', review: '尚未确认' }
const productErrors: Record<string, string> = {
  product_full: '构建机临时盘或配额不足。请在构建机释放空间，核对脚本副作用后再运行。',
  product_capture: '构建机无法收集输出。请检查产物相对路径、类型、链接和读取权限后再运行。',
  product_stream: '产物传输中断或校验不一致，未登记本次产物。请检查连接并核对构建结果后重试。',
  product_store: '平台写入产物失败。请检查平台数据盘空间与写入权限后重试。',
  product_access: '接收期间权限或目标版本有变化。请核对授权与配置后重试。',
}

export function BuildRecord({ v, expand = false }: { v: BuildResult; expand?: boolean }) {
  return <div className={s.row}>
    <div className={s.grow}>
      <Tag>{labels[v.status] ?? v.status}</Tag><strong>{v.step} · 第 {v.iteration} 次</strong>　{new Date(v.startedAt).toLocaleString()}
      <div>运行 <CopyableID value={v.runId} label="复制运行编号" /> · 任务 <CopyableID value={v.id} label="复制任务编号" /></div>
      <div>配置 <CopyableID value={v.profileId} label="复制配置编号" /> v{v.profileRevision} · {v.source} · 退出码 {v.exit}</div>
      {v.progress && <div>产物接收 · 已校验 {v.progress.completed} / {v.progress.total} 项 · {v.progress.received.toLocaleString('zh-CN')} 字节（含清单） · {v.progress.product}</div>}
      {v.failure && <Alert type="error" title={productErrors[v.failure] ?? '未能完成产物登记，请核对构建记录。'} />}
      {v.capacity && <Alert type="info" title="历史构建记录" description={capacityMessage(v.capacity)} />}
      {v.artifacts?.map((id, i) => <div key={id}>{v.productNames?.[i] ?? (i ? '次产物' : '主产物')} <CopyableID value={id} label="复制产物编号" />
        <PageLink to="projects" params={{ project: v.projectId, tab: 'delivery', panel: 'artifacts', artifact: id }} label="查看产物" newTab /></div>)}
      {v.workspaceArtifact && <div>工作目录来源 <CopyableID value={v.workspaceArtifact} label="复制工作目录原件编号" /></div>}
      {v.repository && <div>仓库锁 <CopyableID value={v.repository} label="复制仓库锁定编号" /></div>}
      {v.status === 'review' && <span>执行中或回执未确认，核对实际副作用后再操作。</span>}
      {v.output && <div className={s.code}>输出 {v.output}</div>}
      {v.log ? <details open={expand}><summary>构建日志</summary><pre className={s.wrap}>{v.log}</pre></details> :
        expand && <span>暂无可见日志。</span>}
    </div>
  </div>
}

export default function RecordDetail({ client, project, task }: { client: Client; project: Project; task: string }) {
  const exact = useQuery(client, 'deliveryBuildDetail', { projectId: project.id, id: task })
  return <Panel title="构建记录" extra={<ProjectLink project={project.id} panel="chains" label="返回执行图" />}>
    {exact.error ? <Alert type="error" title={exact.error} action={<Button onClick={exact.reload}>重新读取</Button>} /> :
      !exact.data ? <LoadState state="loading" /> : exact.data.id === task && exact.data.projectId === project.id ?
        <BuildRecord v={exact.data} expand={['failed','timeout','review'].includes(exact.data.status)} /> : <Alert type="warning" title="记录不可用，请核对项目和任务编号。" />}
  </Panel>
}
