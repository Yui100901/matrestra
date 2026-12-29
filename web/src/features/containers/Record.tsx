import { useEffect, useState } from 'react'
import { Alert, Button, Input } from 'antd'
import type { ContainerHost, ContainerDecision, ContainerImpact, ContainerOperation } from '../../api/generated'
import type { Client } from '../../api/client'
import { useAction } from '../../patterns/useAction'
import { PageLink } from '../../patterns/Navigation'
import { useDraft } from '../../patterns/useDraft'
import Sensitive from '../../patterns/Sensitive'
import ArchiveSave from './ArchiveSave'
import { ArchiveDownload } from './ImageTools'
import { Panel } from '../../ui'
import { active, Code, HostFacts, kind, Mounts, stamp, status, Summary, target } from './Common'
import s from '../../patterns/Fields.module.css'

const actions: Record<string, string> = {
  inspect: '只读核对', abandon: '结束跟踪',
}
const warnings: Record<string, string> = {
  abandon: '解除目标操作锁。现场数据与容器将原样保留。请先通过独立渠道确认旧任务已经停止。',
}
export const outcomes: Record<string, string> = {
  transfer_source_unavailable: '无法读取来源标签或核验镜像，请检查来源仓库及访问授权。',
  transfer_source_changed: '来源标签已更换摘要。请核对版本并创建新批次。',
  transfer_target_unavailable: '无法核验目标或目标镜像仍被引用，请检查目标状态和授权。',
  transfer_target_changed: '预检后目标标签已改变，请重新核对目标。',
  transfer_platform: '来源镜像与目标服务器架构不一致。',
  transfer_occupied: '目标标签已指向其他镜像，本次未允许替换。',
  transfer_present: '目标已包含同一镜像，无需重复写入。',
  image_changed: '镜像或标签已改变，请重新预览。',
  observed: '本次仅核对现场，已确认目标状态，没有重复执行操作。',
  process_changed: '容器在预览后改变或已不可用，未发出更改指令。请重新读取清单。',
  image_not_recorded: '镜像版本未登记。请核对构建结果、产物定义修订与服务器权限。',
  compose_refused: '服务栈未发布。请核对目标状态、健康检查、端口占用及命名卷归属。',
  restored_original: '新容器未通过核验，已恢复原容器及其运行状态。候选容器保留在本机。',
  stale_or_denied: '权限、目标、有效期或策略已变化，请重新预览。',
  invalid_package: '应用包完整性或来源核验失败，请检查备份。',
  postcheck_failed: '完成时的授权核验未通过，请核对现场。',
  export_failed: '未生成可用的导出包，请核对固定摘要和镜像大小。',
  lost_receipt: '未取得可信的完成回执，操作可能已部分生效。请先核对目标，避免重复写入。',
  build_preparation_failed: '未提交构建，请检查原件、上下文和服务器授权。',
  build_failed: '引擎报告构建失败。请检查构建日志。',
}
const needsComment = (action: string) => action === 'abandon'
const runtimeImpact: Record<string, string> = {
  registry_copy: '将来源镜像按已核验的摘要写入目标仓库，并核验目标标签。',
  image_distribution: '将按已核验的摘要导入镜像并设置本地标签。不会创建或启动容器。',
  untag: '仅移除指定本地标签。执行前会重新核对全部标签和引用的镜像。',
  protect_image:'为此引擎中的镜像设置保留保护。保护生效后无法在平台删除该镜像。',
  unprotect_image:'允许再次发起删除预览，镜像内容保持不变。',
  protect_volume:'为此引擎中的卷设置保留保护。保护生效后无法在平台删除该卷。',
  unprotect_volume:'允许再次发起删除预览，卷数据保持不变。',
  recreate:'原容器改名保留。将把原配置、环境变量和命名卷交给所选镜像。可写层不会复制。服务会短暂中断，卷内写入的变化无法回滚。',
  recover:'将停用替换后的容器并恢复旧容器的名称及原运行状态。两份容器均保留。共用卷不会回滚。',
  rename: '只更改此容器的名称，不停止容器。按旧名称连接的外部程序可能中断。请核对新旧名称和完整容器编号。',
  remove_container: '本次仅删除已退出的指定独立容器。可写层将永久丢失，镜像和卷保留。请先核对外部脚本、DNS 和宿主目录依赖。实例重新运行或发现已知引用时会中止操作。',
  remove_volume:'将永久删除所选卷和其中的全部文件。仅允许没有容器引用、没有管理标签的本地卷，删除后无法撤销。',
  archive: '将镜像归档写入所选服务器的运维文件根目录。不会覆盖已有文件，也不会启动容器。',
  create: '将按所列配置在当前服务器新建容器，使用镜像入口及桥接网络。写入现有卷会影响其中的数据。',
  compose: '按依赖检查并切换整个服务栈，保留命名卷。查回只核对既有结果。',
  deploy: '使用镜像默认配置创建隔离测试容器并等待健康检查。根文件系统只读，无网络、端口映射和额外挂载。',
  tag: '为选定的镜像添加新标签，保留原有标签。',
  remove: '将删除所选镜像及其唯一标签。若容器仍在引用或镜像已变化，操作将停止。删除后无法撤销。',
  export: '将镜像导出为加密镜像包。具备归档下载权限的成员可在操作详情中下载。',
  import: '将核验过的镜像包加载到此服务器。导入不会自动创建或启动容器。',
  pull: '按清单摘要从已配置的仓库拉取镜像并加载到服务器。',
  push: '将选定镜像推送到所示仓库和标签。请确认覆盖标签的影响。',
  start: '将在目标主机启动已有容器，沿用原镜像、网络与挂载配置。',
  stop: '停止容器将中断服务。Docker 最多等待 15 秒，超时会强制终止进程。容器与挂载保留。',
  restart: '重启期间服务会短暂中断。Docker 最多等待 15 秒，超时会强制终止旧进程。',
}
const impact = (v: ContainerOperation) => runtimeImpact[v.kind] ?? (v.kind === 'capture'
  ? (v.stop ? '执行会停止源容器。' : '源容器已停止。') + '检查写入者后导出镜像、运行配置和卷数据。源容器不会自动重启。'
  : '执行会导入固定镜像、创建新卷并启动隔离容器。健康检查未通过时须人工核对。')
