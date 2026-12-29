// Only a disposable loopback server can receive the test administrator credential.
// A fresh cwd also isolates sql-mcp's automatic .env and data directory lookup.
import { spawn } from 'node:child_process'
import { randomUUID } from 'node:crypto'
import { once } from 'node:events'
import { access, mkdtemp, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { createInterface } from 'node:readline'

export async function withServer(run) {
  const binary = resolve(import.meta.dirname, '../../dist/sql-mcp')
  await access(binary)
  const cwd = await mkdtemp(join(tmpdir(), 'sqlx-plugins-'))
  const admin = randomUUID()
  const server = spawn(binary, [
    'serve', '--listen', '127.0.0.1:0',
  ], {
    cwd,
    env: {
      ADMIN_TOKEN: admin,
      DB_REPORTS_URL: 'sqlite://' + join(cwd, 'reports.db'),
      DB_OTHER_URL: 'sqlite://' + join(cwd, 'other.db'),
    },
    stdio: ['ignore', 'ignore', 'pipe'],
  })
  const exited = once(server, 'close')
  const timeout = setTimeout(() => server.kill(), 15_000)
  try {
    for await (const line of createInterface({ input: server.stderr })) {
      const origin = line.match(/Serving management UI and MCP on (http:\/\/127\.0\.0\.1:\d+)/)?.[1]
      if (!origin) continue
      clearTimeout(timeout)
      return await run({ cwd, origin, admin })
    }
    throw new Error('Test SQL MCP server failed to start')
  } finally {
    clearTimeout(timeout)
    server.kill()
    await exited.finally(() => rm(cwd, { recursive: true, force: true }))
  }
}
