import type { Guides } from './conversationState'

// Supply this guide only when the deployment includes SSH and operations.
export const serverHelp: Guides = (links, allowed) => {
  const server = links.find(link => link.id === 'servers')
  if (!server || !allowed('nodes.read')) return []
  const ops = links.find(link => link.id === 'ops')
  const help: ReturnType<Guides> = []
  if (ops && allowed('ops.command') && (allowed('ssh.use') || allowed('identity.read'))) help.push({
    question: '怎样给多台服务器发送命令？', match: /多台|多机|群控|群体|批量|终端|广播|命令|服务器/,
    answer: 'serverTerminal' in ops && ops.serverTerminal
      ? '到「' + server.label + '」勾选目标，选择「模拟终端」。选择只读诊断和每台机器的接入通道，预检广播后核对目标并确认。只操作一台时，先在对应窗口选「只发本机」。可用命令由授权清单决定。'
      : '到「' + server.label + '」勾选目标，选择「群体控制」。在「' + ops.label + '」核对目标和授权命令，预检广播后确认。',
  })
  if (allowed('ssh.read')) help.push({
    question: 'SSH 连不上，先检查什么？', match: /ssh|连接|主机|指纹|凭据/i,
    answer: '在「' + server.label + '」核对地址、端口、登录账号和凭据授权。通过独立渠道比对主机指纹，再测试连接。指纹改变时，先确认主机是否重装或换钥。',
  })
  return help
}
