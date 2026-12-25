import type { Capabilities } from '../../api/generated'

export type FeatureCheck = { name: string; points: string[]; objects: string[] }
const check = (name: string, points: string[], objects: string[] = []): FeatureCheck => ({ name, points, objects })
export const checksByModule = new Map<string, FeatureCheck[]>([
  ['nodes', [
    check('表格导入新增节点', ['nodes.types', 'nodes.import', 'nodes.create']),
    check('导入改名和导出清单', ['nodes.types', 'nodes.import'], ['nodes.read', 'nodes.manage']),
  ]],
  ['catalog', [
    check('查看资料和下载附件', [], ['catalog.read', 'catalog.docs']),
    check('上传附件和维护版本引用', [], ['catalog.read', 'catalog.docs', 'catalog.docs_edit']),
    check('维护资源字段和标签', [], ['catalog.read', 'catalog.edit']),
    check('定义空间字段和标签', ['catalog.define']),
  ]],
  ['projects', [
    check('查看项目配置和环境配置', [], ['projects.read', 'projects.settings']),
    check('发布项目及环境配置', [], ['projects.read', 'projects.settings', 'projects.settings_edit']),
    check('查看空间默认配置', ['projects.defaults']),
    check('发布空间默认配置', ['projects.defaults', 'projects.defaults_edit']),
  ]],
])

export function accessSummary(v: Capabilities, check: FeatureCheck, other: boolean) {
  const absent = check.points.filter(id => !v.permissions.includes(id))
  if (absent.length) return '尚未授权 · ' + absent.join('、')
  if (!check.objects.length) return '可用 · 已具备所需权限'
  // Different objects' grants must never be combined into a positive result.
  const count = v.objects.filter(obj => check.objects.every(id => obj.actions.includes(id))).length
  if (count) return '可用 · 同时具备权限的对象 ' + count + ' 个'
  if (check.objects.every(id => v.permissions.includes(id))) return '已获授权，当前没有可核对的对象'
  return other ? '当前试算范围内未见完整授权' : '尚未在同一对象上获得完整授权'
}
