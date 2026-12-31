// Drive the services used by the Plugins page, in a disposable DSH Web profile.
import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import { join } from 'node:path'
import { setTimeout as delay } from 'node:timers/promises'

export function apply(ctx) {
  run(ctx).then(() => {
    console.log('SQLX local passed')
    process.exit(0)
  }, err => {
    console.error(err)
    process.exit(1)
  })
}

async function run(ctx) {
  const signal = AbortSignal.timeout(25_000)
  const name = 'mcp-sqlx'
  const server = () => ctx.mcpManager.list().find(row => row.name === 'sqlx')
  const settings = () => ctx.settings.describe().find(row => row.ns === name)
  const tools = () => ctx.tools.getAll().map(tool => tool.name).filter(n => n.startsWith('mcp__sqlx__')).sort()
  while (!settings()) await delay(50, undefined, { signal })
  if (!process.env.SQLX_TEST_RESUME) {
    assert.equal(server(), undefined)
    assert.equal(settings().value.connection, undefined)
    const ref = 'SQLX_DSH_SQLITE_' + randomUUID().replaceAll('-', '')
    await ctx.credentials.set(ref, 'sqlite://:memory:')
    await ctx.settings.update(name, { connection: ref }, settings().revision)
    const patch = await readFile(join(process.env.DSH_HOME, 'profiles/web/cordis.patch.yml'), 'utf8')
    assert.ok(patch.includes(ref) && !patch.includes('sqlite://'))
  }
  while (server()?.status.state !== 'connected') {
    assert.notEqual(server()?.status.state, 'failed')
    await delay(50, undefined, { signal })
  }
  assert.deepEqual(tools(), ['mcp__sqlx__describe_object', 'mcp__sqlx__list_objects', 'mcp__sqlx__query'])
  const query = ctx.tools.get('mcp__sqlx__query')
  const result = await query.execute({ sql: 'SELECT 42' }, { signal })
  assert.deepEqual(JSON.parse(result.content[0].text).rows, [[42]])
  await assert.rejects(query.execute({ sql: 'CREATE TABLE denied(x)' }, { signal }))
  assert.equal((await ctx.mcpManager.probe('sqlx', { signal })).ok, true)
  if (process.env.SQLX_TEST_RESUME) {
    const ref = settings().value.connection
    await ctx.settings.mutate(name, [{ op: 'unset', path: ['connection'] }], settings().revision)
    await ctx.credentials.unset(ref)
    while (server() || tools().length) await delay(50, undefined, { signal })
    assert.equal((await ctx.credentials.describe(ref)).configured, false)
  }
}
