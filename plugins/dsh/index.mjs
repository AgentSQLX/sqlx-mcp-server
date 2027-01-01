import { fileURLToPath } from 'node:url'
import { databaseManagement } from './instances.mjs'
import z from '@deepseek-ai/schemastery'

export const name = 'sqlx-mcp'
export const inject = ['tools', 'credentials']

// Explicit remote settings retain the original gateway mode. Local profiles
// store only a random credential reference, never a DSN or a database password.
const remote = process.env.SQLX_MCP_URL !== undefined || !!process.env.SQLX_MCP_TOKEN?.trim()
export const Config = z.object(remote ? {} : {
  connection: z.string().pattern(/^SQLX_DSH_(CATALOG|POSTGRES|MYSQL|SQLITE|SQLSERVER|CLICKHOUSE|DSN)_[0-9a-f]{32}$/).volatile(),
})

function localDatabase(ctx, config) {
  const os = { darwin: 'darwin', linux: 'linux', win32: 'windows' }[process.platform]
  const arch = { arm64: 'arm64', x64: 'amd64' }[process.arch]
  if (!os || !arch) throw new Error('Unsupported SQLX database host platform')
  const suffix = os === 'windows' ? '.exe' : ''
  const command = fileURLToPath(new URL(`./bin/sql-mcp-dsh-${os}-${arch}${suffix}`, import.meta.url))
  ctx.inject(['connection', 'settings'], scope => {
    scope.effect(() => databaseManagement(scope, command))
  })
  ctx.inject(['settings'], scope => {
    scope.effect(() => scope.settings.configure({ auto: false }, ctx.fiber))
  })
  ctx.inject(['mcpManager'], scope => {
    let remove
    function sync() {
      remove?.()
      remove = undefined
      const ref = config.connection.get()
      if (!ref) return
      remove = scope.mcpManager.register('sqlx', {
        transport: 'stdio', command,
        env: {
          SQLX_DSH_CATALOG: ref.startsWith('SQLX_DSH_CATALOG_') ? '${credential:' + ref + '}' : '',
          SQLX_DSH_DSN: ref.startsWith('SQLX_DSH_CATALOG_') ? '' : '${credential:' + ref + '}',
        },
        startupTimeoutMs: 15000, reconnect: { enabled: false },
      })
    }
    scope.effect(() => ctx.on('loader/volatile-update', sync))
    sync()
  })
}

function validEndpoint(raw) {
  if (!URL.canParse(raw) || !/^https?:\/\/[^\s\\/?#@$]+\/(db\/[a-z0-9][a-z0-9_-]*\/)?mcp$/.test(raw)) return false
  const url = new URL(raw)
  return url.protocol === 'https:' || ['127.0.0.1', 'localhost', '[::1]'].includes(url.hostname)
}

// DSH's manual Enable switch overrides a row's disabled expression. Validate
// here, before constructing a client or resolving any credentials.
export async function apply(ctx, config) {
  if (!remote) return localDatabase(ctx, config)
  const url = process.env.SQLX_MCP_URL
  const token = process.env.SQLX_MCP_TOKEN?.trim()
  if (url !== undefined && !validEndpoint(url)) {
    ctx.logger.warn('SQLX_MCP_URL must be an HTTPS or loopback HTTP MCP endpoint without credentials, query or fragment.')
    return
  }
  if (token && !url) {
    ctx.logger.warn('Set SQLX_MCP_URL for token access, or unset SQLX_MCP_TOKEN for local database access.')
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
  // Explicit URL without a token selects OAuth. The account remains disconnected
  // until the user explicitly requests authorization from the Plugins page.
  ctx.inject(['mcpManager', 'mcpAccounts'], scope => {
    scope.mcpManager.register('sqlx', {
      transport: 'streamable-http', url,
      oauth: { credentialKey: 'mcp-client/sqlx', scope: 'mcp:read offline_access' },
    })
    scope.effect(() => scope.mcpAccounts.register({
      server: 'sqlx', packageName: 'dsh-sqlx-mcp', copy: accountCopy(url),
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
