import { useState } from 'react'
import { Alert, Button, Modal, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { ExternalJob, ExternalJobResult, ProjectService } from '../../api/generated'
import { useNavigation } from '../../patterns/Navigation'
import { useAction } from '../../patterns/useAction'
import { useQuery } from '../../patterns/useQuery'
import { ExternalJobEditor, ExternalJobReview } from './ExternalJobEditor'
import { ExternalExamples, ExternalHistory, type ExternalReview, ExternalStatus, jobRef, stamp } from './ExternalJobDetails'
import s from '../../patterns/Fields.module.css'

type Props = { client: Client; service: ProjectService; canManage: boolean }

export default function ExternalJobs(props: Props) {
  const { service } = props
  const { params, replaceQuery } = useNavigation()
  const linked = params.get('project') === service.projectId && params.get('focusService') === service.service &&
    params.getAll('externalJob').length === 1 ? params.get('externalJob') || '' : ''
  const [open, show] = useState(false)
  const close = () => {
    if (linked) replaceQuery(q => q.delete('externalJob'))
    show(false)
  }
  return <>
    <Button onClick={() => show(true)}>外部作业</Button>
    {(open || !!linked) && <Modal open width={860} title={'外部作业 · ' + service.name} onCancel={close} footer={null}>
      <JobList key={[service.projectId, service.service, service.revision, linked].join('/')} {...props} linked={linked} />
    </Modal>}
  </>
}

function IssuedToken({ token, saved }: { token: string; saved: () => void }) {
  const [status, message] = useState('')
  async function copy() {
    try {
      await navigator.clipboard.writeText(token)
      message('已复制')
    } catch { message('浏览器不支持自动复制，请手动选择并复制。') }
  }
  return <section className={s.note} aria-label="回执凭据">
    <strong>回执凭据仅显示一次</strong>
    <div>请立即存入外部脚本的密钥配置。关闭后无法再次查看，遗失时需轮换凭据。</div>
    <pre className={s.wrap}>{token}</pre>
    <div className={s.actions}>
      <Button onClick={() => void copy()}>复制凭据</Button>
      <Button onClick={saved}>我已保存</Button>
      <span role="status">{status}</span>
    </div>
  </section>
}

function JobList({ client, service, canManage, linked }: Props & { linked: string }) {
  const scope = { projectId: service.projectId, service: service.service, serviceRevision: service.revision }
  const { data, error, reload } = useQuery(client, 'externalJobs', scope)
  const [editor, edit] = useState(false)
  const [id, select] = useState(linked)
  const [plan, review] = useState<ExternalReview>()
  const [issued, setIssued] = useState<ExternalJobResult>()
  const action = useAction()
  const manage = !!data?.canManage && canManage
  const active = data?.items.find(v => v.id === id)
  const notices = data?.notices.filter(v => v.jobId === id)
  function switchTo(value: string) {
    setIssued(undefined)
    action.clear()
    edit(false)
    select(value)
  }
  function applied(result: ExternalJobResult) {
    switchTo(result.job.id)
    if (result.token) setIssued(result)
    reload()
  }
  function subscribe(job: ExternalJob) {
    void action.run(async () => {
      await client.call('externalJobSubscribe', { ...jobRef(job), enabled: !job.subscribed })
      reload()
    })
  }
  return <div className={s.stack}>
    <div className={s.muted}>外部脚本自行运行，在计划完成时间前后上报结果。超过宽限期仍未收到回执时标记逾期。</div>
    <div className={s.actions}>
      {manage && !editor && <Button type="primary" onClick={() => { switchTo(''); edit(true) }}>登记外部作业</Button>}
      {!editor && <Button onClick={() => { switchTo(id); reload() }}>刷新作业</Button>}
    </div>
    {(error || action.error) && <Alert type="error" title={error || action.error} />}
    {manage && editor && <ExternalJobEditor client={client} scope={scope} review={review} cancel={() => edit(false)} />}
    {data && !editor && <>
      {!data.items.length && !id && <span className={s.muted}>此服务尚未登记外部作业。</span>}
      {!!id && !active && <Alert type="warning" title="该作业已移除或当前不可见。" />}
      {manage && active && active.hasToken && issued?.token && issued.job.id === id && issued.job.revision === active.revision &&
        <IssuedToken token={issued.token} saved={() => setIssued(undefined)} />}
      <div>{data.items.map(job => <div key={job.id} className={s.row}>
        <div className={s.grow}>
          <div className={s.actions}>
            <strong>{job.name}</strong>
            <ExternalStatus state={job.status} />
            {!job.hasToken && <Tag color="orange">无有效凭据</Tag>}
          </div>
          <div className={s.muted}>{job.cron} · {job.timeZone} · 宽限 {job.graceMinutes} 分钟</div>
          {!!job.nextDue && <div>下次计划 {stamp(job.nextDue, job.timeZone)}</div>}
          {!!job.pendingDeadline && <div>最近截止 {stamp(job.pendingDeadline, job.timeZone)}</div>}
          <div>最近成功 {stamp(job.lastSuccess, job.timeZone)}</div>
        </div>
        <div className={s.actions}>
          <Button disabled={action.busy} onClick={() => subscribe(job)}>{job.subscribed ? '取消站内提醒' : '订阅站内提醒'}</Button>
          <Button type={job.id === id ? 'primary' : 'default'} onClick={() => switchTo(job.id === id ? '' : job.id)}>
            {job.id === id ? '收起详情' : '查看周期与回执'}
          </Button>
        </div>
      </div>)}</div>
      {active && <div className={s.stack}>
        <div className={s.actions}>
          <strong className={s.grow}>{active.name} · 周期与回执</strong>
          {manage && <>
            <Button onClick={() => review({ job: active, change: { ...jobRef(active), action: active.enabled ? 'pause' : 'resume' } })}>
              {active.enabled ? '暂停监测' : '恢复监测'}
            </Button>
            <Button onClick={() => review({ job: active, change: { ...jobRef(active), action: 'rotate' } })}>轮换凭据</Button>
            {active.hasToken && <Button danger onClick={() => review({ job: active, change: { ...jobRef(active), action: 'revoke' } })}>撤销凭据</Button>}
          </>}
        </div>
        {manage && <ExternalExamples job={active} />}
        {!!notices?.length && <details>
          <summary>我的最近提醒（{notices.length}）</summary>
          {notices.map(v => <div className={s.row} key={v.due + '-' + v.kind}>
            <ExternalStatus state={v.kind} />计划 {stamp(v.due, active.timeZone)} · 通知 {stamp(v.at, active.timeZone)}
          </div>)}
        </details>}
        <ExternalHistory client={client} job={active} canManage={manage} review={review} />
      </div>}
    </>}
    {manage && plan && <ExternalJobReview client={client} plan={plan} applied={applied} close={() => review(undefined)} />}
  </div>
}
