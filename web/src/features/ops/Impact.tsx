import type { OpsPreview, OpsSchedule } from '../../api/generated'
import { Exclusions } from './GroupSource'
import { SegmentLabel } from './GroupSegments'
import { actions } from './Definition'
import { timingLabel, zoned } from './Timing'
import s from '../../patterns/Fields.module.css'

const commands: Record<string, string> = {
  uptime: '查询运行时间与负载', disk: '查询根文件系统空间', kernel: '查询内核名称与版本',
}
const schedule = (v: OpsSchedule) => timingLabel(v.cron) + ' · ' + v.zone + ' · ' + (v.missed === 'once' ? '合并补跑一次' : '记录并跳过')
const runState: Record<string, string> = { running: '执行中', paused: '已暂停', failed: '已失败', review: '待核对', blocked: '已阻断' }
const outdated = (review: OpsPreview) => !!review.planRevision && review.planRevision !== review.definition.revision

export function warning(review: OpsPreview) {
  if (review.action === 'retire') return '永久结束这次旧运行的未派发项。不能继续或重试，保留已执行结果和历史。此次不会连接主机或补发命令。'
  if (outdated(review)) return '原运行引用的方案已更新。继续提交会被调度器阻断，不会向旧目标重发操作。重叠保护解除后，新定时计划可以继续调度。'
  const { action, definition: d, previous } = review
  if (action === 'run' && review.fileSource?.mode === 'reload') return '仅在文件仍与写后摘要一致时执行所选命令。请核对命令用途、参数和目标服务器。'
  if (action === 'run' && review.fileSource?.mode === 'retry') return '仅向勾选的失败服务器重新分发。请核对原预期摘要和本次预检摘要。'
  if (d.restoreRun && action === 'run') return review.targets[0]?.restoreDigest === 'missing' ?
    '将删除原分发任务在这台服务器上新建的文件。请确认没有服务依赖此文件。' :
    '将使用目标机保留的上一版覆盖当前文件。请确认该版本可用于当前服务。'
  switch (action) {
    case 'save': return d.cron ? (previous ? '更新定时计划，替换原目标与执行规则。' : '启用定时计划，授权后台按固定清单执行。') :
      previous ? '停用原定时计划，保存为手动方案。已派发的操作不会自动撤销。' : '更新手动方案将阻断仍依赖当前修订的运行。'
    case 'resolve': return '只登记本次核对结论，不会重发操作。登记为失败后，此项不能自动重试。'
    case 'retry': return '仅重试下列明确可重试的失败项。不会继续未开始的主机。'
    case 'resume': return '只继续下列未开始的主机。不会重试失败项。'
    default: return '按以下批次立即执行一次，不改变已保存的方案或定时设置。'
  }
}

function effect({ definition: d }: OpsPreview) {
  switch (d.kind) {
    case 'read': return '读取受控目录内的普通文本，脱敏后记入运行结果。'
    case 'write': return d.restoreRun ? '提交后再次检查目标文件和备份的摘要。文件发生变化将阻断恢复。' :
      '替换受控目录内的文件，每个文件在目标机只保留上一版。预检后文件发生变化会阻断写入。'
    case 'command': return Object.hasOwn(commands, d.command) ? commands[d.command] + '。' :
      '按管理员登记的固定参数执行，可能改变远端状态，无法自动撤销。请先核对命令用途。'
    case 'restart': return '重启整台主机，将中断服务和定时任务。受理后仍须核实主机是否重新就绪。'
    case 'offline': return '关闭整台主机，将中断服务和定时任务。需要通过独立渠道重新开机。'
  }
}

