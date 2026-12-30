export const name = 'sqlx-mcp'
export const inject = ['tools', 'credentials']

const local = 'http://127.0.0.1:8088/mcp'

function validEndpoint(raw) {
  if (!URL.canParse(raw) || !/^https?:\/\/[^\s\\/?#@$]+\/(db\/[a-z0-9][a-z0-9_-]*\/)?mcp$/.test(raw)) return false
  const url = new URL(raw)
  return url.protocol === 'https:' || ['127.0.0.1', 'localhost', '[::1]'].includes(url.hostname)
}

// DSH's manual Enable switch overrides a row's disabled expression. Validate
// here, before constructing a client or resolving any credentials.
export async function apply(ctx) {
  const url = process.env.SQLX_MCP_URL
  const token = process.env.SQLX_MCP_TOKEN?.trim()
  if (url !== undefined && !validEndpoint(url)) {
    ctx.logger.warn('SQLX_MCP_URL must be an HTTPS or loopback HTTP MCP endpoint without credentials, query or fragment.')
    return
  }
  if (token && !url) {
    ctx.logger.warn('Set SQLX_MCP_URL for token access, or unset SQLX_MCP_TOKEN for local OAuth.')
    return
  }
  if (token) {
    // Resolve the host's own MCP client even in a base profile without the manager.
    const client = await ctx.fiber.entry.parent.tree.import('@deepseek-ai/dsh-mcp-client')
    await ctx.plugin(client, {
      transport: 'streamable-http', serverName: 'sqlx', url, expandTemplates: true,
      headers: { Authorization: 'Bearer ${credential:SQLX_MCP_TOKEN}' },
    })
    return
  }
  // Desktop and Web supply both services. The account remains disconnected
  // until the user explicitly requests authorization from the Plugins page.
  ctx.inject(['mcpManager', 'mcpAccounts'], scope => {
    scope.mcpManager.register('sqlx', {
      transport: 'streamable-http', url: url ?? local,
      oauth: { credentialKey: 'mcp-client/sqlx', scope: 'mcp:read offline_access' },
    })
    scope.effect(() => scope.mcpAccounts.register({
      server: 'sqlx', packageName: 'dsh-sqlx-mcp', copy: accountCopy(url ?? local),
    }))
  })
}

function accountCopy(endpoint) {
  const text = (en, zh) => ({ en, zh })
  const connect = text('Connect SQLX MCP', '连接 SQLX MCP')
  const prompt = text(`Start SQL MCP Server at ${endpoint} and approve read access in the browser.`,
    `请先启动 SQL MCP Server（${endpoint}），然后在浏览器中授权只读访问。`)
  return {
    title: text('SQLX MCP access', 'SQLX MCP 授权'),
    connect,
    activation: { title: connect, body: prompt },
    detail: {
      disconnected: prompt,
      waitingBrowser: text('Approve access in your browser, then return here.', '请在浏览器中确认授权，然后返回此处。'),
      authorizing: text('Finishing authorization…', '正在完成授权…'),
      connecting: text('Connecting to SQL MCP Server…', '正在连接 SQL MCP Server…'),
      connected: text('You can now query the approved databases.', '可以查询已授权的数据库。'),
      rejected: text('Access was rejected. Connect again.', '授权已失效，请重新连接。'),
      scope: text('Reconnect to request read access.', '请重新连接以申请读取权限。'),
    },
    signOut: {
      title: text('Disconnect SQLX MCP?', '断开 SQLX MCP？'),
      body: text('Remove the saved authorization from DSH.', '这会从 DSH 移除已保存的授权。'),
    },
    notice: {
      connected: text('SQLX MCP connected', 'SQLX MCP 已连接'),
      signedOut: text('SQLX MCP disconnected', 'SQLX MCP 已断开'),
    },
  }
}
