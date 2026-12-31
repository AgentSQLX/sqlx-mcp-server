// DSH supplies React and the same controls as the rest of its Plugins page.
window.__ModuleLoader__.load({
  id: 'dsh-sqlx-mcp',
  factory(require) {
    const { createElement: h, useEffect, useState, useSyncExternalStore } = require('react')
    const { Button, Input } = require('@deepseek-ai/dsh-client-ui-primitives/client')
    const drivers = {
      postgres: ['PostgreSQL', '5432'], mysql: ['MySQL', '3306'], sqlite: ['SQLite'],
      sqlserver: ['SQL Server', '1433'], clickhouse: ['ClickHouse', '9000'], dsn: ['DSN'],
    }
    const secondary = 'var(--dsw-alias-label-secondary)'
    const line = { display: 'flex', flexWrap: 'wrap', gap: 10, alignItems: 'center' }
    const stack = { display: 'grid', gap: 14, minWidth: 0, fontSize: 13 }
    const hint = { color: secondary, lineHeight: 1.55, margin: 0 }
    const control = {
      height: 34, minWidth: 0, font: 'inherit', fontSize: 14, color: 'inherit', padding: '0 8px',
      background: 'var(--dsw-alias-bg-layer-1)', border: '1px solid var(--dsw-alias-border-l4)',
      borderRadius: 'var(--dsw-radius-md)',
    }

    // The DSN never enters the profile patch. Only a fresh credential reference
    // is committed, so replacing a connection cannot reuse the old password.
    function connectionString(fields, t) {
      const value = key => String(fields.get(key) || '').trim()
      const driver = value('driver')
      const encode = encodeURIComponent
      if (driver === 'dsn') {
        const raw = value('dsn')
        if (!/^[a-z]+:\/\/\S+$/.test(raw)) throw Error(t('Enter a database URL.', '请输入数据库连接串。'))
        return raw
      }
      if (driver === 'sqlite') {
        const path = value('path').replace(/^([A-Za-z]):[\\/]/, '/$1:/').replaceAll('\\', '/')
        if (path === ':memory:') return 'sqlite://:memory:'
        if (!path.startsWith('/')) throw Error(t('Use an absolute file path.', '请输入文件的绝对路径。'))
        return 'sqlite://' + path.split('/').map(encode).join('/')
      }
      const host = value('host')
      const port = value('port')
      if (!/^(?:[a-zA-Z0-9._-]+|\[[0-9a-fA-F:]+\])$/.test(host)) {
        throw Error(t('Enter a host name or IP address.', '请输入主机名或 IP 地址。'))
      }
      if (!/^\d+$/.test(port) || +port < 1 || +port > 65535) throw Error(t('Invalid port.', '端口应为 1 到 65535。'))
      if (!value('database') || !value('user')) throw Error(t('Enter a database and user.', '请填写数据库名和用户名。'))
      const auth = encode(value('user')) + ':' + encode(fields.get('password') || '')
      const database = (driver === 'sqlserver' ? '?database=' : '/') + encode(value('database'))
      return driver + '://' + auth + '@' + host + ':' + port + database
    }

    function Editor({ t, save, cancel, busy, initial }) {
      const [driver, setDriver] = useState(initial)
      const [validation, setValidation] = useState('')
      function field(name, label, props = {}) {
        return h('label', { style: { display: 'grid', gap: 6, minWidth: 0, flex: '1 1 178px' } },
          label, h(Input, { name, required: true, autoComplete: 'off', spellCheck: false, ...props }))
      }
      function submit(e) {
        e.preventDefault()
        const data = new FormData(e.currentTarget)
        let dsn
        try { dsn = connectionString(data, t) } catch (err) { setValidation(err.message); return }
        setValidation('')
        save(dsn, driver)
      }
      const file = driver === 'sqlite'
      return h('form', { style: stack, onSubmit: submit, onChange: () => setValidation('') },
        h('div', { style: { ...line, alignItems: 'end' } },
          h('label', { style: { display: 'grid', gap: 6, flex: '1 1 178px' } },
            t('Database type', '数据库类型'),
            h('select', { name: 'driver', value: driver, style: control, disabled: busy,
              onChange: e => setDriver(e.target.value) },
            ...Object.entries(drivers).map(([id, [label]]) => h('option', { key: id, value: id },
              id === 'dsn' ? t('Connection string (DSN)', '连接串（DSN）') : label)))),
          file || driver === 'dsn' ? null : field('database', t('Database', '数据库名'), { placeholder: 'analytics' })),
        file ? h('div', { style: stack },
          field('path', t('SQLite file on the DSH host', 'DSH 主机上的 SQLite 文件'), { placeholder: '/data/reports.db' }),
          h('p', { style: hint }, t('Open an existing file read-only, or use :memory: for a temporary test.',
            '以只读方式打开已有文件，或输入 :memory: 测试临时数据库。')))
          : driver === 'dsn' ? h('div', { style: stack },
            field('dsn', t('Connection string', '数据库连接串'), { type: 'password', autoComplete: 'new-password', placeholder: 'postgres://user:password@db:5432/reports?sslmode=require' }),
            h('p', { style: hint }, t('Use a database URL with driver-specific options such as TLS.', '可在连接串中指定 TLS 等驱动参数。')))
          : h('div', { key: driver, style: stack },
            h('div', { style: line }, field('host', t('Host', '主机'), { placeholder: '127.0.0.1' }),
              field('port', t('Port', '端口'), { defaultValue: drivers[driver][1], inputMode: 'numeric' })),
            h('div', { style: line }, field('user', t('Username', '用户名'), { placeholder: 'readonly' }),
              field('password', t('Password', '密码'), { type: 'password', autoComplete: 'new-password', required: false }))),
        validation && h('span', { role: 'alert', style: { color: 'var(--dsw-alias-state-error-primary)' } }, validation),
        h('p', { style: hint }, t('Use a read-only account. DSH stores the connection string in its credentials on this host.',
          '请使用只读账号。连接串保存在 DSH 主机的凭据存储中。')),
        h('div', { style: line },
          h(Button, { variant: 'primary', type: 'submit', disabled: busy },
            busy ? t('Saving…', '正在保存…') : t('Save and connect', '保存并连接')),
          cancel && h(Button, { onClick: cancel, disabled: busy }, t('Cancel', '取消'))))
    }

    function Panel({ form, remote, locale }) {
      const zh = useSyncExternalStore(fn => locale.subscribe(fn), () => locale.getLocale().active === 'zh')
      const t = (en, cn) => zh ? cn : en
      const config = useSyncExternalStore(fn => form.subscribe(fn), () => form.getSnapshot())
      const ref = config.value?.connection
      const [editing, edit] = useState(false)
      const [confirm, ask] = useState(false)
      const [busy, setBusy] = useState(false)
      const [notice, report] = useState('')
      const [state, setState] = useState('')
      useEffect(() => {
        if (!ref) { setState(''); return }
        let live = true
        const stream = remote.$stream({ name: 'SQLX MCP', open: signal => remote.mcpManager.watch(signal),
          ended: () => Error('SQLX status stream ended') })
        async function watch() {
          for await (const item of stream) {
            if (live) setState(item.value.find(row => row.name === 'sqlx')?.status.state || '')
            item.accept()
          }
        }
        watch().catch(() => { if (live) setState('unknown') })
        return () => { live = false; void stream.dispose() }
      }, [ref, remote])
      async function action(run) {
        setBusy(true)
        report('')
        try { await run() } catch {
          report(t('Operation failed. Check the connection and try again.', '操作失败，请检查连接后重试。'))
        } finally { setBusy(false) }
      }
      function save(dsn, driver) {
        return action(async () => {
          const id = Array.from(crypto.getRandomValues(new Uint8Array(16)), byte =>
            byte.toString(16).padStart(2, '0')).join('')
          const next = dsn ? 'SQLX_DSH_' + driver.toUpperCase() + '_' + id : null
          if (next && !(await remote.credentials.set(next, dsn)).ok) throw Error()
          const op = next ? { op: 'set', path: ['connection'], value: next } : { op: 'unset', path: ['connection'] }
          if (!await form.mutate([op], config.revision)) {
            if (next) await remote.credentials.unset(next)
            report(t('Could not save. Reload the plugin page and try again.', '保存失败，请重新打开插件页面再试。'))
            return
          }
          edit(false)
          ask(false)
          if (ref && !(await remote.credentials.unset(ref)).ok) {
            report(t('The previous credential could not be removed.', '旧连接的凭据未能移除。'))
          }
        })
      }
      const connected = state === 'connected'
      const failed = ['failed','closed','waiting-credentials','unknown'].includes(state)
      const status = !ref ? t('Not configured', '未配置') : connected ? t('Connected', '已连接')
        : failed ? t('Not connected', '未连接') : t('Connecting…', '连接中…')
      const driver = ref?.split('_')[2]?.toLowerCase() || 'postgres'
      const probe = () => action(async () => {
        const result = await remote.mcpManager.probe('sqlx', AbortSignal.timeout(18000))
        report(result.ok && result.value.ok ? t('Connection test passed.', '连接测试通过。')
          : t('Test failed. Check the database address and permissions.', '测试失败，请检查数据库地址和权限。'))
      })
      if (config.status !== 'ready') return null
      return h('section', { style: stack, 'data-sqlx': 'database' },
        h('div', { style: line },
          h('h4', { style: { margin: 0, fontSize: 15, fontWeight: 550 } }, t('Database connection', '数据库连接')),
          h('span', { role: 'status', style: { ...line, gap: 6, color: secondary } },
            h('span', { style: { width: 7, height: 7, borderRadius: '50%', background: !ref ? '#929ba6' : connected ? '#1bbc77' : failed ? '#ec7546' : '#519afa' } }), status),
          h('span', { style: { marginLeft: 'auto', color: secondary } }, t('Read only', '只读'))),
        !config.writable && h('p', { style: hint }, t('This profile is read-only.', '此配置仅可查看。')),
        (!ref || editing) && config.writable
          ? h(Editor, { t, save, busy, initial: driver, cancel: ref ? () => edit(false) : null })
          : ref && h('div', { style: stack },
            h('p', { style: hint }, drivers[driver][0], ' · ',
              connected ? t('Ask your agent to list tables, inspect columns or run a query.', '可以让智能体列出表、查看字段或执行查询。')
                : t('Check your credentials, server address and database permissions.', '请检查凭据、数据库地址和访问权限。')),
            confirm ? h('div', { style: line },
              t('Remove this connection and its saved credential?', '移除此连接并删除已保存的凭据？'),
              h(Button, { variant: 'outline', disabled: busy, onClick: () => save(null) }, t('Remove', '确认移除')),
              h(Button, { disabled: busy, onClick: () => ask(false) }, t('Cancel', '取消')))
              : h('div', { style: line },
                h(Button, { variant: 'outline', disabled: busy, onClick: connected ? probe : () => action(async () => {
                  if (!(await remote.mcpManager.restart('sqlx')).ok) throw Error()
                }) }, connected ? t('Test connection', '测试连接') : t('Reconnect', '重新连接')),
                config.writable && h(Button, { disabled: busy, onClick: () => { edit(true); report('') } }, t('Replace connection', '更换连接')),
                config.writable && h(Button, { disabled: busy, onClick: () => ask(true) }, t('Disconnect', '断开连接')))),
        notice && h('p', { role: 'status', style: hint }, notice))
    }

    return {
      inject: ['slots', 'configForms', 'remote', 'locale'],
      apply(ctx) {
        const form = ctx.configForms.get('mcp-sqlx')
        // DSH 0.3 used dotted remote service names.
        const sep = ctx.get('remote:credentials') ? ':' : '.'
        ctx.inject(['remote' + sep + 'credentials', 'remote' + sep + 'mcpManager'], scope => {
          scope.effect(() => scope.configForms.whileServed(['mcp-sqlx'], () =>
            scope.slots.inject('plugins.bundle.config', () => scope.slots.register({
              name: 'plugins.bundle.config', key: 'dsh-sqlx-mcp',
            }, () => h(Panel, { form, remote: scope.remote, locale: scope.locale })))))
        })
      }
    }
  }
})
