// Loaded only in the disposable test profile. Invoke the real DSH tool definitions.
import assert from 'node:assert/strict'
import { setTimeout as delay } from 'node:timers/promises'

export function apply(ctx) {
  probe(ctx).then(() => {
    console.log('SQLX probe passed')
    process.exit(0)
  }, error => {
    console.error(error)
    process.exit(1)
  })
}

async function probe(ctx) {
  const gateway = new URL(process.env.SQLX_MCP_URL).pathname === '/mcp'
  const prefix = 'mcp__sqlx__'
  const signal = AbortSignal.timeout(15_000)
  for (;;) {
    try {
      if (process.env.SQLX_EXPECT_DISABLED) {
        assert.ok(!ctx.tools.getAll().some(t => t.name.startsWith(prefix)))
        return
      }
      if (ctx.tools.get(prefix + 'query')) break
    } catch (error) {
      if (error.code !== 'TOOL_REGISTRY_UNAVAILABLE') throw error
    }
    await delay(100, undefined, { signal })
  }
  const names = ctx.tools.getAll().map(t => t.name).filter(n => n.startsWith(prefix))
  const expected = ['query', 'execute', 'list_objects', 'describe_object']
  if (gateway) expected.push('list_instances')
  assert.deepEqual(names.sort(), expected.map(n => prefix + n).sort())

  const call = async (tool, args) => {
    const result = await ctx.tools.get(prefix + tool).execute(args, { signal })
    return JSON.parse(result.content[0].text)
  }
  if (gateway) {
    const { instances } = await call('list_instances', {})
    assert.deepEqual(instances.map(i => i.id), ['reports'])
    await assert.rejects(call('query', { instance: 'other', sql: 'SELECT 1' }), /forbidden/)
  }
  const target = gateway ? { instance: 'reports' } : {}
  const result = await call('query', { ...target, sql: 'SELECT 42 AS answer' })
  assert.deepEqual(result.rows, [[42]])
  await assert.rejects(call('execute', { ...target, sql: 'CREATE TABLE denied(x)' }), /forbidden/)
}
