import { useState } from 'react'
import { Button, Input, Select } from 'antd'
import s from '../../patterns/Fields.module.css'

type Template = 'git' | 'build' | 'registry' | 'hook' | 'smtp'
type Props = { initial: Exclude<Template, 'build'>; target: string; pick: (target: string) => void }

const alias = /^[a-z][a-z0-9_]{0,39}$/
const id = /^[A-Z2-7]{26}$/
const hints = {
  git: '代码来源使用 git.<来源别名>，构建使用 build.<构建配置编号>。',
  registry: '私有镜像仓库使用 registry.<仓库标识>，请向宿主管理员核对标识。',
  hook: '代码回调使用 hook.<项目编号>.<仓库别名>。',
  smtp: '发信使用 smtp.<小写主机名>.<端口>，请与邮件管理员核对完整目标。',
}

function format(type: Template, value: string, project: string, port: number) {
  switch (type) {
    case 'git': return alias.test(value) && 'git.' + value
    case 'build': return id.test(value) && 'build.' + value
    case 'registry': return /^[a-zA-Z0-9][a-zA-Z0-9_.-]{1,118}$/.test(value) && 'registry.' + value
    case 'hook': return id.test(project) && alias.test(value) && 'hook.' + project + '.' + value
    case 'smtp': {
      const labels = value.toLowerCase().split('.')
      return labels.length >= 2 && !/^\d+\.\d+\.\d+\.\d+$/.test(value) &&
        labels.every(v => /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(v)) && 'smtp.' + labels.join('.') + '.' + port
    }
  }
}

export default function TargetTemplate({ initial, target, pick }: Props) {
  const [type, select] = useState<Template>(initial)
  const [value, setValue] = useState('')
  const [project, setProject] = useState('')
  const [port, setPort] = useState(465)
  const candidate = format(type, value.trim(), project.trim(), port)
  const generated = candidate && candidate.length <= 128 ? candidate : ''
  const label = { git: '来源别名', build: '构建配置编号', registry: '仓库标识', hook: '仓库别名', smtp: 'SMTP 主机名' }[type]
  const example = { git: 'origin', build: '26 位编号', registry: 'team', hook: 'main', smtp: 'smtp.example.org' }[type]
  function clearGenerated() {
    if (generated && generated === target) pick('')
  }
  return <>
    <div className={s.muted}>{hints[initial]} 也可手工填写目标标识。</div>
    <details>
      <summary>按格式填写目标</summary>
      <div className={s.stack}>
        <div className={s.fields}>
          {initial === 'git' && <label className={s.field}>任务模板
            <Select aria-label="任务模板" value={type} onChange={v => { clearGenerated(); select(v); setValue('') }}
              options={[{ value: 'git', label: '代码来源' }, { value: 'build', label: '构建配置' }]} />
          </label>}
          {type === 'hook' && <label className={s.field}>项目编号
            <Input autoComplete="off" placeholder="26 位编号" value={project}
              onChange={e => { clearGenerated(); setProject(e.target.value) }} />
          </label>}
          <label className={s.field}>{label}
            <Input autoComplete="off" placeholder={example} value={value}
              onChange={e => { clearGenerated(); setValue(e.target.value) }} />
          </label>
          {type === 'smtp' && <label className={s.field}>发信端口
            <Select aria-label="发信端口" value={port} options={[{ value: 465, label: '465 · TLS' }, { value: 587, label: '587 · STARTTLS' }]}
              onChange={v => { clearGenerated(); setPort(v) }} />
          </label>}
        </div>
        <div className={s.code} aria-live="polite">{generated || '请核对格式和长度，只填标识，不填密钥或网址。'}</div>
        <div><Button disabled={!generated || generated === target}
          onClick={() => generated && pick(generated)}>填入目标标识</Button></div>
      </div>
    </details>
  </>
}
