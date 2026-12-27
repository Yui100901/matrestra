// Match internal/platform/runtimeenv. Client checks keep suspected secrets
// out of the preview request. The API validates all values again.
const reserved = /^(MATRESTRA_|LD_|DYLD_|BASH|ZSH|GIT_|PYTHON|RUBY|PERL|FFI_|LUA|GCONV_|MALLOC_|NPM_CONFIG_|NODE_|SSH_|SSL_|CURL_|JAVA_TOOL_OPTIONS$|JDK_JAVA_OPTIONS$|_JAVA_OPTIONS$|GODEBUG$|GOFLAGS$|GOTOOLCHAIN$|GOENV$|GOWORK$|GOPATH$|GOROOT$|LC_|DOTNET_|COMPOSER_|BUNDLE_|GEM_|PIP_|PHP_|RUSTC|CARGO_|MAKEFLAGS$|MAKEFILES$|SHELLOPTS$|ENV$|IFS$|CDPATH$|PATH$|HOME$|SHELL$|LANG$|LANGUAGE$|LOCPATH$|NLSPATH$|PS[0-4]$|PROMPT_COMMAND$|PWD$|OLDPWD$|TMPDIR$|TMP$|TEMP$|USER$|LOGNAME$|HOSTNAME$|SHLVL$|_$)/
const sensitive = /(password|passphrase|passwd|(^|_)pwd($|_)|secret|credential|token|bearer|authorization|cookie|private[ _-]?key|access[ _-]?key|api[ _-]?key|signature|session[ _-]?id|密钥|口令|密码|:\/\/[^ /]+@|[?&][^= ]+=|-----BEGIN |gh[pousr]_|github_pat_|glpat-)/i
const secretHint = '疑似敏感变量，请移除此项，用凭据库单独管理。'
const size = (v: string) => new TextEncoder().encode(v).byteLength

export function variableProblem(name: string, value: string, kind = 'text') {
  if (!/^[a-zA-Z_][a-zA-Z0-9_]{0,127}$/.test(name)) return '变量名只能包含英文字母、数字、下划线，且不能以数字开头。'
  const upper = name.toUpperCase()
  if (upper !== 'NODE_ENV' && reserved.test(upper)) return '此名称由运行环境保留。'
  if (sensitive.test(name) || sensitive.test(value) || /[a-zA-Z0-9+/=_-]{40,}/.test(value) || value === '••••••••••••') return secretHint
  if (size(value) > 4096 || /[\p{Cc}\p{Cf}]/u.test(value.replace(/[\n\t\r]/g, ''))) return '变量值不能超过 4096 字节或包含不可见控制符。'
  if (value.includes('$' + '{') || value.includes('{{')) return '不支持变量插值，请填写实际值。'
  if (kind === 'number' && (!/^-?(0|[1-9]\d*)(\.\d+)?([eE][+-]?\d+)?$/.test(value) || !Number.isFinite(Number(value)))) return '此变量需要有效数字。'
  if (kind === 'boolean' && !['true', 'false'].includes(value)) return '此变量需要 true 或 false。'
  return ''
}

const escapes: Record<string, string> = { n: '\n', r: '\r', t: '\t', '\\': '\\', '"': '"' }

function readValue(lines: string[], start: number, input: string) {
  const quote = input[0]
  if (!quote || !['"', "'", '`'].includes(quote)) return { value: input.split('#', 1)[0]!.trim(), end: start }
  let value = ''
  for (let end = start; end < lines.length; end++) {
    const line = end === start ? input.slice(1) : lines[end]!
    for (let i = 0; i < line.length; i++) {
      const ch = line[i]!, next = line[i + 1]
      if (ch === quote) {
        if (!/^\s*(#.*)?$/.test(line.slice(i + 1))) throw new Error('引号后仅可追加注释。')
        return { value, end }
      }
      if (quote === '"' && ch === '\\' && next && escapes[next]) {
        value += escapes[next]
        i++
      } else value += ch
    }
    value += '\n'
  }
  throw new Error('变量值的引号未闭合。')
}

export const dotenvLimit = 768 * 1024
export function readDotenv(text: string) {
  if (size(text) > dotenvLimit) throw new Error('文件超过 768 KiB，请拆分后导入。')
  const lines = text.replace(/^\uFEFF/, '').split(/\r\n?|\n/)
  const found = new Map<string, { value: string; line: number }>()
  for (let index = 0; index < lines.length; index++) {
    const line = index + 1
    const input = lines[index]!.trimStart()
    if (/^#\s*@secret\b/.test(input)) throw new Error('第 ' + line + ' 行标为敏感变量，请单独使用凭据库。')
    if (!input || input.startsWith('#')) continue
    const match = /^(?:export[ \t]+)?([a-zA-Z_][a-zA-Z0-9_]{0,127})\s*=\s*/.exec(input)
    if (!match) throw new Error('第 ' + line + ' 行需要 KEY=VALUE 格式。')
    const name = match[1]!
    if (found.has(name)) throw new Error('第 ' + line + ' 行与第 ' + found.get(name)!.line + ' 行变量重名。')
    try {
      const { value, end } = readValue(lines, index, input.slice(match[0].length))
      const issue = variableProblem(name, value)
      if (issue) throw new Error(issue)
      found.set(name, { value, line })
      index = end
    } catch (err) { throw new Error('第 ' + line + ' 行' + (err as Error).message) }
  }
  return found
}

export function formatDotenv(rows: { name: string; value: string }[]) {
  return rows.map(({ name, value }) => name + '=' + (/^[\w./:@%+,=-]*$/.test(value) ? value : JSON.stringify(value))).join('\n')
}
