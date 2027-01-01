// Run from a source checkout after "make build dsh-helper". No model account required.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { copyFile, writeFile } from 'node:fs/promises'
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
  // A probe loaded under plugins/dsh would also own the package's client
  // module, colliding with the actual installed copy on Web.
  async function useProbe(file, inject) {
    const target = join(cwd, file + '.mjs')
    await copyFile(join(import.meta.dirname, file + '.mjs'), target)
    await writeFile(patch, JSON.stringify([
      { id: 'mcp-sqlx', disabled: false },
      { insert: [{ id: 'sqlx-probe', inject, name: target }] },
    ]))
  }
  await useProbe('probe', ['tools'])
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
  await useProbe('account', ['tools', 'mcpManager', 'connectorAccounts', 'webServer'])
  const launch = [...web, '--patch', patch, '--no-open', '--port', '0']
  const result = dsh(launch, { SQLX_MCP_URL: origin + '/mcp', SQLX_TEST_ADMIN: admin })
  assert.match(result, /SQLX account passed/)
  console.log('DSH manual enable, account authorization, query and sign-out passed')
  await useProbe('local', ['tools', 'settings', 'credentials', 'mcpManager'])
  assert.match(dsh(launch), /SQLX local passed/)
  assert.match(dsh(launch, { SQLX_TEST_RESUME: '1' }), /SQLX local passed/)
  console.log('DSH direct database connection, query, probe, restart and disconnect passed')
  await useProbe('catalog', ['tools', 'settings', 'credentials', 'mcpManager'])
  assert.match(dsh(launch), /SQLX catalog passed/)
  console.log('DSH multi-instance CRUD, metadata, credentials and default routing passed')
  dsh(['plugin', ...web, 'remove', 'dsh-sqlx-mcp'])
})
