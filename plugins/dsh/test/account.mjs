// Exercise the same account registry and actions the Plugins page uses.
import assert from 'node:assert/strict'
import { setTimeout as delay } from 'node:timers/promises'

export function apply(ctx) {
  check(ctx).then(() => {
    console.log('SQLX account passed')
    process.exit(0)
  }, error => {
    console.error(error)
    process.exit(1)
  })
}

async function check(ctx) {
  const signal = AbortSignal.timeout(20_000)
  const endpoint = process.env.SQLX_MCP_URL
  const find = () => ctx.mcpManager.list().find(row => row.name === 'sqlx')
  while (find()?.status.state !== 'waiting-authorization') await delay(50, undefined, { signal })
  assert.equal(find().status.reason, 'missing')
  for await (const view of ctx.connectorAccounts.watch(signal)) {
    const row = view.accounts.find(account => account.packageName === 'dsh-sqlx-mcp')
    if (!row) continue
    assert.equal(row.display.phase, 'disconnected')
    assert.equal(row.display.connect.operation, 'connect')
    assert.ok(row.display.detail.en.includes(endpoint ?? 'http://127.0.0.1:8088/mcp'))
    if (!endpoint) return // Never send the test approval to the default port.
    await ctx.connectorAccounts.start(row.key, 'connect')
    break
  }

  const origin = new URL(endpoint).origin
  while (!find().authorization?.authorizationUrl) {
    assert.notEqual(find().authorization?.phase, 'failed')
    await delay(50, undefined, { signal })
  }
  const authorize = new URL(find().authorization.authorizationUrl)
  assert.equal(authorize.origin, origin)
  assert.equal(authorize.searchParams.get('scope'), 'mcp:read offline_access')
  const consent = await fetch(authorize, { redirect: 'manual', signal })
  assert.equal(consent.status, 302)
  const request = new URL(consent.headers.get('location'), origin).searchParams.get('request')
  const decision = await fetch(origin + '/api/oauth/decision', {
    method: 'POST', signal, redirect: 'error',
    headers: {
      'Content-Type': 'application/json', Origin: origin,
      Authorization: 'Bearer ' + process.env.SQLX_TEST_ADMIN,
    },
    body: JSON.stringify({ request_id: request, approve: true, instances: ['reports'] }),
  })
  assert.equal(decision.status, 200)
  const callback = new URL((await decision.json()).redirect_uri)
  assert.equal(callback.origin + callback.pathname, authorize.searchParams.get('redirect_uri'))
  assert.equal(callback.hostname, '127.0.0.1')
  const response = await fetch(callback, { redirect: 'error', signal })
  assert.equal(response.status, 200)
  while (find().status.state !== 'connected') {
    assert.notEqual(find().authorization?.phase, 'failed')
    await delay(50, undefined, { signal })
  }
  const query = ctx.tools.get('mcp__sqlx__query')
  const result = await query.execute({ instance: 'reports', sql: 'SELECT 42' }, { signal })
  assert.deepEqual(JSON.parse(result.content[0].text).rows, [[42]])
  await assert.rejects(query.execute({ instance: 'other', sql: 'SELECT 1' }, { signal }), /forbidden/)
  await ctx.connectorAccounts.start('mcp:sqlx', 'sign-out')
  while (find().status.state !== 'waiting-authorization') await delay(50, undefined, { signal })
}
