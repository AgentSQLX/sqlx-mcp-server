// Uses the same connection model as the administration UI. DSH keeps the
// original credentials on the host and applies access per instance.
function Editor({ initial, t, onCancel, onSave, onTest }) {
  const [form, setForm] = useState(initial)
  const [pending, setPending] = useState('')
  const [result, report] = useState(null)
  const [reveal, setReveal] = useState(false)
  const running = useRef(false)
  const c = form.connection
  const sqlite = c?.type === 'sqlite'
  const busy = !!pending
  const changed = !form.edit || isDirty(form)
  const invalid = changed && (!form.dsn || !!form.parseError)
  const fieldStyle = { display: 'grid', gridTemplateColumns: 'minmax(0,1fr)', gap: 6, minWidth: 0, flex: '1 1 178px' }
  const errorStyle = { ...hint, color: 'var(--dsw-alias-state-error-primary)' }
  const groups = [
    [t('MySQL-compatible', 'MySQL 兼容'), ['mysql', 'mariadb', 'percona', 'tidb', 'doris', 'oceanbase', 'starrocks']],
    [t('PostgreSQL-compatible', 'PostgreSQL 兼容'), ['postgres', 'cockroach', 'greenplum', 'opengauss', 'mogdb']],
    [t('Other', '其他'), ['sqlite', 'sqlserver', 'clickhouse']],
  ]

  function updateConnection(next) {
    report(null)
    setForm({ ...form, ...next })
  }
  function change(next) {
    if (next.type === 'sqlite') {
      next = { ...next, params: '' }
      if (c?.sqliteMode === 'memory' && next.sqliteMode === 'file' && next.path === ':memory:') next.path = ''
    }
    updateConnection(liveConnection(next))
  }
  function update(key, value) {
    change({ ...c, [key]: value })
  }
  function paste(dsn) {
    try {
      if (!/^[a-z]+:\/\//.test(dsn)) throw Error('Invalid URL')
      const connection = parseDSN(dsn)
      if (connection.type === 'sqlite' && dsn.includes('?')) throw Error('SQLite options are not supported')
      buildDSN(connection)
      updateConnection({ dsn, connection, parseError: '' })
    } catch (error) {
      updateConnection({ dsn, parseError: error.message })
    }
  }

  function explain(message) {
    const translations = {
      'Enter a host': '请输入主机名或 IP 地址。',
      'Enter a SQLite file path': '请输入 SQLite 文件路径。',
      'Port must be 1–65535': '端口范围为 1 到 65535。',
      'Unsupported database type': '不支持此数据库类型。',
      'SQLite options are not supported': 'SQLite 不支持附加参数。',
      'Encode # as %23 in the DSN': '请将连接串中的 # 编码为 %23。',
      'Invalid percent encoding': '请检查百分号编码。',
      'Parameters must use key=value': '参数格式应为 key=value。',
      'Separate parameters with &; URL-encode spaces, commas and #': '请用 & 分隔参数，空格、逗号和 # 需要 URL 编码。',
    }
    if (Object.hasOwn(translations, message)) return t(message, translations[message])
    if (message.startsWith('Parameter ') && message.endsWith(' must appear only once')) {
      return t(message, '同一个参数只能指定一次。')
    }
    return t('Enter a valid connection string.', '请输入有效的数据库连接串。')
  }

  async function run(save) {
    if (running.current || invalid) return
    running.current = true
    setPending(save ? 'save' : 'test')
    report(null)
    try {
      if (save) await onSave(form)
      else {
        await onTest(form)
        report({ ok: true, message: t('Connected', '连接成功') })
      }
    } catch (error) {
      report({ ok: false, message: error.message })
    } finally {
      running.current = false
      setPending('')
    }
  }

  function field(name, label, value, write, props = {}) {
    return h('label', { style: fieldStyle, key: name }, label,
      h(Input, { name, 'aria-label': label, value, disabled: busy,
        autoComplete: 'off', spellCheck: false, onChange: event => write(event.target.value), ...props }))
  }
  function input(key, label, props) {
    return field(key, label, c[key], value => update(key, value), { 'data-testid': 'connection-' + key, ...props })
  }
  function select(name, label, value, write, children) {
    return h('label', { style: fieldStyle }, label,
      h('select', { name, value, 'data-testid': 'connection-' + name, 'aria-label': label, style: control,
        disabled: busy, onChange: event => write(event.target.value) }, ...children))
  }
  function option(value, label) {
    return h('option', { key: value, value }, label)
  }
  function parameter(key, choices) {
    const selected = new URLSearchParams(c.params).get(key) || ''
    const values = selected && !choices.includes(selected) ? [...choices, selected] : choices
    const tip = optionHint(key, selected)
    const translated = {
      'Omitted; uses driver defaults': '省略此参数，使用驱动默认值。',
      'TLS disabled': '禁用 TLS。',
      'Prefer plaintext; try TLS if required': '优先使用明文，必要时尝试 TLS。',
      'Prefer TLS; plaintext fallback allowed': '优先使用 TLS，允许回退到明文。',
      'Require encryption; hostname not checked': '要求加密，不验证主机名。',
      'Encrypt and verify certificate authority': '加密并验证证书颁发机构。',
      'Encrypt and verify certificate and hostname': '加密并验证证书及主机名。',
      'Enable TLS and verify certificate': '启用 TLS 并验证证书。',
      'TLS without certificate verification': '启用 TLS，但不验证证书。',
      'Require encryption': '要求加密。',
      'Encryption not required': '不强制加密。',
      'Strict encryption; server support required': '严格加密，需要服务器支持。',
      'Enable TLS': '启用 TLS。',
    }
    return h('div', { key, style: { ...fieldStyle, alignSelf: 'start' } },
      select(key, key, selected, value => update('params', withParam(c.params, key, value)),
        [option('', t('Default (omit)', '默认（省略）')), ...values.map(value => option(value, value))]),
      h('p', { style: hint }, t(tip, translated[tip] || '将选定值传给驱动。')))
  }

  const example = !c || sqlite ? 'sqlite:///data/app.db' :
    `${c.type}://user:password@localhost:${ports[c.type]}${c.type === 'sqlserver' ? '?database=app' : '/app'}`
  return h('form', { style: stack, autoComplete: 'off', onSubmit: e => { e.preventDefault(); void run(true) } },
    h('h4', { style: { margin: 0, fontSize: 15, fontWeight: 550 } },
      form.edit ? t('Edit instance', '编辑实例') : t('Add instance', '添加实例')),
    field('name', t('Instance name', '实例名称'), form.name, name => setForm({ ...form, name }),
      { placeholder: defaultName(form), 'data-testid': 'instance-name' }),
    form.hidden ? h('p', { style: hint }, t('The saved connection is hidden to protect its credentials.',
      '为保护凭据，已隐藏连接信息。')) :
      h('div', { style: stack },
        c && h('div', { style: line },
          select('type', t('Database type', '数据库类型'), c.type === 'postgresql' ? 'postgres' : c.type,
            type => change(switchType(c, type)), groups.map(([label, types]) =>
              h('optgroup', { key: label, label }, ...types.map(type => option(type, labels[type]))))),
          sqlite && select('storage', t('Storage', '存储方式'), c.sqliteMode, value => update('sqliteMode', value),
            [option('memory', t('Memory', '内存')), option('file', t('File', '文件'))])),
        sqlite && (c.sqliteMode === 'memory'
          ? h('p', { style: hint }, t('In-memory data is cleared when the connection closes.', '关闭连接后，内存中的数据会清空。'))
          : input('path', t('Absolute file path on the DSH host', 'DSH 主机上的文件绝对路径'), { placeholder: '/data/app.db' })),
        c && !sqlite && h('div', { style: stack },
          h('div', { style: line }, input('host', t('Host', '主机')), input('port', t('Port', '端口'), { inputMode: 'numeric' })),
          h('div', { style: line }, input('user', t('Username', '用户名')),
            input('password', t('Password', '密码'), { type: 'password', autoComplete: 'new-password',
              placeholder: form.hasSecret ? t('Leave blank to keep the password', '留空保留原密码') : undefined })),
          h('div', { style: line }, input('database', t('Database', '数据库名')),
            c.type === 'sqlserver' && input('instance', t('SQL Server instance (optional)', 'SQL Server 实例（可选）'))),
          h('details', null,
            h('summary', { style: { cursor: 'pointer' } }, t('Advanced parameters', '高级参数')),
            h('div', { style: { ...stack, marginTop: 10 } },
              h('div', { style: line }, ...Object.entries(optionsFor(c.type)).map(([key, values]) => parameter(key, values))),
              input('params', t('Parameters', '参数'), { placeholder: 'key=value&key2=value2' })))),
        h('div', { style: { ...line, alignItems: 'end' } },
          field('dsn', t('Connection string', '连接串'), form.dsn, paste, { 'data-testid': 'instance-dsn',
            type: reveal ? 'text' : 'password', autoComplete: 'new-password', placeholder: example }),
          h(Button, { type: 'button', variant: 'outline', 'aria-pressed': reveal, onClick: () => setReveal(!reveal) },
            reveal ? t('Hide', '隐藏') : t('Show', '显示'))),
        form.hasSecret && h('p', { style: hint }, t(
          'Saved credentials are hidden. Re-enter them if you change the driver, host, port, username, SQL Server instance or connection options.',
          '已隐藏原凭据。更改驱动、主机、端口、用户名、SQL Server 实例或连接参数时，请重新输入凭据。')),
        form.parseError && h('p', { role: 'alert', style: errorStyle }, explain(form.parseError))),
    field('memo', t('Notes', '备注'), form.memo, memo => setForm({ ...form, memo })),
    h('div', { style: { ...stack, gap: 6 } },
      h('label', { style: { ...line, gap: 8, width: 'fit-content', cursor: busy ? 'default' : 'pointer' } },
        h('input', { type: 'checkbox', name: 'readOnly', 'data-testid': 'instance-read-only',
          style: { width: 16, height: 16, margin: 0, accentColor: 'var(--dsw-alias-state-business-primary)' },
          checked: form.readOnly, disabled: busy, onChange: e => updateConnection({ readOnly: e.target.checked }) }),
        t('Read only', '只读')),
      h('p', { style: hint }, form.readOnly
        ? t('MCP blocks the execute tool for this instance.', '此实例禁用 MCP 的 execute 工具。')
        : t('MCP allows the execute tool for this instance.', '此实例允许使用 MCP 的 execute 工具。')),
      sqlite ? c.sqliteMode === 'file' && h('p', { style: hint }, form.readOnly
        ? t('DSH opens an existing SQLite file read-only.', 'DSH 以只读方式打开已有的 SQLite 文件。')
        : t('DSH needs read and write access to an existing SQLite file.', 'DSH 需要对已有的 SQLite 文件具有读写权限。'))
        : h('p', { style: hint }, t('The database account determines which SQL operations are allowed.',
          '实际可执行的 SQL 操作取决于数据库账号权限。'))),
    h('p', { style: hint }, t('DSH stores the connection string in its credentials on this host.',
      '连接串保存在 DSH 主机的凭据存储中。')),
    result && h('p', { role: result.ok ? 'status' : 'alert', style: result.ok ? hint : errorStyle,
      'data-testid': 'connection-test-result' }, result.message),
    h('div', { style: line },
      h(Button, { type: 'button', variant: 'outline', disabled: busy || invalid, 'data-testid': 'connection-test',
        onClick: () => run(false) }, pending === 'test' ? t('Testing…', '正在测试…') : t('Test connection', '测试连接')),
      h(Button, { type: 'submit', variant: 'primary', disabled: busy || invalid, 'data-testid': 'instance-save' },
        pending === 'save' ? t('Saving…', '正在保存…') : t('Save', '保存')),
      h(Button, { type: 'button', disabled: busy, onClick: onCancel }, t('Cancel', '取消'))))
}