function factsTitle(v: ContainerOperation, action: string) {
  if (action === 'execute' && runtimeImpact[v.kind]) return kind[v.kind]!
  if (action === 'execute') return v.kind === 'capture' ? '停写并打包' : '执行恢复'
  return actions[action] ?? action
}

function Facts({ item: v }: { item: ContainerOperation }) {
  const transfer = v.kind === 'capture' || v.kind === 'restore'
  return <div className={s.stack}>
    <div className={s.note}>
      <Summary item={v} />
      {v.batchId && <Code label={v.transfer ? '传输批次' : '回收批次'} value={v.batchId} />}
      <div>操作人 {v.applicant}{(transfer || !!runtimeImpact[v.kind]) && v.expiresAt > 0 && v.state === 'preview' && ' · 有效期至 ' + stamp(v.expiresAt)}</div>
      {v.reason && <div>理由与安排　{v.reason}</div>}
      {v.finishedAt > 0 && <div>结束时间　{stamp(v.finishedAt)}</div>}
    </div>
    {v.kind === 'rename' && <div className={s.note}>原名 {v.originName} → 新名 {v.name}</div>}
    {v.originEngine && <div className={s.note}>来源 · {v.originHost} / {v.originName}
      <Code label="源引擎" value={v.originEngine} />
    </div>}
    {v.transfer && <div className={s.note}>
      <div>第 {v.transfer.attempt} 次预检 · {v.transfer.platform || '平台未核验'} · {v.transfer.replace ? '允许替换已核验的目标标签' : '保留目标已有标签'}</div>
      <Code label="来源镜像" value={v.transfer.sourceRepository + ':' + v.registryTag} />
      <Code label="目标镜像" value={v.name} />
      <Code label="原目标摘要" value={v.transfer.previous} />
      <Code label="上次记录" value={v.transfer.retryOf ?? ''} />
    </div>}
    {(!v.transfer || v.host.targetId) && <HostFacts host={v.host} />}
    {v.kind === 'dockerfile' && (v.dockerfile ? <div className={s.note}>
      <strong>Dockerfile 构建记录</strong>
      <Code label="目录产物" value={v.artifactId ?? ''} />
      <Code label="上下文目录" value={v.dockerfile.context} />
      {!!v.dockerfile.arguments?.length && <Code label="构建参数" value={v.dockerfile.arguments.join('、')} />}
      <Code label="Dockerfile" value={v.dockerfile.dockerfile} />
      <Code label="文件摘要" value={v.dockerfile.fileDigest} />
      <Code label="上下文摘要" value={v.dockerfile.contextDigest} />
      {!!v.dockerfile.entries && <div>过滤后 {v.dockerfile.entries.toLocaleString()} 项</div>}
      <strong>构建日志 · 最近 100 条</strong>
      <pre className={s.wrap}>{v.dockerfile.log.join('\n')}</pre>
    </div> : <span className={s.muted}>原件或构建日志当前不可见，请检查项目权限与服务器绑定。</span>)}
    {v.kind==='build' && v.artifactId && <>
      <Code label="来源产物" value={v.artifactId}/>
      <Code label="产物摘要" value={v.digest}/>
      <PageLink to="projects" label="从原产物重建" params={{project:v.projectId,tab:'delivery',panel:'chains',recipe:'BUILD_IMAGE',docker:v.host.targetId,artifact:v.artifactId}}/>
    </>}
    {v.kind === 'archive' && <Code label="运维根目录下的文件" value={v.name} />}
    {v.recreation && <div className={s.note}>
      <strong>{v.recreation.restored ? '旧容器已恢复' : '重建与恢复范围'}</strong>
      <Code label="原容器" value={v.recreation.original} />
      <Code label="原镜像" value={v.recreation.previousImage} />
      <Code label="旧容器保留名" value={v.recreation.backupName} />
      <Code label="替换容器" value={v.recreation.candidate} />
      <Code label="替换容器临时名" value={v.recreation.candidateName} />
      <div>原运行状态　{v.recreation.running?'运行中':'已停止'} · 网络 {v.recreation.networks.join('、') || '默认'}</div>
      <div>端口　{v.recreation.ports.join('、') || '未映射'}</div>
      <Mounts items={v.mounts}/>
    </div>}
    {v.create && <div className={s.note}>
      <strong>{v.create.start ? '创建后立即启动' : '仅创建，保持停止'}</strong>
      {v.create.ports?.map(p => <Code key={p} label="端口映射" value={p} />)}
      {v.create.volumes?.map(m => <Code key={m} label="命名卷" value={m} />)}
      <Code label="环境变量名" value={v.create.environment.join('、')} />
      {v.create.ports?.some(p => p.startsWith('0.0.0.0:')) && <Alert type="warning" title="已选择监听所有 IPv4 地址。" />}
    </div>}
    {v.beforeState && <div>操作前 {status[v.beforeState] ?? v.beforeState}{v.afterState && ' → 核验结果 ' + (status[v.afterState] ?? v.afterState)}</div>}
    {(transfer || !!runtimeImpact[v.kind]) && v.state === 'preview' && <Alert type="warning" title={impact(v)} />}
    {v.kind === 'capture' && v.state === 'success' && <Alert type="info" title="应用包已加密保存，源容器保持停止。" />}
    {v.registration && <div className={s.note}>
      <strong>{v.name} · 产物定义修订 {v.registration.revision}</strong>
      <Code label="来源构建记录" value={v.registration.builtBy} />
      {v.registration.pushedBy && <Code label="来源推送记录" value={v.registration.pushedBy} />}
    </div>}
    {v.compose && <div className={s.stack}>
      <strong>服务栈 · {v.name}</strong>
      <Code label="固定清单" value={v.compose.manifestId} />
      {v.compose.previous && <Code label="上次生效记录" value={v.compose.previous} />}
      {v.state === 'review' && <Alert type="warning" title="目标机切换结果未确认，请先查回并核对各服务状态。查回不会重新部署。" />}
      {v.compose.services.map(item => <div className={s.note} key={item.service}>
        <strong>{item.service} · {item.name}{item.health === 'healthy' ? ' · 健康' : item.health === 'running' ? ' · 运行中' : ' · 本次未确认生效'}</strong>
        <Code label="镜像摘要" value={item.image} />
        {item.containerId && <Code label="容器" value={item.containerId} />}
      </div>)}
    </div>}
    {!v.compose && v.health && <Alert type={v.health === 'healthy' ? 'success' : 'warning'} title={'容器健康状态 · ' + v.health} />}
    {v.outcome && v.outcome !== 'verified' && <Alert type={v.state === 'abandoned' || v.state === 'success' ? 'info' : 'warning'}
      title={v.state === 'abandoned' ? '处置说明 · ' + v.outcome : v.compose && v.outcome === 'restored_original' ?
        '发布失败，已恢复原版本容器并核对运行状态。持久卷数据未回退。' : outcomes[v.outcome] ?? v.outcome} />}
    <div>
      <Code label="容器" value={v.containerId} />
      <Code label="镜像摘要" value={v.image} />
      <Code label="清单摘要" value={v.manifest} />
      <Code label="配置摘要" value={v.configuration} />
      <Code label={v.kind==='recover' ? '原重建记录' : transfer ? '应用包' : '镜像包'} value={v.packageId} />
      <Code label={v.kind === 'build' || v.kind === 'dockerfile' ? '原件摘要' : '包摘要'} value={v.kind === 'deploy' || v.compose ? '' : v.digest} />
      {v.bytes > 0 && <div className={s.muted}>{v.registration ? '镜像大小' : v.dockerfile ? '上下文大小' : '包大小'}　{v.bytes.toLocaleString()} 字节</div>}
      <Code label="执行图运行" value={v.runId} />
      <Code label={['tag', 'untag'].includes(v.kind) ? '本地标签' : '仓库标签'} value={v.registryTag} />
    </div>
    {transfer && <div><strong>{v.kind === 'restore' ? '源卷 → 目标卷' : '打包范围'}</strong><Mounts items={v.mounts} /></div>}
  </div>
}

