// Run from a source checkout after "make build". No model account required.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { writeFile } from 'node:fs/promises'
import { join, resolve } from 'node:path'
import { withServer } from '../../../scripts/plugin-tests/server.mjs'

const bundle = resolve(import.meta.dirname, '..')
await withServer(async ({ cwd, origin, admin }) => {
  const env = {
    PATH: process.env.PATH, HOME: cwd, TMPDIR: cwd,
    DSH_HOME: join(cwd, '.dsh'), XDG_CONFIG_HOME: join(cwd, '.config'),
  }
  function dsh(args, extra = {}) {
    return execFileSync('dsh', args, {
      cwd, env: { ...env, ...extra }, encoding: 'utf8', timeout: 60_000,
    })
  }

  const response = await fetch(origin + '/api/tokens', {
    method: 'POST',
    headers: { Authorization: 'Bearer ' + admin, 'Content-Type': 'application/json' },
    body: JSON.stringify({ name: 'smoke', allow_execute: false, instances: ['reports'] }),
  })
  assert.ok(response.ok, 'could not issue the test token')
  const { token } = await response.json()
  assert.ok(token)

  const profile = ['--profile', 'sqlx-test']
  const source = process.env.SQLX_TEST_PACKAGE || bundle
  dsh(['plugin', ...profile, 'add', source])
  const auth = { SQLX_MCP_URL: origin + '/mcp', SQLX_MCP_TOKEN: token }
  const config = dsh([...profile, '--dump-config'], auth)
  assert.match(config, /id: mcp-sqlx/)
  assert.ok(!config.includes(token), 'token leaked into composed config')

  const patch = join(cwd, 'probe.yml')
  const forceEnable = '- id: mcp-sqlx\n  disabled: false\n'
  await writeFile(patch, forceEnable + '- insert:\n    - id: probe\n      inject: [tools]\n      name: ' +
    JSON.stringify(join(import.meta.dirname, 'probe.mjs')) + '\n')
  for (const path of ['/mcp', '/db/reports/mcp']) {
    const result = dsh([...profile, '--patch', patch], { ...auth, SQLX_MCP_URL: origin + path })
    assert.match(result, /SQLX probe passed/)
    console.log('DSH smoke passed for ' + path)
  }
  for (const overrides of [
    { SQLX_MCP_TOKEN: '' },
    { SQLX_MCP_URL: undefined },
    { SQLX_MCP_URL: origin + '/mcp?key=unsafe' },
    { SQLX_MCP_URL: 'http://example.invalid/mcp' },
  ]) {
    const result = dsh([...profile, '--patch', patch], {
      ...auth, ...overrides, SQLX_EXPECT_DISABLED: '1',
    })
    assert.match(result, /SQLX probe passed/)
  }
  console.log('DSH base profile skips incomplete and invalid token configurations')
  dsh(['plugin', ...profile, 'remove', 'dsh-sqlx-mcp'])

  const web = ['--profile', 'web']
  dsh(['plugin', ...web, 'add', source])
  await writeFile(patch, forceEnable +
    '- insert:\n    - id: account-probe\n      inject: [tools, mcpManager, connectorAccounts, webServer]\n      name: ' +
    JSON.stringify(join(import.meta.dirname, 'account.mjs')) + '\n')
  for (const extra of [{}, { SQLX_MCP_URL: origin + '/mcp', SQLX_TEST_ADMIN: admin }]) {
    const result = dsh([...web, '--patch', patch, '--no-open', '--port', '0'], extra)
    assert.match(result, /SQLX account passed/)
  }
  console.log('DSH manual enable, account authorization, query and sign-out passed')
  dsh(['plugin', ...web, 'remove', 'dsh-sqlx-mcp'])
})
