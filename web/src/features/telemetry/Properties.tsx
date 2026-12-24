import { useEffect, useState } from 'react'
import { Alert, Button, Input, Modal, Select } from 'antd'
import type { PropertyState } from '../../api/generated'
import { useAction } from '../../patterns/useAction'
import { useDraft } from '../../patterns/useDraft'
import { useQuery } from '../../patterns/useQuery'
import { fieldName, problem } from '../../patterns/deviceFields'
import { LoadState, Panel, Status } from '../../ui'
import { ErrorLine, time, type Selection } from './common'
import s from '../../patterns/Fields.module.css'
import styles from './Telemetry.module.css'

const display = (json: string) => {
  const value = JSON.parse(json)
  return typeof value === 'string' ? value || '空字符串' : json
}

function Edit({ node, item, close, saved }: {
  node: Selection; item: PropertyState; close: () => void; saved: () => void
}) {
  const { field, desired } = item
  const [input, change] = useState(desired ? String(JSON.parse(desired.valueJson)) : '')
  const { busy, run, error } = useAction()
  useDraft(true)
  const text = field.type === 'string'
  const message = problem({ ...field, required: !text }, input)
  const valid = !message
  function save() {
    if (!valid) return
    void run(async () => {
      await node.client.call('telemetryDesire', { nodeId: node.id, nodeRevision: node.revision, key: field.key,
        revision: desired?.revision ?? 0, valueJson: text ? JSON.stringify(input) : input })
      saved()
    })
  }
  return <Modal open title={'记录期望值 · ' + fieldName(field.key)} okText="保存期望值" cancelText="取消"
    onOk={save} okButtonProps={{ disabled: !valid }} onCancel={close} confirmLoading={busy}>
    <div className={s.stack}>
      <p>仅记录目标，设备不会收到控制指令。收到一致且新鲜的实际回报后显示已确认。</p>
      <label className={s.field}>期望值 {field.unit}
        {field.type === 'boolean' ? <Select aria-label="期望值" value={input || undefined}
          options={[{ label: '是', value: 'true' }, { label: '否', value: 'false' }]} onChange={change} />
          : <Input aria-label="期望值" value={input} onChange={e => change(e.target.value)}
            placeholder={text ? '输入文本' : field.type === 'integer' ? '输入整数' : '输入数值'} />}
      </label>
      {message && <span className={s.problem} aria-live="polite">{message}</span>}
      {error && <Alert type="error" showIcon title={error} />}
    </div>
  </Modal>
}

export default function Properties(node: Selection) {
  const { data, error, reload } = useQuery(node.client, 'telemetryRead', { id: node.id })
  const [now, tick] = useState(Date.now)
  const [draft, edit] = useState<PropertyState>()
  useEffect(() => {
    const timer = window.setInterval(() => tick(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [])
  if (error) return <ErrorLine error={error} retry={reload} />
  if (!data) return <LoadState state="loading" />
  return <Panel title="属性回报">
    {!data.properties.length ? <LoadState state="empty" /> : <div className={styles.grid}>
      {data.properties.map(item => {
        const { field, actual, desired } = item
        const stale = actual && (actual.stale || actual.freshUntil <= now)
        return <article aria-label={field.key} className={styles.card} key={field.key}>
          <div className={s.actions}><strong className={s.grow}>{fieldName(field.key)}</strong>
            {!actual ? <Status>暂无回报</Status> : stale ? <Status tone="danger">已过期</Status> :
              <Status tone="success">可信回报</Status>}
          </div>
          <dl className={styles.values}>
            <div><dt>实际值</dt><dd className={actual && !stale ? styles.active : s.muted}>{actual ? display(actual.valueJson) : '—'}
              {actual && <small>{field.unit}</small>}</dd></div>
            <div><dt>期望值</dt><dd>{desired ? display(desired.valueJson) : '—'}{desired && <small>{field.unit}</small>}</dd></div>
          </dl>
          <div className={s.muted}>
            <div>采样于 {actual ? time(actual.sampledAt) : '—'}</div>
            <div>有效至 {actual ? time(actual.freshUntil) : '—'}</div>
            {desired && <div>目标记录于 {time(desired.requestedAt)}</div>}
          </div>
          <footer>
            {desired && (desired.confirmed && !stale ? <Status tone="success">回报已确认</Status> : <Status tone="warning">状态待确认</Status>)}
            {node.rights.includes('telemetry.desire') && <Button size="small" onClick={() => edit(item)}>记录期望值</Button>}
          </footer>
        </article>
      })}
    </div>}
    {draft && <Edit item={draft} node={{ ...node, revision: data.node.revision }} close={() => edit(undefined)}
      saved={() => { edit(undefined); reload() }} />}
  </Panel>
}
