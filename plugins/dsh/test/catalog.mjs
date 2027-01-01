// Reuse the management handler with a disposable DSH profile. No real
// credentials, browser session, network database or HTTP listener is needed.
import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'
import { setTimeout as delay } from 'node:timers/promises'
import { DatabaseSync } from 'node:sqlite'

export function apply(ctx) {
  check(ctx).then(() => {
    console.log('SQLX catalog passed')
    process.exit(0)
  }, error => {
    console.error(error)
    process.exit(1)
  })
}

async function check(ctx) {
  const signal = AbortSignal.timeout(25_000)
  const profile = join(process.env.DSH_HOME, 'profiles/web')
  const root = join(profile, 'node_modules/dsh-sqlx-mcp')
  const { databaseManagement } = await import(pathToFileURL(join(root, 'instances.mjs')))
  const os = process.platform === 'darwin' ? 'darwin' : 'linux'
  const arch = process.arch === 'x64' ? 'amd64' : 'arm64'
  const command = join(root, 'bin', 'sql-mcp-dsh-' + os + '-' + arch)
  const route = databaseManagement({
    settings: ctx.settings, credentials: ctx.credentials,
    connection: { fetch: { register: handler => handler } },
  }, command)
  let revision
  async function call(action, fields = {}, expected = 200) {
    const request = new Request('http://localhost' + route.path, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ action, revision, ...fields }),
    })
    const response = await route.fetch(request)
    const answer = await response.json()
    assert.ok(!JSON.stringify(answer).includes('test-password'))
    assert.equal(response.status, expected, answer.error)
    if (action === 'list') revision = answer.revision
    return answer
  }
  const settings = () => ctx.settings.describe().find(row => row.ns === 'mcp-sqlx')
  while (!settings()) await delay(50, undefined, { signal })
  const rows = () => ctx.mcpManager.list().find(row => row.name === 'sqlx')
  async function tool(name, args = {}) {
    while (rows()?.status.state !== 'connected') {
      assert.notEqual(rows()?.status.state, 'failed')
      await delay(50, undefined, { signal })
    }
    const result = await ctx.tools.get('mcp__sqlx__' + name).execute(args, { signal })
    return name === 'execute' ? result.content[0].text : JSON.parse(result.content[0].text)
  }
  const results = async instance => (await tool('query', {
    sql: 'SELECT value FROM sample', ...(instance && { instance }),
  })).rows
  assert.equal((await call('list')).instances.length, 0)
  // A previously saved 0.2.0 connection stays usable without a migration
  // prompt. The first mutation replaces the credential, not the database.
  const legacy = 'SQLX_DSH_SQLITE_' + 'a'.repeat(32)
  await ctx.credentials.set(legacy, 'sqlite://:memory:')
  await ctx.settings.update('mcp-sqlx', { connection: legacy }, settings().revision)
  const original = await call('list')
  assert.equal(original.instances.length, 1)
  assert.equal(original.instances[0].readOnly, true)
  assert.equal(original.instances[0].id, original.default)
  await call('save', { id: original.default, name: 'migrated', memo: 'legacy' })
  const migrated = (await call('list')).instances[0]
  assert.equal(migrated.name, 'migrated')
  assert.equal(migrated.readOnly, true)
  assert.equal((await ctx.credentials.describe(legacy)).configured, false)
  assert.equal((await call('edit', { id: original.default })).dsn, 'sqlite://:memory:')
  await call('delete', { id: original.default })
  assert.equal((await call('list')).instances.length, 0)
  // A catalog from 0.3 has no readOnly field. Editing only its name must
  // not silently enable writes.
  const previous = 'SQLX_DSH_CATALOG_' + 'b'.repeat(32)
  await ctx.credentials.set(previous, JSON.stringify({
    default: original.default, instances: [{ id: original.default, name: 'old', memo: '', dsn: 'sqlite://:memory:' }],
  }))
  await ctx.settings.update('mcp-sqlx', { connection: previous }, settings().revision)
  assert.equal((await call('list')).instances[0].readOnly, true)
  await call('save', { id: original.default, name: 'renamed', memo: '' })
  assert.equal((await call('list')).instances[0].readOnly, true)
  await call('delete', { id: original.default })
  await call('list')
  const stale = revision
  for (const name of ['first', 'second']) {
    const file = join(profile, name + '.db')
    const db = new DatabaseSync(file)
    db.exec('CREATE TABLE sample(value TEXT)')
    db.prepare('INSERT INTO sample VALUES (?)').run(name)
    db.close()
    const dsn = 'sqlite://' + file
    await call('test', { dsn })
    await call('save', { name, memo: name, dsn, readOnly: 'false' }, 400)
    // Omission for a new instance means read/write.
    await call('save', { name, memo: name, dsn, ...(name === 'second' && { readOnly: true }) })
    await call('list')
  }
  const data = await call('list')
  const [first, second] = data.instances
  assert.equal(data.default, first.id)
  assert.deepEqual(await results(), [['first']])
  assert.deepEqual(await results(second.id), [['second']])
  await assert.rejects(results('invalid'))
  assert.equal(first.readOnly, false)
  assert.equal(second.readOnly, true)
  assert.equal((await call('edit', { id: second.id })).readOnly, true)
  const permissions = async () => {
    const listing = (await tool('list_instances')).instances
    return Object.fromEntries(listing.map(row => [row.id, row.read_only]))
  }
  const exposed = () => ctx.tools.getAll().some(t => t.name === 'mcp__sqlx__execute')
  const write = (instance, value) => tool('execute', {
    sql: "UPDATE sample SET value = '" + value + "'", ...(instance && { instance }),
  })
  assert.deepEqual(await permissions(), { [first.id]: false, [second.id]: true })
  assert.ok(exposed())
  await write(undefined, 'changed')
  assert.deepEqual(await results(), [['changed']])
  await assert.rejects(write(second.id, 'denied'), /read-only/)
  await assert.rejects(tool('query', { sql: "UPDATE sample SET value = 'denied'" }))
  await call('default', { id: second.id, revision: stale }, 400)
  await call('default', { id: second.id })
  assert.equal((await call('list')).default, second.id)
  assert.deepEqual(await results(), [['second']])
  await assert.rejects(write(undefined, 'denied'), /read-only/)
  await write(first.id, 'changed-again')
  assert.deepEqual(await results(first.id), [['changed-again']])
  const setReadOnly = async (item, readOnly) => {
    await call('save', { id: item.id, name: item.name, memo: item.memo, readOnly })
    await call('list')
  }
  await setReadOnly(first, true)
  assert.deepEqual(await permissions(), { [first.id]: true, [second.id]: true })
  assert.ok(!exposed())
  await setReadOnly(second, false)
  assert.deepEqual(await permissions(), { [first.id]: true, [second.id]: false })
  assert.ok(exposed())
  await write(undefined, 'now-writable')
  assert.deepEqual(await results(), [['now-writable']])
  assert.equal((await call('list_objects', { id: first.id })).objects[0].name, 'sample')
  assert.equal((await call('describe_object', { id: first.id, arguments: { object_name: 'sample' } })).columns[0].name, 'value')
  await call('save', { name: 'hidden', memo: '', dsn: 'postgres://reader:test-password@localhost:5432/report' })
  const { id } = (await call('list')).instances[2]
  assert.equal((await call('edit', { id })).has_secret, true)
  await call('save', { id, name: 'renamed', memo: 'new' })
  assert.equal((await call('list')).instances[2].name, 'renamed')
  assert.equal((await call('edit', { id })).has_secret, true)
  await call('save', { id, name: 'bad', memo: '', dsn: 'postgres://reader@other:5432/report' }, 400)
  const patch = await readFile(join(profile, 'cordis.patch.yml'), 'utf8')
  assert.ok(!patch.includes('test-password') && !patch.includes('sqlite://'))
  for (const item of [second, first, { id }]) {
    const old = settings().value.connection
    await call('delete', { id: item.id })
    const list = await call('list')
    if (item === second) assert.equal(list.default, first.id)
    assert.equal((await ctx.credentials.describe(old)).configured, false)
  }
  while (rows()) await delay(50, undefined, { signal })
}
