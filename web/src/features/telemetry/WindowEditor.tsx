import { useId, useState } from 'react'
import { Alert, Button, Checkbox, Input, Modal } from 'antd'
import type { WindowStatus } from '../../api/generated'
import { Failure } from '../../api/client'
import { fieldName } from '../../patterns/deviceFields'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { useQuery } from '../../patterns/useQuery'
import { LoadState } from '../../ui'
import { ErrorLine, type Selection } from './common'
import { rangeHint, validateWindow, type Limits } from './windowRules'
import s from '../../patterns/Fields.module.css'

export default function WindowEditor({ node, status, name, close }: {
  node: Selection; status?: WindowStatus; name: string; close: (refresh: boolean) => void
}) {
  const initial = status?.policy
  // Keep typed text, including an empty field. A numeric control that clamps
  // on blur can otherwise make an invalid duration or an empty bound valid.
  const [values, edit] = useState<Limits>({
    above: String(initial?.above ?? 30), below: String(initial?.below ?? 28), seconds: String(initial?.seconds ?? 60),
  })
  const [enabled, toggle] = useState(initial?.enabled ?? true)
  const [conflict, recheck] = useState(false)
  const [accepted, accept] = useState(false)
  const { run, busy, error, clear } = useAction()
  const id = useId()
  useDraft(true)
  const schema = useQuery(node.client, 'telemetryRead', { id: node.id })
  const board = useQuery(node.client, 'eventBoard', { id: node.id }, conflict)
  const field = schema.data?.node.id === node.id ? schema.data.properties.find(p => p.field.key === name &&
    (p.field.type === 'number' || p.field.type === 'integer'))?.field : undefined
  const current = conflict ? board.data?.windows.find(w => w.policy.key === name)?.policy : initial
  const changed = conflict || schema.data && schema.data.node.revision !== (initial?.nodeRevision ?? node.revision)
  const unavailable = !field || conflict && !board.data?.fields.includes('property.' + name)
  const problem = schema.error || board.error
  const checked = field && validateWindow(field, values)
  const blocked = busy || !!problem || unavailable || !checked?.valid || !!changed && !accepted
  function reload() {
    accept(false)
    recheck(true)
    schema.reload()
    board.reload()
  }
  function submit() {
    if (blocked || !schema.data || !checked) return
    const rule = { nodeId: node.id, nodeRevision: schema.data.node.revision, key: name, revision: current?.revision ?? 0,
      above: checked.above, below: checked.below, seconds: checked.seconds, enabled }
    void run(async () => {
      try {
        await node.client.call('eventWindow', rule)
        close(true)
      } catch (err) {
        if (err instanceof Failure && err.status === 409) reload()
        else throw err
      }
    })
  }
  function input(key: keyof Limits, label: string) {
    const message = checked?.errors[key]
    const hint = key === 'seconds' ? '1–86400' : field?.unit
    return <label className={s.field}>{label}{hint && '（' + hint + '）'}
      <Input aria-label={label} inputMode={key === 'seconds' ? 'numeric' : 'decimal'} value={values[key]}
        disabled={busy} status={message ? 'error' : undefined} aria-invalid={!!message}
        aria-describedby={message ? id + key : undefined} onPressEnter={submit}
        onChange={e => { clear(); edit({ ...values, [key]: e.target.value }) }} />
      {message && <span className={s.problem} id={id + key} aria-live="polite">{message}</span>}
    </label>
  }
  return <Modal open title={'告警窗口 · ' + fieldName(name)} okText="保存窗口" cancelText="取消"
    onOk={submit} okButtonProps={{ disabled: blocked }} confirmLoading={busy} onCancel={() => { if (!busy) close(conflict) }}>
    {problem ? <ErrorLine error={problem} retry={reload} /> : !schema.data || conflict && !board.data ?
      <LoadState state="loading" /> : unavailable || !field ?
      <Alert type="warning" title="原字段不可用，请取消后重新选择。" /> :
      <div className={s.stack}>
        <div className={s.note}>
          <strong>{rangeHint(field)}</strong>
          <div>连续高于上界满指定秒数后告警一次，低于下界后恢复。等于边界不会触发或恢复。样本过期暂停计时。</div>
        </div>
        {changed && <Alert type="warning" title="设备定义或告警窗口已变更，已加载最新配置。"
          description={<div>
            {current ? '现有上界 ' + current.above + '，下界 ' + current.below + '，持续 ' + current.seconds +
              ' 秒，' + (current.enabled ? '已启用' : '未启用') : '当前尚未设置窗口。'}
            <div>已保留输入，请核对单位和范围后再保存。</div>
            {!accepted && <Button onClick={() => accept(true)}>已核对最新配置</Button>}
          </div>} />}
        <div className={s.fields}>
          {input('above', '上界')}{input('below', '下界')}{input('seconds', '持续秒数')}
        </div>
        <Checkbox checked={enabled} disabled={busy} onChange={e => toggle(e.target.checked)}>启用窗口</Checkbox>
        <span className={s.muted}>保存后从下一次可信回报重新判断。</span>
        {error && <Alert type="error" title={error} />}
      </div>}
  </Modal>
}
