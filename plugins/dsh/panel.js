// DSH supplies React and the same controls as the rest of its Plugins page.
window.__ModuleLoader__.load({
  id: 'dsh-sqlx-mcp',
  factory(require) {
    const { createElement: h, useEffect, useState, useRef, useSyncExternalStore } = require('react')
    const { Button, Input } = require('@deepseek-ai/dsh-client-ui-primitives/client')
    const secondary = 'var(--dsw-alias-label-secondary)'
    const border = '1px solid var(--dsw-alias-border-l3)'
    const line = { display: 'flex', flexWrap: 'wrap', gap: 10, alignItems: 'center' }
    const stack = { display: 'grid', gap: 14, minWidth: 0, fontSize: 13, gridTemplateColumns: 'minmax(0,1fr)' }
    const hint = { color: secondary, lineHeight: 1.55, margin: 0 }
    const danger = 'var(--dsw-alias-state-error-primary)'
    const control = {
      height: 34, minWidth: 0, font: 'inherit', fontSize: 14, color: 'inherit', padding: '0 8px',
      background: 'var(--dsw-alias-bg-layer-1)', border: '1px solid var(--dsw-alias-border-l4)',
      borderRadius: 'var(--dsw-radius-md)',
    }
    // @shared

    async function request(t, action, payload = {}) {
      const send = globalThis.__DSH_TRANSPORT__?.fetch ?? ((url, options) => fetch(url, options))
      let data
      try {
        const url = new URL('api/sqlx/instances', document.baseURI)
        const response = await send(url.href, {
          method: 'POST', redirect: 'error', headers: { 'content-type': 'application/json' },
          body: JSON.stringify({ action, ...payload }), signal: AbortSignal.timeout(22000),
        })
        data = await response.json()
        if (!response.ok && !data.error) throw Error()
      } catch {
        throw Error(t('Could not reach the SQLX plugin. Reload and try again.', '无法访问 SQLX 插件，请刷新后重试。'))
      }
      if (!data.error) return data
      const errors = {
        conflict: t('The list changed. Reload before editing.', '实例已变更，请刷新列表后重试。'),
        missing: t('The saved credential is unavailable.', '找不到保存的数据库凭据。'),
        limit: t('The connection list is too large.', '实例配置已超出大小限制。'),
        helper: t('Check the SQLX installation and connection timeout.', '请检查插件安装和连接超时情况。'),
        invalid: t('Check the connection, name and notes.', '请检查连接、名称和备注。'),
        readonly: t('This profile is read-only.', '此配置只允许查看。'),
        'Re-enter credentials after changing the connection target or options.': '更改连接目标或参数后，请重新输入凭据。',
        'Check the database URL, host and credentials. SQLite requires an absolute path or :memory:.': '请检查连接串、主机和凭据。SQLite 需要绝对路径或 :memory:。',
        'Could not connect. Check the database address, credentials and permissions.': '连接失败，请检查地址、凭据和权限。',
        'Could not read metadata. Check the connection, permissions and selection.': '无法读取结构，请检查连接、权限和所选对象。',
      }
      const key = data.error
      if (!Object.hasOwn(errors, key)) throw Error(t('Operation failed. Try again.', '操作失败，请重试。'))
      throw Error(key.includes(' ') ? t(key, errors[key]) : errors[key])
    }

    const icons = {
      star: 'M12 2 15 8.5 22 9.5 17 14.5 18 22 12 18.4 6 22 7 14.5 2 9.5 9 8.5Z',
      plus: 'M12 4v16M4 12h16',
      edit: 'M4 16 17 3l4 4-13 13-5 1ZM14 6l4 4',
      remove: 'M3 6h18M9 6V3h6v3M5 6l1 15h12l1-15M10 10v7M14 10v7',
      table: 'M3 4h18v16H3ZM3 9h18M3 14h18M10 9v11',
      plug: 'M8 3v5m8-5v5M5 8h14v2a7 7 0 0 1-14 0ZM12 17v4',
      refresh: 'M20 10a8 8 0 1 0-1 6M20 4v6h-6',
      back: 'M20 12H4m7-7-7 7 7 7',
    }
    function icon(name, filled = false) {
      return h('svg', { width: 16, height: 16, viewBox: '0 0 24 24', 'aria-hidden': true,
        fill: filled ? 'currentColor' : 'none', stroke: 'currentColor', strokeWidth: 1.7,
        strokeLinecap: 'round', strokeLinejoin: 'round' }, h('path', { d: icons[name] }))
    }

    function Schema({ t, instance, revision, back }) {
      const [page, show] = useState({ objects: [] })
      const [columns, describe] = useState(null)
      const [error, report] = useState('')
      const [busy, setBusy] = useState(false)
      const seq = useRef(0)
      async function load(object, group = '', cursor = '') {
        const turn = ++seq.current
        setBusy(true)
        report('')
        describe(null)
        try {
          const data = await request(t, object ? 'describe_object' : 'list_objects', {
            id: instance.id, revision, arguments: object
              ? { object_type: object.type || 'table', object_name: metadataName(object) }
              : { page_size: 100, ...(group && { group_id: group }), ...(cursor && { cursor }) },
          })
          if (turn !== seq.current) return
          if (object) describe(data.columns ?? data)
          else show({ objects: data.objects || [], group, next: data.next_cursor })
        } catch (e) { if (turn === seq.current) report(e.message) }
        finally { if (turn === seq.current) setBusy(false) }
      }
      useEffect(() => { void load(); return () => { seq.current++ } }, [])
      return h('div', { style: stack },
        h('div', { style: line },
          h(Button, { icon: icon('back'), onClick: back }, t('Instances', '实例列表')),
          h('strong', null, instance.name),
          page.group && h(Button, { onClick: () => load() }, t('All objects', '全部对象'))),
        h('div', { style: line }, ...page.objects.map((o, i) =>
          h(Button, { key: i, variant: 'outline', size: 'sm', icon: icon('table'),
            onClick: () => o.kind === 'table_group' ? load(null, o.group_id) : load(o) },
          o.kind === 'table_group' ? o.prefix + ' (' + o.member_count + ')' : metadataName(o))),
        page.next && h(Button, { onClick: () => load(null, page.group, page.next) }, t('Next page', '下一页'))),
        busy && h('span', { role: 'status' }, t('Loading…', '正在加载…')),
        error && h('span', { role: 'alert', style: { color: danger } }, error),
        !busy && !error && !page.objects.length && h('p', { style: hint }, t('No tables or views', '暂无表或视图')),
        columns && h('pre', { style: { overflow: 'auto', maxHeight: 340, fontSize: 12 } }, JSON.stringify(columns, null, 2)))
    }

    function Panel({ form, locale }) {
      const zh = useSyncExternalStore(fn => locale.subscribe(fn), () => locale.getLocale().active === 'zh')
      const t = (en, cn) => zh ? cn : en
      const config = useSyncExternalStore(fn => form.subscribe(fn), () => form.getSnapshot())
      const [list, setList] = useState(null)
      const [editor, edit] = useState(null)
      const [browse, open] = useState(null)
      const [deleting, ask] = useState(null)
      const [busy, setBusy] = useState(false)
      const [error, report] = useState('')
      const [tests, setTests] = useState({})
      const seq = useRef(0)
      async function load() {
        const turn = ++seq.current
        report('')
        try {
          const result = await request(t, 'list')
          if (turn === seq.current) { setList(result); setTests({}) }
        } catch (e) { if (turn === seq.current) report(e.message) }
      }
      useEffect(() => { void load(); return () => { seq.current++ } }, [config.revision])
      async function run(fn) {
        setBusy(true)
        report('')
        try { await fn() } catch (e) { report(e.message) }
        finally { setBusy(false) }
      }
      async function change(action, values, revision = list.revision) {
        await request(t, action, { revision, ...values })
        edit(null)
        ask(null)
        await load()
      }
      async function test(item) {
        const turn = seq.current
        const mark = value => {
          if (turn === seq.current) setTests(prev => ({ ...prev, [item.id]: value }))
        }
        mark({ pending: true })
        try { mark({ ok: true, ...await request(t, 'test', { revision: list.revision, id: item.id, readOnly: item.readOnly }) }) }
        catch (e) { mark({ ok: false, error: e.message }) }
      }
      function card(item) {
        const active = list.default === item.id
        const result = tests[item.id]
        const address = item.host?.includes(':') ? '[' + item.host + ']' : item.host
        const target = [address && address + (item.port ? ':' + item.port : ''), item.database, item.user].filter(Boolean).join(' · ')
        const action = (kind, label, onClick, disabled = false, style = {}) =>
          h(Button, { 'aria-label': label, title: label, size: 'sm', style: { padding: 6, ...style },
            disabled: busy || disabled, onClick }, icon(kind, kind === 'star' && active))
        return h('article', { key: item.id, 'data-instance': item.id, style: { ...stack, padding: '16px 0', borderBottom: border, gap: 8 } },
          h('div', { style: { ...line, gap: 8 } },
            h('strong', { style: { overflowWrap: 'anywhere', fontSize: 14 } }, item.name),
            h('span', { style: { ...hint, fontSize: 12 } }, labels[item.driver] || item.driver),
            h('span', { style: { ...hint, fontSize: 12, border, borderRadius: 'var(--dsw-radius-md)', padding: '1px 7px' } },
              item.readOnly ? t('MCP read-only', 'MCP 只读') : t('MCP read/write', 'MCP 读写')),
            active && h('span', { style: { color: 'var(--dsw-alias-state-business-primary)', fontSize: 12 } }, t('Default', '默认')),
            h('div', { style: { ...line, gap: 3, marginLeft: 'auto' } },
              action('star', active ? t('Default instance', '默认实例') : t('Set default', '设为默认'),
                () => run(() => change('default', { id: item.id })), active || !config.writable, active ? { color: '#ce9017', opacity: 1 } : {}),
              action('plug', t('Test connection', '测试连接'), () => test(item), result?.pending),
              action('table', t('Browse schema', '浏览结构'), () => open({ item, revision: list.revision })),
              action('edit', t('Edit', '编辑'), () => run(async () => {
                const revision = list.revision
                const stored = await request(t, 'edit', { id: item.id, revision })
                edit({ form: { ...editForm(item, stored), readOnly: item.readOnly }, revision })
              }), !config.writable),
              action('remove', t('Delete', '删除'), () => ask({ item, revision: list.revision }), !config.writable, { color: danger }))),
          target && h('div', { style: { ...hint, overflowWrap: 'anywhere' } }, target),
          item.memo && h('div', { style: { ...hint, overflowWrap: 'anywhere' } }, item.memo),
          (item.unavailable || result) && h('div', { role: 'status',
            style: { color: result?.pending ? secondary : result?.ok ? 'var(--dsw-alias-state-success-primary)' : danger } },
            result?.pending ? t('Testing…', '正在测试…') : result?.ok ? t('Connected', '连接成功') + ' · ' + result.latency_ms + ' ms'
              : result?.error || t('Connection unavailable', '连接不可用')),
          deleting?.item.id === item.id && h('div', { style: line },
            h('span', null, t('Remove this saved connection?', '确认删除该实例？不会删除数据库。')),
            h(Button, { variant: 'outline', size: 'sm', disabled: busy, onClick: () => run(() => change('delete', { id: item.id }, deleting.revision)) }, t('Confirm deletion', '确认删除')),
            h(Button, { size: 'sm', onClick: () => ask(null) }, t('Cancel', '取消'))))
      }

      if (editor) return h(Editor, { initial: editor.form, t, onCancel: () => edit(null),
        onTest: draft => request(t, 'test', {
          ...testRequest(draft).body, revision: editor.revision, id: draft.edit ? draft.id : undefined, readOnly: draft.readOnly,
        }),
        onSave: draft => change('save', {
          ...saveRequest(draft).body, id: draft.edit ? draft.id : undefined, readOnly: draft.readOnly,
        }, editor.revision),
      })
      if (browse) return h(Schema, { instance: browse.item, revision: browse.revision, t, back: () => open(null) })
      return h('section', { style: stack, 'data-sqlx': 'instances' },
        h('div', { style: line },
          h('h4', { style: { margin: 0, fontSize: 15, fontWeight: 550 } }, t('Database instances', '数据库实例')),
          h('div', { style: { ...line, marginLeft: 'auto' } },
            h(Button, { size: 'sm', title: t('Refresh', '刷新'), 'aria-label': t('Refresh instances', '刷新实例'), onClick: load }, icon('refresh')),
            h(Button, { variant: 'primary', disabled: busy || !list || !config.writable, icon: icon('plus'),
              onClick: () => { ask(null); edit({ form: { ...newInstance(), readOnly: false }, revision: list.revision }) } }, t('Add instance', '添加实例')))),
        !!list?.instances.length && h('p', { style: hint }, t(
          'MCP access is set per instance. Database account permissions still apply.',
          '每个实例独立设置 MCP 读写权限，实际操作仍受数据库账号权限限制。')),
        error && h('p', { role: 'alert', style: { color: danger } }, error),
        !list ? !error && t('Loading…', '正在加载…') : list.instances.length
          ? h('div', { style: { borderTop: border } }, list.instances.map(card))
          : h('p', { style: hint }, t('Add a database to query it from this profile. The first instance becomes the default.',
            '添加数据库后，即可在此配置中查询。首个实例将设为默认。')))
    }

    return {
      inject: ['slots', 'configForms', 'remote', 'locale'],
      apply(ctx) {
        const form = ctx.configForms.get('mcp-sqlx')
        ctx.effect(() => ctx.configForms.whileServed(['mcp-sqlx'], () =>
          ctx.slots.inject('plugins.bundle.config', () => ctx.slots.register({
            name: 'plugins.bundle.config', key: 'dsh-sqlx-mcp',
          }, () => h(Panel, { form, locale: ctx.locale })))))
      }
    }
  }
})
