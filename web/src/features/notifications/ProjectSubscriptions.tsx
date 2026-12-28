import { Checkbox, Input } from 'antd'
import type { NotificationProject, NotificationSubscription } from '../../api/generated'
import { stageNames, toggleStage } from './projectResults'
import s from '../../patterns/Fields.module.css'

type Props = {
  projects: NotificationProject[]
  prefs: NotificationSubscription
  busy: boolean
  search: string
  find: (text: string) => void
  save: (v: NotificationSubscription) => void
}

export default function ProjectSubscriptions({ projects, prefs, busy, search, find, save }: Props) {
  const selected = prefs.projectStages ?? []
  const active = new Set(selected.map(v => v.projectId + '.' + v.stage))
  const term = search.trim().toLowerCase()
  const rows = projects.filter(v => v.name.toLowerCase().includes(term) || v.id.toLowerCase().includes(term))
  return <section className={s.stack} aria-label="项目自动任务订阅">
    <div className={s.row}>
      <strong className={s.grow}>项目自动任务 · 已订阅 {selected.length} 项</strong>
      {projects.length > 5 && <Input aria-label="查找订阅项目" allowClear placeholder="按项目名或编号查找" value={search} onChange={e => find(e.target.value)} />}
    </div>
    <div className={s.muted}>仅接收订阅后的自动任务结果。回滚需确认已恢复上一版本或原 Compose 实例。项目邮件需在下方单独开启，沿用订阅级别。</div>
    {!rows.length && <span className={s.muted}>没有匹配的项目</span>}
    {rows.map(project => <div key={project.id} className={s.row} role="group" aria-label={project.name}>
      <div className={s.grow}>
        <span>{project.name}</span>
        <div className={s.muted} title={project.id}>{project.id.slice(0, 8)}</div>
      </div>
      <div className={s.actions}>
        {project.stages.map(stage => <Checkbox key={stage} aria-label={project.name + ' ' + stageNames[stage]} disabled={busy}
          checked={active.has(project.id + '.' + stage)}
          onChange={e => save({ ...prefs, projectStages: toggleStage(selected, project.id, stage, e.target.checked) })}>
          {stageNames[stage]}
        </Checkbox>)}
      </div>
    </div>)}
  </section>
}
