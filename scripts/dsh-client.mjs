// DSH consumes a single factory. Inline the web app's import-free connection
// and presentation helpers so both clients always use the same form model.
import { readFileSync, writeFileSync } from 'node:fs'
import { Script } from 'node:vm'

const read = path => readFileSync(new URL('../' + path, import.meta.url), 'utf8')
const parts = ['web/src/connection.mjs', 'web/src/presentation.mjs', 'plugins/dsh/editor.js']
const shared = parts.map(path => read(path).replace(/^export /gm, '')).join('\n')
const code = read('plugins/dsh/panel.js').replace('// @shared', () => shared)
new Script(code)
writeFileSync(new URL('../plugins/dsh/client.js', import.meta.url), code)
