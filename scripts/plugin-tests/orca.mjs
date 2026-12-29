// Reproduce Orca's public-client OAuth flow with its MCP SDK, without needing a
// desktop session or writing an approval to a developer's actual Orca profile.
import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { Client } from '@modelcontextprotocol/sdk/client/index.js'
import { StreamableHTTPClientTransport } from '@modelcontextprotocol/sdk/client/streamableHttp.js'
import {
  discoverAuthorizationServerMetadata, discoverOAuthProtectedResourceMetadata,
  exchangeAuthorization, refreshAuthorization, registerClient, startAuthorization,
} from '@modelcontextprotocol/sdk/client/auth.js'
import manifest from '../../plugins/orca/orca-plugin.json' with { type: 'json' }
import { withServer } from './server.mjs'

assert.equal(manifest.manifestVersion, 2)
assert.equal(manifest.execution, 'declarative')
assert.deepEqual(manifest.capabilities ?? [], [])
assert.deepEqual(manifest.contributes, {
  mcpServers: [{ name: 'sqlx', url: 'http://127.0.0.1:8088/mcp' }],
})

await withServer(async ({ origin, admin }) => {
  // Keep the manifest route but never contact a real service on port 8088.
  const endpoint = new URL(new URL(manifest.contributes.mcpServers[0].url).pathname, origin)
  const probe = await fetch(endpoint, { method: 'POST' })
  assert.equal(probe.status, 401)
  const challenge = probe.headers.get('www-authenticate')
  const scope = challenge.match(/scope="([^"]+)"/)[1]
  assert.equal(scope, 'mcp:read offline_access')
  const resourceMetadataUrl = challenge.match(/resource_metadata="([^"]+)"/)[1]
  assert.equal(resourceMetadataUrl, origin + '/.well-known/oauth-protected-resource/mcp')
  const { resource, authorization_servers } = await discoverOAuthProtectedResourceMetadata(
    endpoint, { resourceMetadataUrl },
  )
  assert.equal(resource, endpoint.href)
  assert.deepEqual(authorization_servers, [origin])
  const metadata = await discoverAuthorizationServerMetadata(origin)
  const redirectUri = 'http://127.0.0.1:43210/callback'
  const clientInformation = await registerClient(origin, {
    metadata, scope,
    clientMetadata: {
      client_name: 'Orca', redirect_uris: [redirectUri], response_types: ['code'],
      token_endpoint_auth_method: 'none', grant_types: ['authorization_code', 'refresh_token'],
    },
  })
  const clientOptions = { metadata, resource, clientInformation }
  const state = randomUUID()
  const { authorizationUrl, codeVerifier } = await startAuthorization(origin, {
    ...clientOptions, state, scope, redirectUrl: redirectUri,
  })
  const consent = await fetch(authorizationUrl, { redirect: 'manual' })
  assert.equal(consent.status, 302)
  const request = new URL(consent.headers.get('location'), origin).searchParams.get('request')
  const approval = await fetch(origin + '/api/oauth/decision', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + admin, Origin: origin },
    body: JSON.stringify({ request_id: request, approve: true, instances: ['reports'] }),
  })
  assert.equal(approval.status, 200)
  const callback = new URL((await approval.json()).redirect_uri)
  assert.equal(callback.origin + callback.pathname, redirectUri)
  assert.equal(callback.searchParams.get('state'), state)
  const tokens = await exchangeAuthorization(origin, {
    ...clientOptions, codeVerifier, redirectUri, authorizationCode: callback.searchParams.get('code'),
  })
  assert.ok(tokens.refresh_token)
  const renewed = await refreshAuthorization(origin, {
    ...clientOptions, refreshToken: tokens.refresh_token,
  })
  assert.ok(renewed.refresh_token && renewed.refresh_token !== tokens.refresh_token)

  const client = new Client({ name: 'orca-smoke', version: '1' })
  try {
    await client.connect(new StreamableHTTPClientTransport(endpoint, {
      requestInit: { headers: { Authorization: 'Bearer ' + renewed.access_token } },
    }))
    const query = await client.callTool({
      name: 'query', arguments: { instance: 'reports', sql: 'SELECT 42 AS answer' },
    })
    assert.deepEqual(JSON.parse(query.content[0].text).rows, [[42]])
    for (const [name, instance] of [['query', 'other'], ['execute', 'reports']]) {
      const denied = await client.callTool({ name, arguments: { instance, sql: 'SELECT 1' } })
      assert.equal(denied.isError, true)
      assert.match(denied.content[0].text, /forbidden/)
    }
  } finally {
    await client.close()
  }
  console.log('Orca manifest and MCP SDK OAuth smoke passed')
})
