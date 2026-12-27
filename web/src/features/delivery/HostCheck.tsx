import { Alert, Button, Tag } from 'antd'
import type { Client } from '../../api/client'
import type { ProjectUse } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import s from '../../patterns/Fields.module.css'

const problem: Record<string, string> = {
  reference: '引用已变化或缺少自动化授权，请在项目中重新选择服务器。',
  offline: '服务器接入当前不可用，请检查 SSH 模块。',
  ssh: 'SSH 身份不可用，请核对端点、主机指纹、登录凭据和连接授权。',
  root: '构建不允许使用 root，请配置专用 SSH 账号。',
  production: '此服务器用于生产部署，请选择隔离的构建机。',
  changed: '接入身份或策略有变化，请重新核对服务器用途。'
}

export default function HostCheck({ client, machine, deploy, retry }: {
  client: Client; machine: ProjectUse; deploy?: boolean; retry?: () => void
}) {
  const { data, reload, error } = useQuery(client, 'deliveryHostCheck', machine, true)
  const check = () => { reload(); retry?.() }
  if (error) return <Alert type="warning" title="暂时无法核对服务器配置" description={error}
    action={<Button size="small" onClick={check}>重新检查</Button>} />
  if (!data) return <span role="status">正在核对服务器用途…</span>
  const state = deploy ? data.deploy : data.build
  const role = deploy ? '部署' : '构建'
  const ready = ['ready', 'test', 'production'].includes(state) && (deploy || state === 'ready')
  const tab = state === 'ssh' || state === 'root' ? 'ssh' : state === 'reference' ? 'overview' : 'delivery'
  const label = ready ? role + '配置就绪' : state === 'disabled' ?
    '此 SSH 身份未启用' + role + '用途，请在服务器详情设置。' :
    problem[state] ?? '缺少' + role + '配置权限，请联系项目管理员。'
  return <div className={s.actions} aria-live="polite">
    {ready ? <Tag color="green">{label}</Tag> : <span role="alert">{label}</span>}
    {state && state !== 'reference' && <PageLink to="servers" params={{ server: machine.target, tab }}
      label={tab === 'ssh' ? '核对 SSH 接入' : '核对服务器用途'} newTab />}
    <Button size="small" onClick={check}>重新检查</Button>
  </div>
}
