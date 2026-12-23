import { useState } from 'react'
import { Alert, Button, Checkbox, Form, Input, Select } from 'antd'
import { DownOutlined, RightOutlined, SearchOutlined } from '@ant-design/icons'
import { PageHeader, Panel, Status } from '../../ui'
import { Details, Review } from '../../patterns/Review'
import type { SampleScope } from '../../api/generated'
import type { LabProps } from './data'
import s from './Roles.module.css'

const labels = { project: '项目', environment: '环境', node: '节点' }
const fields = Object.keys(labels) as (keyof SampleScope)[]

export default function Roles({ data, dirty, editable, save }: LabProps) {
  const { role, permissions, scopes } = data
  const [draft, setDraft] = useState(role)
  const [query, setQuery] = useState('')
  const [closed, setClosed] = useState<string[]>([])
  const [review, setReview] = useState(false)
  const [conflict, setConflict] = useState(false)
  const { project, environment, node } = draft.scope
  const complete = Boolean(project && environment && node && draft.permissions.length)
  const selected = permissions.filter(p => draft.permissions.includes(p.id))
  const risk = selected.some(p => p.risk) || environment === '生产环境'
  const visible = permissions.filter(p => (p.label + p.group).includes(query.trim()))
  const groups = [...new Set(visible.map(p => p.group))]
  const changed = JSON.stringify(role) !== JSON.stringify(draft)

  function update(next: typeof role) {
    if (!editable) return
    setDraft(next)
    dirty(JSON.stringify(role) !== JSON.stringify(next))
  }
  function toggle(ids: string[], checked: boolean) {
    const next = permissions.filter(p => ids.includes(p.id) ? checked : draft.permissions.includes(p.id))
    update({ ...draft, permissions: next.map(p => p.id) })
  }
  function choices(key: keyof SampleScope) {
    const subset = scopes.filter(scope =>
      (key === 'project' || scope.project === project) && (key !== 'node' || scope.environment === environment))
    return [...new Set(subset.map(row => row[key]))].map(value => ({ label: value, value }))
  }
  function changeScope(key: keyof SampleScope, value: string) {
    const scope = key === 'project' ? { project: value, environment: '', node: '' }
      : key === 'environment' ? { project, environment: value, node: '' } : { project, environment, node: value }
    update({ ...draft, scope })
  }

  return <>
    <PageHeader title="角色权限" description={`${role.name} · 修订 ${role.revision}`} actions={
      editable ? <Button disabled={!changed} onClick={() => { update(role); setConflict(false) }}>重置修改</Button>
        : <Status>只读访问</Status>
    } />
    <div className={s.columns}>
      <Panel title="权限清单" extra={<Status tone="success">已选 {selected.length} / {permissions.length}</Status>}>
        <Input allowClear prefix={<SearchOutlined />} aria-label="搜索权限" placeholder="搜索模块或权限点"
          value={query} onChange={e => setQuery(e.target.value)} />
        {!groups.length && <p role="status">没有匹配的权限</p>}
        {groups.map(group => {
          const all = permissions.filter(p => p.group === group)
          const shown = visible.filter(p => p.group === group)
          const count = all.filter(p => draft.permissions.includes(p.id)).length
          const checked = count === all.length
          const collapsed = closed.includes(group)
          return <section className={s.group} key={group} aria-label={group}>
            <div className={s.groupHead}>
              <Button type="text" aria-label={group + (collapsed ? '展开' : '折叠')} aria-expanded={!collapsed}
                icon={collapsed ? <RightOutlined /> : <DownOutlined />}
                onClick={() => setClosed(collapsed ? closed.filter(s => s !== group) : [...closed, group])} />
              <Checkbox checked={checked} indeterminate={count > 0 && !checked}
                disabled={!editable || shown.length !== all.length}
                onChange={e => toggle(all.map(p => p.id), e.target.checked)}>{group}</Checkbox>
              <span className={s.count}>{count} / {all.length}</span>
            </div>
            {!collapsed && <div className={s.leaves}>
              {shown.map(p => <div className={s.leaf} key={p.id}>
                <Checkbox disabled={!editable} checked={draft.permissions.includes(p.id)}
                  onChange={e => toggle([p.id], e.target.checked)}>{p.label}</Checkbox>
                {p.risk && <Status tone="danger">高风险</Status>}
              </div>)}
            </div>}
          </section>
        })}
      </Panel>
      <Panel title="生效范围">
        <Form layout="vertical" requiredMark={false}>
          {fields.map(key => <Form.Item key={key} label={labels[key]} htmlFor={'scope-' + key}>
            <Select id={'scope-' + key} aria-label={labels[key]} placeholder={'请选择' + labels[key]}
              options={choices(key)} value={draft.scope[key] || undefined}
              disabled={!editable || !choices(key).length} onChange={value => changeScope(key, value)} />
          </Form.Item>)}
        </Form>
        <div className={s.summary}>
          <strong>授权预览</strong>
          <span>{[project, environment, node].filter(Boolean).join(' / ')}</span>
          <span>{selected.map(p => p.label).join('、') || '请至少选择一项权限'}</span>
        </div>
        {risk && <Alert type="warning" title="涉及高风险权限或生产范围" showIcon />}
        {conflict && <Alert type="error" title="修订已变化，已保留输入，请核对后重试" showIcon />}
        <div className={s.submit}>
          <Button type="primary" data-probe="action" block disabled={!editable || !complete}
            onClick={() => setReview(true)}>预览授权</Button>
        </div>
      </Panel>
    </div>
    <Review open={review} title="确认授权范围" action="确认授权" close={() => setReview(false)}
      danger={risk ? '高风险授权，请复核权限和目标节点' : undefined}
      confirm={async () => {
        const next = { ...draft, revision: role.revision + 1 }
        if (editable && complete && await save({ ...data, role: next })) {
          setDraft(next)
          setConflict(false)
        } else setConflict(true)
        setReview(false)
      }}>
      <Details values={[['角色', draft.name], ['范围', [project, environment, node].join(' / ')],
        ['权限', selected.map(p => p.label).join('、')]]} />
    </Review>
  </>
}
