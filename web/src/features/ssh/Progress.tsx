import type { SSHDetail } from '../../api/generated'
import { Status } from '../../ui'
import s from '../../patterns/Fields.module.css'
import css from './Progress.module.css'

export const states: Record<string, string> = {
  unconfigured: '未配置', unverified: '等待观测', pending: '待核验', trusted: '已信任', changed: '主机指纹变化，已阻断',
  stale: '节点已变更，请重新配置', connected: '只读连通测试通过', unreachable: '连接超时或不可达',
  credential_expired: '凭据版本不可用', authentication_failed: '认证失败，请核对用户名和凭据版本',
}

export default function Progress({ detail, endpoints }: { detail: SSHDetail; endpoints: number }) {
  const { binding: b, staleCredential, referenceReady, actions, probeStatus } = detail
  const configured = !!b.address && b.state !== 'stale' && !staleCredential
  const trusted = b.state === 'trusted'
  const verified = configured && trusted && probeStatus === 'connected'
  const checkRef = actions.some(a => ['ssh.manage', 'ssh.probe', 'ssh.use', 'ssh.collect'].includes(a))
  const steps = [
    { label: '连接端点', done: !!endpoints, text: endpoints ? endpoints + ' 个 SSH 端点' : '待登记地址和端口' },
    { label: '绑定用户和凭据', done: configured, text: staleCredential ? '重新选择有效版本' :
      !configured ? '待选择端点和凭据' : checkRef && !referenceReady ? '已绑定，当前账号缺少可用引用' : '已绑定版本 ' + b.version },
    { label: '发现指纹', done: !!b.observed.fingerprint && b.state !== 'stale',
      text: !b.observed.fingerprint || b.state === 'stale' ? '仅观测，不登录' : b.observed.algorithm },
    { label: '核对身份', done: trusted, text: trusted ? '已核对完整指纹' :
      b.state === 'changed' ? '已阻断，需独立核实换钥' : '通过独立可信渠道核对' },
    { label: '连通测试', done: verified, text: verified ? '上次测试通过' : probeStatus ? '上次测试未通过' : '未测试，不执行命令' },
  ]
  return <ol className={css.steps} aria-label="服务器接入进度">
    {steps.map((step, index) => <li key={step.label}>
      <Status tone={step.done ? 'success' : 'neutral'}>{index + 1} · {step.label}</Status>
      <div className={s.muted}>{step.text}</div>
    </li>)}
  </ol>
}