export default function Impact({ review, actor }: { review: OpsPreview; actor: string }) {
  const { definition: d, action, previous, replacement } = review
  const current = replacement?.definition
  const dispatch = !outdated(review) && action !== 'resolve' && action !== 'retire' && (action !== 'save' || !!d.cron)
  return <div className={s.stack}>
    <div>{d.name} · {actions[d.kind]} · {actor}</div>
    <SegmentLabel part={d.segment} />
    {d.segment && action === 'save' && <div>仅保存这一段，其他段需另建方案。</div>}
    {d.id && <div className={s.code}>方案 {d.id} · 修订 {d.revision}</div>}
    {outdated(review) && <div>当前方案修订 {review.planRevision}，与本次运行不一致。</div>}
    {review.run && <div className={s.code}>运行 {review.run.id} · 修订 {review.run.revision}</div>}
    {action === 'retire' && replacement && current && <>
      <div className={s.note}>
        <strong>当前方案　{current.name} · 修订 {current.revision}</strong>
        <div className={s.code}>{actions[current.kind]}　{current.command || current.path}</div>
        <div className={s.code}>当前目标　{current.nodes.join('、')}</div>
        {current.cron && replacement.nextAt ? <>
          <div>{schedule(current)} · 下次计划时间 {zoned(replacement.nextAt, current.zone)}</div>
          <div>仅解除本次运行的重叠保护。到时仍会核对其他未结束运行、权限、目标和凭据。</div>
        </> : <div>{current.cron ? '单次计划已结束' : '当前为手动方案'}，结束旧运行不会启用定时计划。</div>}
      </div>
      <div className={s.code}>处置工单　{review.evidence}</div>
      <strong>以下 {review.targets.length} 台不再派发旧操作</strong>
    </>}
    {review.affected && <div className={s.note}>
      <strong>以下运行将不能继续派发或重试，已发出的操作不会自动撤销。结果未知时仍须登记核对依据。</strong>
      {d.cron && <div>若旧运行仍在执行、暂停或待核对，新计划将跳过该次调度。旧版暂停项需原运行人另行确认结束。</div>}
      {review.affected.map(r => <div key={r.id} className={s.code}>{r.name} · {r.id} · 运行修订 {r.revision} · 方案修订 {r.planRevision} · {runState[r.status]} · 涉及主机 {r.nodes.join('、')}</div>)}
    </div>}
    {previous && <div className={s.note}>
      <div>原定时计划　{previous.name} · {schedule(previous)}</div>
      <div className={s.code}>原目标 {previous.nodes.join('、')}</div>
    </div>}
    {action === 'save' && d.cron && <div>保存后定时执行　{schedule(d)}</div>}
    {action === 'resolve' && <div className={s.note}>核对结论　{review.outcome === 'success' ? '已成功' : '确认失败'} · 依据 {review.evidence}</div>}
    {review.fileSource && <div className={s.code}>来源任务　{review.fileSource.run.id} · 修订 {review.fileSource.run.revision} · {review.fileSource.path}</div>}
    {d.validation && <div>写入前检查 {d.validation} 语法</div>}
    {(d.command || d.path) && <div className={s.code}>{d.command ? '固定命令　' + d.command + (d.preset ? ' · 参数组 ' + d.preset : '') : '相对路径　' + d.path}</div>}
    {dispatch && <>
      <div>{effect(review)}</div>
      <div>本次涉及 {review.targets.length} 台 · 累计失败阈值 {d.threshold} · 结果未知时停批核对</div>
      {d.baseline && <div className={s.code}>基线 SHA-256　{d.baseline}</div>}
      {d.restoreRun && <div className={s.code}>原分发任务 {d.restoreRun}</div>}
      {d.kind === 'write' && !d.restoreRun && <pre className={s.wrap}>{d.content || '将写入空文件'}</pre>}
    </>}
    {d.snapshotId && <div className={s.code}>冻结快照 {d.snapshotId}</div>}
    <Exclusions rows={review.excluded} />
    {dispatch && d.kind === 'write' && !d.restoreRun && <div className={s.note}>
      预检结果 · 新建 {review.targets.filter(v => v.before === 'missing').length} 个文件，
      替换 {review.targets.filter(v => v.before !== 'missing' && v.changed).length} 个文件，
      无需修改 {review.targets.filter(v => v.before !== 'missing' && !v.changed).length} 个文件
    </div>}
    {review.targets.map(v => <div key={v.node} className={s.note}>
      <strong>第 {v.batch} 批 · {v.name}</strong>
      <div className={s.code}>{v.node}</div>
      {dispatch && v.sshUser && <div>SSH 用户 {v.sshUser}</div>}
      <div>主机修订 {v.nodeRevision} · 接入修订 {v.bindingRevision} · 凭据版本 {v.credentialVersion}</div>
      {dispatch && review.fileSource?.mode === 'retry' && v.sourceDigest &&
        <div className={s.code}>原预期摘要 {v.sourceDigest}{v.sourceDigest !== v.before && ' · 文件已变化'}</div>}
      {dispatch && v.before && <div className={s.code}>预检摘要 {v.before} {v.changed && ' · 有差异'}</div>}
      {dispatch && v.restoreDigest && <strong className={s.code}>{v.restoreDigest === 'missing' ?
        '恢复结果 · 移除本次新建的文件' : '恢复至 SHA-256　' + v.restoreDigest}</strong>}
      {review.requiresProof && <>
        <div>影响服务　{v.services.join('、') || '无已关联服务'}</div>
        <div>影响计划　{v.plans.join('、') || '无已关联计划'}</div>
      </>}
    </div>)}
  </div>
}
