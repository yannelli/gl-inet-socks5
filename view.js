module.exports = {
  name: 'AutoSocks',
  data() {
    return {
      settings: { enabled: false, host: '', port: '1080', mode: 'wireguard' },
      loaded: false,
      status: null,
      pending: '',
      notice: '',
      timer: null,
      generation: 0
    }
  },
  mounted() {
    this.refresh()
  },
  beforeDestroy() {
    this.stopPolling()
  },
  methods: {
    request(method, params) {
      return window.$request('call', ['sid', 'autosocks', method, params], {
        timeout: 16000, isCancel: false
      })
    },
    stopPolling() {
      clearTimeout(this.timer)
      this.generation++
    },
    async refresh() {
      const generation = this.generation
      try {
        const config = await this.request('get_config', {})
        if (generation !== this.generation) return
        if (!config.status) throw new Error('Missing status')
        if (!this.loaded) {
          const { enabled, host, port, mode } = config
          this.settings = { enabled, host, port: String(port), mode }
          this.loaded = true
        }
        this.status = config.status
      } catch {
        if (generation !== this.generation) return
        this.status = { state: 'error', message: 'Could not reach Auto SOCKS. Retrying…' }
      }
      this.timer = setTimeout(this.refresh, 5000)
    },
    edit(field, value) {
      this.settings = { ...this.settings, [field]: value }
      this.notice = ''
    },
    async submit(method) {
      if (!this.loaded || this.pending) return
      const draft = this.settings
      const host = draft.host.trim()
      const octets = host.split('.')
      const validOctet = part => /^(0|[1-9]\d{0,2})$/.test(part) && Number(part) <= 255
      if (host && (octets.length !== 4 || !octets.every(validOctet))) {
        this.notice = 'Enter an IPv4 address or leave the server blank to use the gateway.'
        return
      }
      const port = Number(draft.port)
      if (!/^\d{1,5}$/.test(draft.port) || port < 1 || port > 65535) {
        this.notice = 'Enter a port from 1 to 65535.'
        return
      }

      const saving = method === 'set_config'
      const params = { host, port, mode: draft.mode }
      if (saving) {
        params.enabled = draft.enabled
        this.stopPolling()
      }
      const generation = this.generation
      this.pending = method
      this.notice = ''
      try {
        const result = await this.request(method, params)
        if (generation !== this.generation || draft !== this.settings) return
        if (result.error) {
          this.notice = result.error
        } else if (saving) {
          this.notice = result.ok ? 'Settings saved.' : 'Could not save settings.'
          if (result.ok) this.status = null
        } else {
          this.notice = [result.ok ? 'Test passed.' : 'Test failed.', result.endpoint, result.message]
            .filter(Boolean).join(' ')
        }
      } catch {
        if (generation === this.generation && draft === this.settings) {
          this.notice = saving ? 'Could not confirm the save. Try again.' : 'Could not run the test. Try again.'
        }
      } finally {
        if (generation === this.generation) {
          this.pending = ''
          if (saving) this.refresh()
        }
      }
    }
  },
  render(h) {
    const settings = this.settings
    const disabled = !this.loaded || this.pending === 'set_config'
    const status = this.status
    const states = { disabled: 'Disabled', checking: 'Checking', waiting: 'Waiting', active: 'Active', error: 'Error' }
    const modes = {
      wireguard: ['WireGuard', 'Use the active wgclient2 tunnel. It needs one peer and a SOCKS5 server with UDP relay.'],
      tailscale: ['Tailscale', 'Send the router’s Tailscale traffic through encrypted DERP relays over TCP. Direct UDP connections pause while this mode is active.'],
      both: ['WireGuard + Tailscale', 'Use wgclient2 over UDP and Tailscale relays over TCP. Both VPNs must be running. If either fails, both return to normal routing.'],
      tcp: ['TCP outside VPN', 'LAN devices send TCP traffic to public IPv4 addresses and DNS queries through SOCKS5 outside the VPN. Other UDP traffic and IPv6 follow your existing rules.']
    }
    const weak = { color: 'var(--text-weak)' }
    const rowStyle = {
      display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between',
      gap: '8px', padding: '12px 0', borderBottom: '1px solid var(--divider)'
    }
    const field = (label, key, attrs) => {
      const id = 'autosocks-' + key
      const control = key === 'mode'
        ? h('select', {
            class: 'el-input__inner', attrs: { id, disabled }, style: { appearance: 'auto' },
            on: { change: event => this.edit(key, event.target.value) }
          }, Object.keys(modes).map(value => h('option', {
            key: value, attrs: { value }, domProps: { selected: settings.mode === value }
          }, modes[value][0])))
        : h('input', {
            class: 'el-input__inner', attrs: { id, disabled, ...attrs },
            domProps: { value: settings[key] }, on: { input: event => this.edit(key, event.target.value) }
          })
      return h('div', { style: rowStyle }, [
        h('label', { attrs: { for: id }, style: { ...weak, minWidth: '110px' } }, label),
        h('div', {
          class: ['el-input', { 'is-disabled': disabled }],
          style: { flex: '1 1 222px', maxWidth: 'max(280px, 55%)', minWidth: 0 }
        }, [control])
      ])
    }
    const button = (label, method, type) => h('gl-button', {
      props: { type, disabled: !this.loaded || !!this.pending, loading: this.pending === method },
      style: { margin: 0, minWidth: '110px' }, on: { click: () => this.submit(method) }
    }, label)

    return h('div', [
      h('gl-title', { props: { title: 'Auto SOCKS' }, style: { marginBottom: '10px' } }),
      h('gl-card', [h('div', { style: { maxWidth: '635px', lineHeight: '1.5', overflowWrap: 'anywhere' } }, [
        h('div', { style: { paddingBottom: '12px', borderBottom: rowStyle.borderBottom } }, [
          h('div', { attrs: { role: 'status' } }, [
            h('strong', status ? states[status.state] || 'Unknown' : 'Loading…'),
            status && status.endpoint ? ' · ' + status.endpoint : '',
            status && status.message ? h('div', status.message) : null
          ]),
          status && status.updated > 0 ? h('div', { style: weak },
            'Updated ' + new Date(status.updated * 1000).toLocaleString()) : null
        ]),
        h('div', { style: rowStyle }, [
          h('span', { style: weak }, 'Enable Auto SOCKS'),
          h('gl-switch', {
            props: { size: 'small', value: settings.enabled, disabled },
            attrs: { 'aria-label': 'Enable Auto SOCKS', tabindex: disabled ? -1 : 0 },
            on: { input: value => this.edit('enabled', value) },
            nativeOn: { keydown: event => {
              if (!disabled && (event.key === ' ' || event.key === 'Enter')) {
                event.preventDefault()
                event.currentTarget.click()
              }
            } }
          })
        ]),
        field('SOCKS5 server', 'host', { placeholder: 'Automatic (gateway)' }),
        field('Port', 'port', { inputmode: 'numeric' }),
        field('Mode', 'mode'),
        h('div', { style: { marginTop: '12px' } }, (modes[settings.mode] || modes.wireguard)[1]),
        h('div', { style: { display: 'flex', flexWrap: 'wrap', justifyContent: 'center', gap: '10px', marginTop: '20px' } }, [
          button('Test', 'test', 'default'), button('Apply', 'set_config', 'primary')
        ]),
        h('div', { attrs: { role: 'status' }, style: { marginTop: this.notice ? '12px' : 0 } }, this.notice)
      ])])
    ])
  }
}
