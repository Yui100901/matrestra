import type { Node, NodeImportRow } from '../../api/generated'

export const header = ['外部编号', '节点标识', '当前修订', '节点名称', '类型标识', '类型版本']
export const actions: Record<string, string> = { create: '新增', update: '改名', skip: '不变', error: '错误' }
export const writable = (v: NodeImportRow) => v.action === 'create' || v.action === 'update'
export const limit = 512 * 1024

export function csvCell(value: string | number) {
  const text = String(value)
  const safe = /^[\s\uFEFF]*[=+@＝＋－＠-]/u.test(text) ? "'" + text : text
  return '"' + safe.replaceAll('"', '""') + '"'
}

export function download(name: string, rows: (string | number)[][]) {
  const content = rows.map(row => row.map(csvCell).join(',')).join('\r\n') + '\r\n'
  const href = URL.createObjectURL(new Blob(['\uFEFF', content], { type: 'text/csv;charset=utf-8' }))
  const link = document.createElement('a')
  link.href = href
  link.download = name + '.csv'
  link.click()
  setTimeout(() => URL.revokeObjectURL(href), 1000)
}

export function exportRows(rows: Node[]) {
  return [header, ...rows.map(n => ['', n.id, n.revision, n.name, n.typeId, n.version])]
}

export function encodeTable(bytes: Uint8Array) {
  let raw = ''
  for (let i = 0; i < bytes.length; i += 8192) raw += String.fromCharCode(...bytes.subarray(i, i + 8192))
  return btoa(raw)
}
