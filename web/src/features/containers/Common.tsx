import { Select, Tag, Typography } from 'antd'
import type { ContainerHost, ContainerItem, ContainerMount, ContainerOperation } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import s from '../../patterns/Fields.module.css'

export const target = ({ projectId, targetId, revision }: ContainerHost) => ({ projectId, targetId, revision })
export const reference = (host: ContainerHost) => host.targetId + '@' + host.revision
export function sameHost(a:ContainerHost, b:ContainerHost) {
  return a.projectId===b.projectId && a.targetId===b.targetId && a.revision===b.revision &&
    a.engine===b.engine && a.fingerprint===b.fingerprint && a.stage===b.stage && a.platform===b.platform &&
    a.credentialVersion===b.credentialVersion && a.policyRevision===b.policyRevision
}
export const stage = (host: ContainerHost) => !host.projectId ? '独立服务器' : host.stage === 'production' ? '生产' : '测试'
export const stamp = (time: number) => new Date(time).toLocaleString()
export const active = (item: ContainerOperation) => ['queued', 'running', 'inspecting'].includes(item.state)
export const runtimeIssue = (v: ContainerItem) => v.health === 'unhealthy' || ['dead', 'restarting'].includes(v.state) ||
  v.state === 'exited' && v.exitCode !== 0
export function ContainerLogLink({ host, name, label = '查看日志' }: { host: ContainerHost; name: string; label?: string }) {
  return <PageLink to="logs" label={label} params={host.targetId.startsWith('server.') ?
    { server: host.targetId.slice('server.'.length), container: name } :
    { project: host.projectId, target: host.targetId, container: name }} />
}
export const status: Record<string, string> = {
  removed: '已删除', running: '运行中', created: '已创建', exited: '已退出', paused: '已暂停', restarting: '重启中',
  healthy: '健康', unhealthy: '异常', starting: '启动中', dead: '已终止',
}
export const kind: Record<string, string> = {
  registry_copy: '仓库同步', image_distribution: '镜像分发',
  rename: '重命名容器', remove_container: '删除已停止容器',
  recreate:'重建容器', recover:'恢复旧容器',
  protect_image:'保护镜像', unprotect_image:'解除镜像保护', protect_volume:'保护卷', unprotect_volume:'解除卷保护', remove_volume:'删除空闲卷',
  archive: '保存到服务器目录', create: '创建容器', start: '启动容器', stop: '停止容器', restart: '重启容器',
  capture: '应用打包', restore: '应用恢复', build: '构建镜像', dockerfile: 'Dockerfile 构建镜像', push: '推送镜像', pull: '拉取镜像',
  tag: '添加镜像标签', untag: '移除镜像标签', remove: '删除镜像', export: '导出镜像', import: '导入镜像', deploy: '部署测试容器', compose: '发布服务栈', record: '登记镜像版本',
}
const states: Record<string, string> = {
  preview: '待确认', pending: '历史记录', approved: '历史记录', rejected: '历史记录', withdrawn: '历史记录',
  queued: '已排队', running: '执行中', inspecting: '核对中', review: '需人工核对', abandoned: '已结束跟踪',
  failed: '未完成', success: '核验通过',
}

export function Summary({ item: v }: { item: ContainerOperation }) {
  const expired = v.state === 'preview' && Date.now() >= v.expiresAt
  const color = v.state === 'success' ? 'success' : ['review', 'failed'].includes(v.state) ? 'error' : active(v) ? 'processing' : 'default'
  return <div className={s.grow}>
    <div className={s.actions}><Tag color={color}>{expired ? '已过期' : states[v.state] ?? v.state}</Tag>
      <strong>{kind[v.kind] ?? v.kind} {v.name}</strong>
      <span>{v.transfer && !v.host.targetId ? '项目仓库' : stage(v.host) + ' · ' + v.host.name}</span>
    </div>
    <div className={s.code}>{stamp(v.createdAt)} · {v.id} · 修订 {v.revision}</div>
  </div>
}

export function Code({ label, value }: { label: string, value: string }) {
  if (!value) return null
  return <div className={s.code}>{label}　<Typography.Text className={s.code} copyable>{value}</Typography.Text></div>
}

export function Hosts({ hosts, host, choose, label }: {
  hosts: ContainerHost[], host?: ContainerHost, choose: (v: string) => void, label: string
}) {
  return <label className={s.field}>{label}
    <Select aria-label={label} placeholder="请选择已核验的主机" value={host?.targetId}
      showSearch={{ optionFilterProp: 'label' }} onChange={choose}
      options={hosts.map(h => ({ value: h.targetId, label: h.name + ' · ' + stage(h) + ' · ' + h.platform }))} />
  </label>
}

export function HostFacts({ host }: { host: ContainerHost }) {
  return <div className={s.note}>
    <div className={s.actions}>
      <Tag color={host.stage === 'production' ? 'warning' : 'blue'}>{stage(host)}</Tag>
      <strong>{host.name}</strong>{host.platform} · 策略修订 {host.policyRevision} · SSH 凭据版本 {host.credentialVersion}
    </div>
    <Code label="目标" value={reference(host)} />
    <Code label="引擎" value={host.engine} />
    <div className={s.code}>SSH 指纹　{host.fingerprint}</div>
  </div>
}

export function Mounts({ items }: { items: ContainerMount[] }) {
  if (!items.length) return <div className={s.muted}>无挂载</div>
  return <div>{items.map((m, i) => <div key={i} className={s.row}>
    <Tag color={m.access === 'rw' ? 'warning' : 'default'}>{m.access === 'rw' ? '读写' : m.access === 'ro' ? '只读' : '权限未知'}</Tag>
    <div className={s.grow}>{m.type === 'volume' ? '命名卷' : m.type}　{m.sourceName && m.sourceName + ' → '}{m.name}
      <div className={s.code}>{m.destination}</div>
    </div>
  </div>)}</div>
}
