import { useState } from 'react'
import { Button, Select } from 'antd'
import type { Client } from '../../api/client'
import type { Account, ModuleStatus } from '../../api/generated'
import { PageLink } from '../../patterns/Navigation'
import { useQuery } from '../../patterns/useQuery'
import { useRead } from '../../patterns/useRead'
import { useCapabilityClock } from '../authorization/useCapabilityClock'
import { delegation, holds } from '../authorization/delegation'
import { accessSummary, type FeatureCheck } from './readiness'
import { canInspect } from './member'
import { describe } from './moduleGuide'
import s from '../../patterns/Fields.module.css'

type Props = { client: Client; account: Account; item: ModuleStatus; list: ModuleStatus[]; checks: FeatureCheck[] }
export default function FeatureReadiness({ client, account, item, list, checks }: Props) {
  const [id, select] = useState('')
  const canDesign = account.permissions.includes('iam.roles')
  const inspect = account.permissions.includes('iam.members') &&
    (account.permissions.includes('iam.bindings') || account.permissions.includes('iam.effective_read'))
  const absent = item.requires.filter(dep => !list.some(v => v.id === dep && v.state === 'enabled'))
  const ready = item.state === 'enabled' && !absent.length
  const roles = useRead(client, 'authorization', canDesign)
  const members = useRead(client, 'members', inspect)
  const target = members.data?.find(v => v.id === id && canInspect(v))
  const mine = useRead(client, 'capabilities', !id && ready)
  const member = useQuery(client, 'effectivePermissions', { memberId: id }, !!target && ready)
  const failed = !!(id ? members.error || member.error || members.data && !target || member.data && !member.data.length : mine.error)
  const actual = id ? member.data?.find(v => v.memberId === id) : mine.data
  const { expired } = useCapabilityClock(actual, id ? member.reload : mine.reload)
  const refresh = () => { roles.reload(); members.reload(); mine.reload(); member.reload() }
  return <section aria-label="功能授权自检" className={s.stack}>
    <div className={s.actions}><strong>功能授权自检</strong><Button onClick={refresh}>重新核对权限</Button></div>
    <div>已安装 · {item.state === 'enabled' ? '已启用' : item.state === 'draining' ? '正在排空' : '尚未启用'} · {absent.length ?
      '依赖未就绪 · ' + absent.map(dep => describe(dep).title).join('、') : '依赖已满足'}</div>
    {inspect ? <label className={s.field}>核对成员<Select aria-label="核对成员" showSearch={{ optionFilterProp: 'label' }}
      value={id} onChange={select} options={[{ value: '', label: '本人' }, ...(members.data ?? [])
        .filter(v => canInspect(v) && v.id !== account.member.id).map(v => ({ value: v.id, label: v.displayName + ' · ' + v.handle }))]} /></label>
      : <div>仅核对本人。查看其他成员需要成员管理和权限试算权限。</div>}
    {members.error && <div>无法读取成员，请重新核对权限。</div>}
    {checks.map(v => {
      const points = [...v.points, ...v.objects]
      const available = points.map(key => roles.data?.permissions.find(p => p.id === key))
      const problems = available.flatMap((p, i) => !p ? [points[i] + ' 未安装'] :
        !holds(p) ? [p.id + ' v' + p.version + ' · ' + delegation(p, false)] : [])
      const design = !canDesign ? '无角色管理权限，请联系管理员' : roles.error ? '读取失败，请重新核对' :
        !roles.data ? '核对中…' : problems.length ? '不可委派 · ' + problems.join('、') :
          available.some(p => p?.delegation === 'limited') ? '仅限委派范围和有效期' : '具备所需委派上限'
      const use = !ready ? '模块和依赖启用后再检查' : failed ?
        '无法试算，请核对成员或权限' : expired ? '试算结果已过期，请重新核对' : actual ? accessSummary(actual, v, !!id) : '核对中…'
      return <article className={s.stack} key={v.name} aria-label={v.name}>
        <strong>{v.name}</strong>
        <div className={s.code}>{points.join(' · ')}</div>
        <div className={s.wrap}>我的委派资格 · {design}</div>
        <div className={s.wrap}>{id ? '所选成员' : '本人'}业务权限 · {use}</div>
      </article>
    })}
    <div className={s.muted}>只检查权限，具体可用对象和有效期以业务页为准。若缺少权限，请将上方标识和所需对象范围交给空间管理员。</div>
    <div className={s.actions}>
      <PageLink to="roles" label="核对角色与上限" />
      <PageLink to="grants" label="查看成员授权" />
      <PageLink to="effective" label="按对象试算" />
    </div>
  </section>
}
