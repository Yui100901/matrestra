import { Button, Tag } from 'antd'
import type { ModuleCheck, ModuleStatus } from '../../api/generated'
import { useNavigation } from '../../patterns/Navigation'
import { moduleName } from './moduleGuide'
import { settings, status, type CheckTarget } from './hostSettings'
import s from '../../patterns/Fields.module.css'

function Summary({ check }: { check: ModuleCheck }) {
  const setting = settings[check.code]
  if (!setting) return null
  return <span>{setting.name} <Tag color={check.ready ? 'green' : setting.optional ? undefined : 'orange'}>{status(check)}</Tag></span>
}

export function HostChecks({ item, target }: { item: ModuleStatus; target?: CheckTarget }) {
  const { hasReturn } = useNavigation()
  const rows = item.checks?.filter(c => settings[c.code]?.module === item.id)
  if (!rows?.length) return null
  return <section aria-label="宿主环境配置">
    <strong>宿主环境托管 · 只读</strong>
    <div className={s.muted}>由部署人员在进程环境配置并重启服务。此处只显示本机加载状态，不测试连接。</div>
    {rows.map(c => {
      const setting = settings[c.code]!
      const current = target?.check === c.code
      return <div key={c.code} role="group" aria-label={setting.name} aria-current={current || undefined}
        className={current ? s.row + ' ' + s.note : s.row} tabIndex={current ? -1 : undefined}>
        <div className={s.grow}>
          <Summary check={c} />
          <div className={s.code}>{setting.variables}</div>
        </div>
        <div className={s.grow}>{c.ready ? setting.yes : setting.no}</div>
        {current && <div className={s.stack} style={{ flexBasis: '100%' }}>
          <span>请由部署管理员在宿主进程环境中{target.instruction}。重启服务后点击「刷新」复核加载状态，再回到业务页核对可用性。</span>
          {item.id === 'delivery' && <span className={s.muted}>数量为宿主加载总数，当前项目能使用的范围还取决于空间、项目配置和权限。</span>}
          {hasReturn && <div><Button onClick={() => history.back()}>返回来源页</Button></div>}
        </div>}
      </div>
    })}
  </section>
}

const reviewLabels: Record<string, string> = { review_jobs: '待核对作业', review_events: '待核对事件', drain_receipts: '排空中待收回执' }

export function HostOverview({ item, list, locate }: { item: ModuleStatus; list: ModuleStatus[]; locate: (id: string) => void }) {
  const modules = list.filter(m => m.checks?.some(c => settings[c.code]))
  return <>
    {!!modules.length && <section aria-label="宿主配置概览">
      <strong>宿主配置概览</strong>
      <div className={s.muted}>仅列出当前安装包。点击模块查看环境变量名称和用途。配置数量与启停状态分开核对。</div>
      {modules.map(m => <div className={s.row} key={m.id}>
        <Button size="small" onClick={() => locate(m.id)}>{moduleName(m.id)}</Button>
        <div className={s.actions}>{m.checks?.map(c => <Summary key={c.code} check={c} />)}</div>
      </div>)}
    </section>}
    <section aria-label="当前空间待核对项目">
      <strong>当前空间待核对项目</strong>
      <div className={s.actions}>{item.checks?.map(c => reviewLabels[c.code] &&
        <span key={c.code}>{reviewLabels[c.code]} <Tag color={c.ready ? undefined : 'orange'}>{c.count}</Tag></span>)}</div>
      <div className={s.muted}>不含正常排队和执行中的任务。数量只用于排查，处理前请核实真实执行结果。</div>
    </section>
    <section aria-label="离线运维指引">
      <strong>离线运维指引</strong>
      <p>下列操作由有宿主权限的人员在 matrestra 命令行执行。控制台不读取备份目录或密钥。当前没有可核验的最近备份台账。</p>
      <ul>
        <li>停服后用 <code>backup create</code> 创建一致性备份。用 <code>backup verify</code> 校验指定副本，恢复时用 <code>backup restore</code> 写入新目录。</li>
        <li>停服后用 <code>reconcile list</code> 查看全量待核对项，按业务回执对账。确认前避免重复执行。</li>
        <li>缩减安装包前先停用并排空，再对支持保留历史的模块（当前仅节点）停服执行 <code>archive-module</code> 保留历史。停用不清表。</li>
        <li>升级后需要追加委派上限时，停服后核实权限范围，再使用 <code>adopt-permission</code>。</li>
      </ul>
    </section>
  </>
}
