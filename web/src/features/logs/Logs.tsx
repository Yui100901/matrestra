import { useState } from 'react'
import { Alert, Button, Checkbox, Input, Select, Switch, Tag } from 'antd'
import CopyableID from '../../patterns/CopyableID'
import type { LogSource, LogSummary } from '../../api/generated'
import NextStep from '../../patterns/NextStep'
import { LoadState, PageHeader, Panel } from '../../ui'
import { useRead } from '../../patterns/useRead'
import { useDraft } from '../../patterns/useDraft'
import Sensitive from '../../patterns/Sensitive'
import type { Context } from '../account/Workspace'
import Targets from './Targets'
import { RunSummary } from './RunTarget'
import Viewer from './Viewer'
import s from '../../patterns/Fields.module.css'

const labels: Record<string, string> = { service: '服务观测', file: '主机文件', journal: '系统日志', task: '执行图任务', operation: '运维输出', build: '构建输出', container: '容器', device: '设备' }
const picks: Record<string, string> = { file: '/var/log/app/main.log', journal: 'example.service', device: '日志事件键，例如 log', container: '容器标识' }
const fresh = (): LogSource => ({ id: '', revision: 0, name: '', kind: 'service', target: '', selector: '', enabled: true })

export default function Logs({ account, client }: Context) {
  const create = account.permissions.includes('logs.create')
  const list = useRead(client, 'logSources')
  const [draft, edit] = useState<LogSource>()
  const [source, watch] = useState<LogSummary>()
  const [review, confirm] = useState<LogSource>()
  const [status, report] = useState('')
  useDraft(!!draft)
  function start(v: LogSource) {
    const { id, revision, name, kind, target, selector, enabled } = v
    watch(undefined)
    report('')
    edit({ id, revision, name, kind, target, selector, enabled })
  }
  const valid = draft?.name.trim() && draft.target.trim() && (!picks[draft.kind] || draft.selector.trim())
  return <div className={s.stack}>
    <PageHeader title="统一日志" description="多人共享同一采集源，按当前账号权限显示脱敏记录。"
      actions={!draft && create && <Button type="primary" onClick={() => start(fresh())}>登记日志源</Button>} />
    {list.error && <NextStep kind="error" message={list.error} retry={list.reload} />}
    {status && <Alert showIcon type="success" title={status} />}
    {draft ? <Panel title="采集设置">
      <div className={s.stack}>
        <div className={s.fields}>
          <label className={s.field}>来源名称<Input maxLength={80} value={draft.name} onChange={e => edit({ ...draft, name: e.target.value })} /></label>
          <div className={s.field}>来源类型<Select aria-label="来源类型" disabled={!!draft.id} value={draft.kind}
            options={list.data?.kinds.map(value => ({ value, label: labels[value] }))}
            onChange={kind => edit({ ...draft, kind, target: '', selector: '', notifyCollector: undefined })} /></div>
          {!draft.id && <Targets key={draft.kind} reviewing={!!review} account={account} client={client} kind={draft.kind} target={draft.target} pick={target => edit({ ...draft, target })} />}
          <label className={s.field}>目标标识<Input disabled={!!draft.id} value={draft.target} placeholder={draft.kind === 'service' ? '服务 ID' : draft.kind === 'task' ? '运行 ID' : '目标 ID'}
            onChange={e => edit({ ...draft, target: e.target.value.trim() })} /></label>
          {picks[draft.kind] && <label className={s.field}>采集位置<Input disabled={!!draft.id} placeholder={picks[draft.kind]} value={draft.selector}
            onChange={e => edit({ ...draft, selector: e.target.value.trim() })} /></label>}
        </div>
        {!review && draft.kind === 'task' && draft.target && <RunSummary account={account} client={client} target={draft.target} />}
        {draft.kind === 'device' && <>
          <div className={s.note}>采集位置填写设备已发布的事件键。事件须包含必填文本 level 和 message，可另传公开事件码 code。</div>
          <Checkbox checked={!!draft.notifyCollector} onChange={e => edit({ ...draft, notifyCollector: e.target.checked })}>
            允许执行图将匹配的设备事件通知发到我的站内收件箱（每次保存需重新勾选）
          </Checkbox>
        </>}
        <div className={s.actions}>允许采集<Switch aria-label="允许采集" checked={draft.enabled} onChange={enabled => edit({ ...draft, enabled })} /></div>
        <div className={s.muted}>目标与采集位置在登记后固定。启用时按当前成员及凭据版本重新授权。</div>
        <div className={s.actions}>
          <Button type="primary" disabled={!valid} onClick={() => confirm(draft)}>复核采集</Button>
          <Button onClick={() => edit(undefined)}>取消</Button>
        </div>
      </div>
    </Panel> : <div className={s.columns}>
      <Panel title="日志来源" extra={<Button onClick={() => { watch(undefined); void list.reload() }}>刷新</Button>}>
        {list.data ? list.data.items.length ? list.data.items.map(v => <div key={v.id} className={s.row}>
          <div className={s.grow}>
            <strong>{v.name}</strong> · {labels[v.kind]}
            <div className={s.code}>{v.target} {v.selector}</div>
            {v.kind === 'device' && v.available && v.canFilter && <div>执行图引用 <CopyableID value={v.id + '@' + v.revision} label="复制日志源及修订" />
              {v.notifyCollector && <Tag>采集人接收通知</Tag>}</div>}
            {!v.available && <Tag color="orange">{v.enabled ? '请核对采集授权或模块' : '已停用'}</Tag>}
          </div>
          {v.available && <Button onClick={() => watch(v)}>查看日志</Button>}
          {v.canManage && <Button onClick={() => start(v)}>设置</Button>}
        </div>) : create ?
          <NextStep kind="empty" message="先选择来源类型，再选择有权查看的目标或填写标识，复核采集范围。"
            action={<Button onClick={() => start(fresh())}>设置第一个来源</Button>} /> :
          <NextStep kind="readonly" message="请联系管理员分配日志读取范围，登记来源还需要日志源登记权限。" /> : !list.error && <LoadState state="loading" />}
      </Panel>
      {source && <Viewer key={source.id} client={client} source={source} close={() => watch(undefined)} />}
    </div>}
    {review && <Sensitive client={client} title="确认日志来源"
      danger={review.enabled ? '已授权的查看者可以通过本次采集身份读取脱敏内容。' : '此来源的订阅将失效。'}
      verify={proof => client.call('logReview', { proof, source: review })}
      submit={async token => {
        const v = await client.call('logApply', { token, source: review })
        edit(undefined)
        report('已保存 ' + v.name + ' · 修订 ' + v.revision)
        await list.reload()
      }} close={() => confirm(undefined)}>
      <div className={s.note}>{review.name} · {labels[review.kind]}<div className={s.code}>{review.target} {review.selector}</div></div>
      {review.kind === 'task' && <RunSummary account={account} client={client} target={review.target} />}
      {review.notifyCollector && review.enabled && <div>本次保存后，你将成为当前采集人并允许接收此来源的执行图通知。</div>}
    </Sensitive>}
  </div>
}
