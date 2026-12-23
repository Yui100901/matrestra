import type { SampleWorkspace } from '../../api/generated'

export const today = '2026-09-01'
const owners = ['木棉实验室', '海棠设计院', '星河工坊', '山岚制造', '云帆科技', '西桥数据']
const products = ['协作套件', '图形工作站', '边缘计算盒']
const projects = ['海棠计划', '青山计划']

export function samples(): SampleWorkspace {
  return {
    permissions: [
      { id: 'view', group: '项目协作', label: '查看项目', risk: false },
      { id: 'logs', group: '项目协作', label: '查看日志', risk: false },
      { id: 'export', group: '项目协作', label: '导出日志', risk: true },
      { id: 'test', group: '构建与发布', label: '测试部署', risk: false },
      { id: 'publish', group: '构建与发布', label: '生产发布', risk: true },
      { id: 'approve', group: '构建与发布', label: '审批发布', risk: true },
      { id: 'metrics', group: '监控值守', label: '查看指标', risk: false },
      { id: 'alert', group: '监控值守', label: '确认告警', risk: false },
    ],
    scopes: projects.flatMap((project, p) => ['测试环境', '生产环境'].flatMap((environment, e) =>
      [1, 2].map(i => ({ project, environment, node: `${p ? 'B' : 'A'}-${e ? 'PRD' : 'TST'}-0${i}` })))),
    role: {
      name: '交付协作员', revision: 7, permissions: ['view', 'test', 'metrics'],
      scope: { project: projects[0]!, environment: '测试环境', node: 'A-TST-01' },
    },
    licenses: Array.from({ length: 2000 }, (_, i) => ({
      id: 'LAB-LIC-' + String(10001 + i),
      owner: owners[i % owners.length]! + (i >= owners.length ? ' · ' + (1 + Math.floor(i / owners.length)) : ''),
      product: products[i % products.length]!, seats: [20, 8, 15, 30, 40][i % 5]!, revision: 1,
      expires: ['2026-09-18', '2027-03-01', '2026-08-31', '2027-02-28', '2026-12-31'][i % 5]!,
    })),
    nodes: [
      { id: 'start', kind: '触发', name: '手动开始', timeout: 10 },
      { id: 'build', kind: '任务', name: '构建产物', timeout: 90 },
      { id: 'check', kind: '判断', name: '检查结果', timeout: 30 },
      { id: 'publish', kind: '任务', name: '测试部署', timeout: 60 },
      { id: 'notify', kind: '通知', name: '通知值班组', timeout: 20 },
    ],
  }
}

export type LabProps = {
  data: SampleWorkspace
  editable: boolean
  save: (next: SampleWorkspace) => Promise<boolean>
  dirty: (value: boolean) => void
}

export function sameDayOrEarlier(date: string, limit: string) {
  if (!/^\d{4}-\d\d-\d\d$/.test(date) || !Number.isFinite(Date.parse(date))) return true
  return new Date(date).toISOString().slice(0, 10) !== date || date <= limit
}