export default function RecordView({ client, item: v, back, backLabel, reload, restore, quick, consumed, hosts, open }: {
  backLabel?: string
  client: Client, item: ContainerOperation, quick: boolean, consumed: () => void, back: () => void, reload: () => void, restore?: () => void, hosts:ContainerHost[], open:(id:string)=>void
}) {
  const [comment, edit] = useState('')
  const [plan, confirm] = useState<{ change: ContainerDecision; impact: ContainerImpact }>()
  const { busy, run, error } = useAction()
  const change = plan?.change
  useDraft(!!comment)
  useEffect(() => {
    if (!active(v) || change || v.actions.length) return
    const timer = window.setTimeout(reload, 2000)
    return () => window.clearTimeout(timer)
  }, [v, change, reload])
  useEffect(() => {
    if (!quick) return
    consumed()
    if (runtimeImpact[v.kind] && v.state === 'preview' && v.actions.includes('execute')) prepare('execute')
  }, [quick])
  const current = hosts.find(h => h.targetId===v.host.targetId && h.engine===v.host.engine && !h.disabledImages && !h.disabledControl)
  const needsInput = v.actions.some(needsComment)
  const label = '现场处置说明'
  async function save(change: ContainerDecision, token?: string) {
    await client.call('containerApply', { change, token })
    reload()
  }
  function prepare(action: string) {
    const change = { projectId: v.projectId, id: v.id, revision: v.revision, action, comment: needsComment(action) ? comment.trim() : '' }
    void run(async () => {
      if (action === 'inspect') await save(change)
      else confirm({ change, impact: await client.call('containerDecisionPreview', change) })
    })
  }
  return <Panel title="操作详情" extra={<Button disabled={busy} onClick={back}>{backLabel ?? (v.projectId ? '返回项目记录' : '返回服务器清单')}</Button>}>
    <div className={s.stack}>
      <Facts item={v} />
      {v.actions.includes('inspect') && <div>只读核对会查询容器状态并更新记录，不会再次执行原操作。</div>}
      {error && <Alert type="error" showIcon title={error} description="请先刷新状态核对操作记录，避免重复提交。" />}
      {needsInput && <label className={s.field}>{label}<Input.TextArea disabled={busy} aria-label={label} rows={3} value={comment}
        maxLength={500} onChange={e => edit(e.target.value)} placeholder="请填写依据，避免包含敏感信息。" /></label>}
      <div className={s.actions}>
        {v.actions.map(action => <Button key={action} aria-label={factsTitle(v, action)}
          type={action === 'abandon' ? 'default' : 'primary'} danger={['execute', 'abandon'].includes(action)}
          disabled={busy || needsComment(action) && !comment.trim()}
          onClick={() => prepare(action)}>
          {factsTitle(v, action)}
        </Button>)}
        {v.kind === 'export' && v.state === 'success' && v.packageId && <ArchiveDownload client={client} item={v} />}
        {v.kind === 'export' && v.state === 'success' && v.packageId &&
          <ArchiveSave key={v.id} client={client} item={v} hosts={hosts} open={open} />}
        {v.kind==='recreate' && v.state==='success' && current && <Button disabled={busy}
          onClick={() => void run(async () => {
            const plan = await client.call('containerPreview',{kind:'recover',target:target(current),image:'',packageId:v.id,
              containerId:'',name:'',reason:'保留替换容器，恢复重建前的实例'})
            open(plan.id)
          })}>预览恢复旧容器</Button>}
        {restore && <Button type="primary" onClick={restore}>恢复到新主机</Button>}
        <Button disabled={busy} onClick={reload}>刷新状态</Button>
      </div>
      {plan && change && <Sensitive client={client} title={factsTitle(v, change.action)}
        danger={warnings[change.action] ?? impact(v)}
        {...(plan.impact.requiresProof
          ? { verify: proof => client.call('containerReview', { change, proof }) }
          : { acknowledge: () => client.call('containerReview', { change }) })}
        unchanged={async () => JSON.stringify(await client.call('containerDecisionPreview', change)) === JSON.stringify(plan.impact)}
        submit={token => save(change, token)}
        close={() => confirm(undefined)}>
        <Facts item={v} />
        {plan.impact.user && <div>执行身份　操作人 {v.applicant} · SSH 用户 {plan.impact.user}</div>}
        {change.comment && <div className={s.note}>{label}　{change.comment}</div>}
      </Sensitive>}
    </div>
  </Panel>
}
