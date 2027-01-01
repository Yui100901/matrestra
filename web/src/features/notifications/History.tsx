import { useState } from 'react'
import { Alert, Button, Checkbox, Tag } from 'antd'
import type { MailDecision, MailItem } from '../../api/generated'
import { Details } from '../../patterns/Review'
import { useQuery } from '../../patterns/useQuery'
import Sensitive from '../../patterns/Sensitive'
import { Panel } from '../../ui'
import type { Context } from '../account/Workspace'
import s from '../../patterns/Fields.module.css'

const kinds: Record<string, string> = { verify: '邮箱验证', test: '通道测试', device: '设备告警', service: '服务告警', mount: '挂载容量', workflow: '执行链结果', delivery: '通道投递' }
const states: Record<string, string> = { queued: '待投递', sending: '投递中', sent: '邮件服务器已接收', cancelled: '已取消', unknown: '结果不明',
  failed: '投递失败', confirmed: '已核实送达', abandoned: '已核实放弃' }
const causes: Record<string, string> = { suspended: '模块停用或恢复', channel: '通道变更', authority: '授权、引用或收件设置已失效',
  rejected: '目标或认证被拒绝', temporary: '暂时无法投递', receipt: '未收到明确回执', interrupted: '发送中断', manual: '人工核对' }
const actions: Record<string, string> = { retry: '重试投递', confirmed: '核实已送达', abandoned: '核实放弃' }
const time = (at: number) => new Date(at).toLocaleString('zh-CN')

export default function History({ client, manage }: Pick<Context, 'client'> & { manage: boolean }) {
  const [before, jump] = useState(0)
  const [failures, filter] = useState(false)
  const [all, everyone] = useState(false)
  const [plan, review] = useState<{ decision: MailDecision; item: MailItem }>()
  const { data, error, reload } = useQuery(client, 'mailHistory', { before, failures, all })
  return <Panel title="投递记录" extra={<Button onClick={reload}>刷新投递</Button>}>
    <div className={s.actions}>
      {manage && <Checkbox checked={all} onChange={e => { everyone(e.target.checked); jump(0) }}>全部通道投递</Checkbox>}
      <Checkbox checked={failures} onChange={e => { filter(e.target.checked); jump(0) }}>仅看失败和结果不明</Checkbox>
    </div>
    {error && <Alert type="error" title={error} />}
    {data && !data.items.length && <p className={s.muted}>暂无匹配的投递记录</p>}
    {data?.items.map(v => <div key={v.id} className={s.row}>
      <div className={s.grow}>
        <strong>{kinds[v.kind]}</strong> · {time(v.at)} · 已尝试 {v.attempts} 次
        <div className={s.code}>{v.id}</div>
        {v.reason && <span>{causes[v.reason]}</span>}
        {v.nextAt > 0 && v.attempts > 0 && <div>计划重试 {time(v.nextAt)}</div>}
      </div>
      <Tag color={v.state === 'sent' ? 'green' : ['failed', 'unknown'].includes(v.state) ? 'orange' : 'default'}>{states[v.state]}</Tag>
      {manage && <div className={s.actions}>
        {(v.state === 'unknown' ? ['confirmed', 'abandoned'] : v.canRetry ? ['retry'] : []).map(action =>
          <Button key={action} onClick={() => review({ decision: { id: v.id, action }, item: v })}>{actions[action]}</Button>)}
      </div>}
    </div>)}
    <div className={s.actions}>
      {!!before && <Button onClick={() => jump(0)}>返回最新</Button>}
      {!!data?.next && <Button onClick={() => jump(data.next)}>更早记录</Button>}
    </div>
    {plan && <Sensitive client={client} title={actions[plan.decision.action]!} close={() => review(undefined)}
      danger={plan.decision.action === 'retry' ? '按原编号重发一封，可能重复送达。原邮箱、授权、通道或凭据版本失效将停止投递。' :
        '请先通过邮件服务器的投递编号核实结果。本次只记录核对结论，不会重新发信。'}
      acknowledge={() => client.call('mailReview', { decision: plan.decision })}
      unchanged={async () => {
        const page = await client.call('mailHistory', { before, failures, all })
        return page.items.some(item => item.id === plan.item.id && item.attempts === plan.item.attempts && item.state === plan.item.state)
      }}
      submit={async token => { await client.call('mailApply', { decision: plan.decision, token }); reload() }}>
      <Details values={[
        ['投递编号', plan.item.id], ['邮件类型', kinds[plan.item.kind]], ['当前状态', states[plan.item.state]],
        ['最近处理', time(plan.item.at)], ['已尝试', plan.item.attempts + ' 次'],
        ['接收范围', plan.decision.action !== 'retry' ? '不发信' : plan.item.kind === 'delivery' ?
          '仅本编号原收件人一人的原验证邮箱' : '仅本人当时验证的邮箱'],
        ['处理结果', plan.decision.action === 'retry' ? '原邮件重新排队' : states[plan.decision.action]],
      ]} />
    </Sensitive>}
  </Panel>
}
