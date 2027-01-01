import { execFile } from 'node:child_process'
import { randomBytes } from 'node:crypto'

const prefix = 'SQLX_DSH_CATALOG_'
const legacyId = 'db-000000000000'

class Problem extends Error {}

// A one-shot Go process does the same DSN editing, connection checks and
// schema reads as the server. Nothing sensitive goes on its command line.
function helper(command, payload, signal) {
  return new Promise((resolve, reject) => {
    const child = execFile(command, ['manage'], {
      timeout: 16000, maxBuffer: 4 * 1024 * 1024, signal, windowsHide: true,
      env: { SystemRoot: process.env.SystemRoot, HOME: process.env.HOME, USERPROFILE: process.env.USERPROFILE },
    }, (err, out) => {
      if (err) return reject(new Problem('helper'))
      try {
        const reply = JSON.parse(out)
        if (reply.ok) resolve(reply)
        else reject(new Problem(reply.error || 'connection'))
      } catch { reject(new Problem('helper')) }
    })
    child.stdin.on('error', () => {}) // Early exits are reported by execFile.
    child.stdin.end(JSON.stringify(payload))
  })
}

async function read(ctx, ref) {
  if (!ref) return { instances: [], default: '' }
  const stored = await ctx.credentials.resolve(ref)
  if (!stored?.value || stored.source !== 'file') throw new Problem('missing')
  if (ref.startsWith(prefix)) {
    const catalog = JSON.parse(stored.value)
    // 0.3.0 did not store permissions. Keep those instances read-only until
    // their owner explicitly clears the checkbox.
    for (const row of catalog.instances) row.readOnly = row.readOnly !== false
    return catalog
  }
  // v0.2.0 stored one raw DSN. Upgrade lazily on the first successful edit.
  return { instances: [{ id: legacyId, name: 'SQLX', memo: '', dsn: stored.value, readOnly: true }], default: legacyId }
}

async function persist(ctx, previous, catalog, revision) {
  const next = catalog.instances.length ? prefix + randomBytes(16).toString('hex') : ''
  const data = JSON.stringify(catalog)
  // The stdio transport receives the snapshot as one environment variable.
  if (Buffer.byteLength(data) > 64000 || (process.platform === 'win32' && data.length > 30000)) {
    throw new Problem('limit')
  }
  if (next) await ctx.credentials.set(next, data)
  try {
    const op = next ? { op: 'set', path: ['connection'], value: next } : { op: 'unset', path: ['connection'] }
    await ctx.settings.mutate('mcp-sqlx', [op], revision)
  } catch {
    if (next) await ctx.credentials.unset(next)
    throw new Problem('conflict')
  }
  if (previous) await ctx.credentials.unset(previous)
}

function check(value, max) {
  if (typeof value !== 'string' || Buffer.byteLength(value) > max || value.includes('\0')) throw new Problem('invalid')
  return value
}

export function databaseManagement(ctx, command) {
  const current = () => ctx.settings.describe().find(item => item.ns === 'mcp-sqlx')
  async function handle(input, signal) {
    const { action, id, revision } = input
    const snapshot = current()
    if (!snapshot || (action !== 'list' && snapshot.revision !== revision)) throw new Problem('conflict')
    const ref = snapshot.value.connection
    const catalog = await read(ctx, ref)
    const { instances } = catalog
    const row = instances.find(item => item.id === id)
    const run = payload => helper(command, payload, signal)
    if (action === 'list') {
      const items = []
      for (const item of instances) {
        const { id, name, memo, readOnly } = item
        try {
          const { result } = await run({ action: 'inspect', dsn: item.dsn })
          const { driver, host, port, database, user } = result
          items.push({ id, name, memo, readOnly, driver, host, port, database, user })
        } catch {
          if (signal.aborted) throw new Problem('aborted')
          items.push({ id, name, memo, readOnly, unavailable: true })
        }
      }
      return { instances: items, default: catalog.default, revision: snapshot.revision }
    }
    if (id && !row) throw new Problem('conflict')
    if (action === 'test' || action === 'save') {
      if (input.readOnly !== undefined && typeof input.readOnly !== 'boolean') throw new Problem('invalid')
      const readOnly = input.readOnly ?? row?.readOnly ?? false
      const dsn = input.dsn === undefined ? row?.dsn : check(input.dsn, 8192)
      if (!dsn) throw new Problem('invalid')
      const previous = input.dsn === undefined ? undefined : row?.dsn
      if (action === 'test') {
        const start = Date.now()
        await run({ action, dsn, previous, readOnly })
        return { latency_ms: Date.now() - start }
      }
      if (!ctx.settings.writable) throw new Problem('readonly')
      const name = check(input.name, 256).trim()
      const memo = check(input.memo, 4096)
      const { privateDSN } = await run({ action: 'inspect', dsn, previous })
      if (!privateDSN) throw new Problem('invalid')
      const savedId = row?.id ?? 'db-' + randomBytes(6).toString('hex')
      const saved = { id: savedId, name: name || savedId, memo, readOnly, dsn: privateDSN }
      if (row) Object.assign(row, saved)
      else instances.push(saved)
      if (!catalog.default) catalog.default = saved.id
    } else {
      if (!row) throw new Problem('invalid')
      if (action === 'edit') {
        const { result } = await run({ action: 'inspect', dsn: row.dsn })
        return { dsn: result.dsn, has_secret: result.has_secret, hidden: result.hidden, readOnly: row.readOnly }
      }
      if (action === 'list_objects' || action === 'describe_object') {
        const { result } = await run({ action, dsn: row.dsn, arguments: input.arguments })
        return result
      }
      if (!ctx.settings.writable) throw new Problem('readonly')
      if (action === 'default') catalog.default = row.id
      else if (action === 'delete') {
        instances.splice(instances.indexOf(row), 1)
        if (catalog.default === id) catalog.default = instances[0]?.id ?? ''
      } else throw new Problem('invalid')
    }
    signal.throwIfAborted()
    await persist(ctx, ref, catalog, revision)
    return { saved: true }
  }

  // DSH checks authentication, origin and owner access on exact /api routes.
  // No additional listener or credentials are needed.
  return ctx.connection.fetch.register({
    path: '/api/sqlx/instances', methods: ['POST'], requestBody: 'buffered',
    async fetch(request) {
      const options = { headers: { 'cache-control': 'no-store' } }
      try {
        if (request.headers.get('content-type')?.split(';')[0] !== 'application/json') throw new Problem('invalid')
        const input = await request.json()
        return Response.json(await handle(input, request.signal), options)
      } catch (error) {
        return Response.json({ error: error instanceof Problem ? error.message : 'failed' }, { ...options, status: 400 })
      }
    },
  })
}
