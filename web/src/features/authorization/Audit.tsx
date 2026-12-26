import { useEffect, useState } from 'react'
import { Alert, Button, Input, Select } from 'antd'
import { actionWords, batchWords } from '../../patterns/businessWords'
import { useNavigation } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { LoadState, PageHeader, Panel, Status } from '../../ui'
import type { Context } from '../account/Workspace'
import s from '../../patterns/Fields.module.css'

const labels: Record<string, string> = { ok: '成功', denied: '拒绝', failed: '失败', unknown: '结果不明' }
const names = new Map([
  ['notifications.configure', '配置邮件发信通道'], ['notifications.verify.request', '申请邮箱验证'],
  ['notifications.verify.confirm', '确认邮箱验证码'], ['notifications.preferences', '更新邮件偏好'],
  ['notifications.queue.verify', '验证邮件入队'], ['notifications.queue.test', '测试邮件入队'],
  ['notifications.queue.device', '设备告警邮件入队'], ['notifications.queue.service', '服务告警邮件入队'],
  ['notifications.mail.sent', '邮件已获服务器接收'], ['notifications.mail.failed', '邮件提交失败'],
  ['notifications.mail.queued', '邮件等待重试'], ['notifications.mail.unknown', '邮件提交结果不明'],
  ['notifications.mail.cancelled', '取消邮件'], ['notifications.reconcile.retry', '复核后重试邮件'],
  ['notifications.reconcile.confirmed', '确认邮件已提交'], ['notifications.reconcile.abandoned', '放弃未确认邮件'],
  ['ai.control.policy.enabled', '启用助手受限工具策略'], ['ai.control.policy.disabled', '停用助手受限工具策略'], ['ai.tool.policy', '修改助手草稿工具策略'],
  ['account.login', '登录'], ['account.logout', '退出登录'], ['account.password', '修改密码'],
  ['account.password_skip', '跳过初始改密提醒'], ['root.install', '添加安装超级管理员'], ['root.refresh', '更新安装账号权限'],
  ['account.revoke', '撤销会话'], ['account.switch', '切换空间'], ['account.verify', '身份验证'],
  ['members.rename', '修改成员显示名称'], ['members.password.reset', '重置成员临时密码'],
  ['space.create', '创建空间'], ['space.rename', '修改空间名称'],
  ['members.add', '添加成员'], ['members.status', '变更成员状态'], ['role.create', '创建角色'],
  ['role.update', '修改角色'], ['binding.create', '分配角色'], ['binding.revoke', '撤回授权'],
  ['group.create', '新建授权组'], ['group.update', '编辑授权组'], ['limit.create', '分配委派上限'], ['limit.revoke', '撤回委派上限'],
  ['confirmation.issue', '签发确认'], ['confirmation.consume', '使用确认'], ['limit.adopt', '追加委派上限'],
  ['identity.device.heartbeat', '设备心跳'], ['actions.result.succeeded', '动作成功'], ['actions.result.failed', '动作失败'],
  ['batches.accept', '群控受理'], ['batches.pause.threshold', '群控因失败项达到上限而暂停'], ['batches.continue', '群控继续'],
  ['batches.finished.success', '群控全部成功'], ['actions.accept', '受理动作'], ['actions.dispatch', '发送动作'],
  ['actions.received', '设备收到动作'], ['actions.confirm', '状态已确认'], ['actions.late.succeeded', '成功回执迟到'],
  ['actions.reconcile.executed', '人工核对已执行'], ['actions.reconcile.not_executed', '人工核对未执行'],
  ['identity.exchange', '设备交换'], ['identity.device.renew', '设备续期'], ['identity.device.connect', '设备连接'],
  ['job.failed', '任务失败'], ['job.done', '任务完成'], ['job.reject', '拒绝任务'], ['job.lost', '任务失联'],
])

for (const [tool, label] of Object.entries({ run_execution_flow: '运行纯计算图', inspect_servers: '单机巡检', execute_command: '固定只读命令' })) {
  for (const [state, title] of Object.entries({ pending: '发起提案', approved: '独立复核通过', rejected: '驳回提案',
    revoked: '撤回提案', admitted: '业务已受理', reconciled: '核对原回执' })) {
    names.set('ai.control.' + tool + '.' + state, label + ' · ' + title)
  }
}

const initial = { category: '', query: '', field: '', start: '', end: '', outcome: '' }
const time = (v: number) => new Date(v).toLocaleString('zh-CN', { hour12: false })

