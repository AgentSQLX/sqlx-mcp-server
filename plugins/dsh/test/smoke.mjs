// Run from a source checkout after "make build". No model account required.
import assert from 'node:assert/strict'
import { execFileSync, spawn } from 'node:child_process'
import { randomUUID } from 'node:crypto'
import { once } from 'node:events'
import { mkdtemp, rm, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { createInterface } from 'node:readline'

const bundle = resolve(import.meta.dirname, '..')
const cwd = await mkdtemp(join(tmpdir(), 'sqlx-dsh-'))
const env = {
  PATH: process.env.PATH, HOME: cwd, TMPDIR: cwd,
  DSH_HOME: join(cwd, '.dsh'), XDG_CONFIG_HOME: join(cwd, '.config'),
}
function dsh(args, extra = {}) {
  return execFileSync('dsh', args, {
    cwd, env: { ...env, ...extra }, encoding: 'utf8', timeout: 60_000,
  })
}

const admin = randomUUID()
const server = spawn(resolve(bundle, '../../dist/sql-mcp'), ['serve', '--listen', '127.0.0.1:0'], {
  cwd,
  env: {
    ...env, ADMIN_TOKEN: admin,
    DB_REPORTS_URL: 'sqlite://' + join(cwd, 'reports.db'),
    DB_OTHER_URL: 'sqlite://' + join(cwd, 'other.db'),
  },
  stdio: ['ignore', 'ignore', 'pipe'],
})
const exited = once(server, 'close')
try {
  const lines = createInterface({ input: server.stderr })
  let origin
  for await (const line of lines) {
    origin = line.match(/Serving management UI and MCP on (http:\/\/127\.0\.0\.1:\d+)/)?.[1]
    if (origin) break
  }
  assert.ok(origin, 'server did not start')
  const response = await fetch(origin + '/api/tokens', {
    method: 'POST',
    headers: { Authorization: 'Bearer ' + admin, 'Content-Type': 'application/json' },
    body: JSON.stringify({ name: 'smoke', allow_execute: false, instances: ['reports'] }),
  })
  assert.ok(response.ok, 'could not issue the test token')
  const { token } = await response.json()
  assert.ok(token)

  const profile = ['--profile', 'sqlx-test']
  dsh(['plugin', ...profile, 'add', bundle])
  const auth = { SQLX_MCP_URL: origin + '/mcp', SQLX_MCP_TOKEN: token }
  const config = dsh([...profile, '--dump-config'], auth)
  assert.match(config, /id: mcp-sqlx/)
  assert.ok(!config.includes(token), 'token leaked into composed config')

  const patch = join(cwd, 'probe.yml')
  await writeFile(patch, '- insert:\n    - id: probe\n      inject: [tools]\n      name: ' +
    JSON.stringify(join(import.meta.dirname, 'probe.mjs')) + '\n')
  for (const path of ['/mcp', '/db/reports/mcp']) {
    const result = dsh([...profile, '--patch', patch], { ...auth, SQLX_MCP_URL: origin + path })
    assert.match(result, /SQLX probe passed/)
    console.log('DSH smoke passed for ' + path)
  }
} finally {
  server.kill()
  await exited
  await rm(cwd, { recursive: true, force: true })
}