export default function Audit({ client }: Context) {
  const { params } = useNavigation()
  const cause = params.get('cause')
  const target = params.get('target')
  const [filter, set] = useState(() => cause !== null ? { ...initial, field: 'cause', query: cause } :
    target ? { ...initial, field: 'target', query: target } : initial)
  const [pages, jump] = useState<string[]>([])
  const [term, debounce] = useState(filter.query)
  function change(patch: Partial<typeof initial>) {
    set(old => ({ ...old, ...patch }))
    jump([])
  }
  useEffect(() => {
    const timer = window.setTimeout(() => debounce(filter.query), 200)
    return () => window.clearTimeout(timer)
  }, [filter.query])
  const { start, end, field, outcome, category } = filter
  const from = start ? Date.parse(start) : 0
  const until = end ? Date.parse(end) : 0
  const invalid = from < 0 || until < 0 || !Number.isFinite(from + until) || !!end && from >= until
  const word = term.trim()
  const missing = field === 'cause' && !filter.query.trim()
  const alias = (!field || field === 'action') && [...names].find(([, label]) => word === label)
  const { data, error, reload } = useQuery(client, 'auditSearch', {
    before: pages.at(-1) ?? '', field, query: alias ? alias[0] === 'account.login' ? 'login' : alias[0] : word,
    outcome, category, start: from, end: until,
  }, !invalid && !missing && filter.query === term)
  const results = data?.items
  return <div className={s.stack}>
    <PageHeader title="空间审计" description="在当前空间的全部留存记录中查询，按业务关联号精确查找时从受理开始，其他查询从最新开始。每页最多 100 条。时间按本地时区。"
      actions={<Button onClick={() => { jump([]); reload() }}>刷新记录</Button>} />
    <div role="group" aria-label="记录来源" className={s.actions}>
      {Object.entries({ '': '全部', people: '人员操作', devices: '设备通讯' }).map(([value, label]) =>
        <Button key={value} type={category === value ? 'primary' : 'default'} aria-pressed={category === value}
          onClick={() => change({ category: value })}>{label}</Button>)}
    </div>
    <div className={s.fields}>
      <label className={s.field}>查找记录<Input aria-label="查找记录" value={filter.query} allowClear maxLength={160}
        placeholder={field === 'cause' ? '粘贴完整的群控号或操作号' : '群控、登录、设备名或业务关联号'} onChange={e => change({ query: e.target.value })} /></label>
      <label className={s.field}>查找范围<Select aria-label="查找范围" value={field} onChange={field => change({ field })}
        options={[{ value: '', label: '操作、主体、目标和关联号' }, { value: 'cause', label: '关联编号（精确）' }, { value: 'action', label: '仅操作' },
          { value: 'subject', label: '仅主体' }, { value: 'target', label: '仅目标' }]} /></label>
      <label className={s.field}>执行结果<Select aria-label="执行结果" value={outcome} onChange={outcome => change({ outcome })}
        options={['', ...Object.keys(labels)].map(v => ({ value: v, label: !v ? '全部结果' : labels[v] }))} /></label>
      <label className={s.field}>开始时间（含）<Input aria-label="开始时间" type="datetime-local" value={start}
        onChange={e => change({ start: e.target.value })} /></label>
      <label className={s.field}>结束时间（不含）<Input aria-label="结束时间" type="datetime-local" value={end}
        onChange={e => change({ end: e.target.value })} /></label>
    </div>
    <div className={s.actions}>
      <Button onClick={() => change(initial)}>清除筛选</Button>
      {field === 'cause' && <span>按写入先后查看全过程，仅匹配完整的群控号或操作号。</span>}
      {(!field || field === 'action') && batchWords.includes(word) && <span>包含群控事件 · batches</span>}
      {(!field || field === 'action') && actionWords.includes(word) && <span>动作名只匹配有权查看的操作记录</span>}
      {alias && <span>操作键 {alias[0]}</span>}
    </div>
    {missing ? <Alert type="info" title="请填写完整的业务关联号" /> :
      invalid ? <Alert type="warning" title="请选择有效的时间范围，结束时间须晚于开始时间" /> :
      error ? <Alert type="error" showIcon title={error} action={<Button onClick={reload}>重试</Button>} /> :
      !data || !results ? <LoadState state="loading" /> :
        <Panel title={'第 ' + (pages.length + 1) + ' 页 · 本页 ' + results.length + ' 条'}>
          {!results.length ? <LoadState state="empty" /> : <div className={s.muted}>
            本页写入顺序从 {time(results[0]!.at)} 到 {time(results.at(-1)!.at)}
          </div>}
          {results.map((row, i) => <article key={i} className={s.row} aria-label={row.action}>
            <div className={s.grow}>
              {names.has(row.action) && <strong>{names.get(row.action)} </strong>}
              <span className={s.code}>{row.action}</span>
              {row.subjectName && <div>操作主体 · {row.subjectName}</div>}
              <div className={s.code}>主体 {row.subject}</div>
              {row.targetName && <div>当前目标 · {row.targetName}</div>}
              <div className={s.code}>目标 {row.target}</div>
              {row.cause && <div className={s.code}>关联号 {row.cause}
                {field !== 'cause' && <Button type="link" onClick={() => change({ query: row.cause!, field: 'cause' })}>查看全过程</Button>}
              </div>}
              <time className={s.muted} dateTime={new Date(row.at).toISOString()}>
                {time(row.at)}
              </time>
            </div>
            <Status tone={row.outcome === 'ok' ? 'success' : row.outcome === 'denied' ? 'warning' : 'neutral'}>
              {labels[row.outcome] || row.outcome}
            </Status>
          </article>)}
          {(pages.length > 0 || data.next) && <div className={s.actions}>
            <Button disabled={!pages.length} onClick={() => jump(pages.slice(0, -1))}>上一页</Button>
            <Button disabled={!data.next} onClick={() => jump([...pages, data.next])}>{field === 'cause' ? '后续记录' : '更早记录'}</Button>
          </div>}
        </Panel>}
  </div>
}
