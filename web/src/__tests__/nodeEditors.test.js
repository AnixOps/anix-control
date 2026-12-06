// The node page's editors without the page (UI U7): the protocol request
// bodies of useProtocolEditor (unchanged from the pre-redesign page) and the
// node data helpers.
import { describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { PROTOCOL_FIELDS, anxDestBehaviorsWarnings, anxDestWarnings, defaultSettingsFor, fieldsFor, fillGenerated, parseJsonObject, readField, writeField } from '@/views/admin/nodes/protocolFields'
import { transportProblem, transportsFor } from '@/views/admin/nodes/protocolCapabilities'
import { useProtocolEditor } from '@/views/admin/nodes/useProtocolEditor'
import { buildNodePayload, displayStatus, nodeFormFrom, parentCandidatesFor } from '@/views/admin/nodes/nodeData'

vi.mock('@/api/admin', () => ({
}))

describe('useProtocolEditor', () => {
  it('sends masked secrets back as the placeholder, which keeps the stored values', () => {
    const editor = useProtocolEditor()
    editor.startEdit({
      id: 91,
      type: 'vless',
      port: 443,
      tls: 2,
      settings: '{"flow":"xtls-rprx-vision"}',
      reality_settings: '{"private_key":"********","public_key":"reality-public","short_id":"ab"}'
    })
    const { payload } = editor.buildPayload()
    expect(payload).toMatchObject({ type: 'vless', port: 443, tls: 2, transport: 'tcp', enable: 1, show: 1 })
    expect(JSON.parse(payload.reality_settings)).toEqual({ private_key: '********', public_key: 'reality-public', short_id: 'ab' })
    expect(JSON.parse(payload.settings)).toEqual({ flow: 'xtls-rprx-vision' })
  })

  it('reports invalid JSON and builds WireGuard settings without a relay', async () => {
    const editor = useProtocolEditor()
    editor.startCreate()
    editor.protocolForm.mode = 'json'
    editor.jsonEditorContent.value = 'not json'
    expect(editor.buildPayload()).toMatchObject({ error: 'invalidJson' })

    editor.protocolForm.mode = 'visual'
    await nextTick()
    editor.protocolForm.type = 'wireguard'
    await nextTick()
    Object.assign(editor.wireGuardForm, {
      cidr: '10.88.0.0/24',
      serverPrivateKey: 'server-private',
      serverPublicKey: 'server-public'
    })
    await nextTick()

    const json = editor.visualToJson()
    expect(json).toMatchObject({ type: 'wireguard', port: 51820, transport: 'udp', show: 1 })
    expect(json.settings).toMatchObject({ cidr: '10.88.0.0/24', server_private_key: 'server-private', server_public_key: 'server-public' })
    expect(json.settings).not.toHaveProperty('relay')
    expect(json.settings).not.toHaveProperty('tunnel_type')

    const { payload } = editor.buildPayload()
    expect(payload).toMatchObject({ type: 'wireguard', port: 51820, transport: 'udp', tls: 0 })
    expect(JSON.parse(payload.settings)).not.toHaveProperty('relay')
  })

  it('builds Panabit iWAN settings from the form and reads them back', async () => {
    const editor = useProtocolEditor()
    editor.startCreate()
    editor.protocolForm.mode = 'visual'
    await nextTick()
    editor.protocolForm.type = 'iwan'
    await nextTick()
    expect(editor.protocolForm).toMatchObject({ port: 4500, tls: 0, transport: 'udp' })
    Object.assign(editor.iwanForm, {
      pool: '10.70.0.0/24',
      mtu: 1380,
      allowEncrypt: false,
      fixedAddresses: '7=10.70.0.9\n\n8 10.70.0.10\n'
    })

    const { payload } = editor.buildPayload()
    expect(payload).toMatchObject({ type: 'iwan', port: 4500, transport: 'udp', tls: 0 })
    expect(JSON.parse(payload.settings)).toEqual({
      pool: '10.70.0.0/24',
      mtu: 1380,
      dns_upstream: '1.1.1.1',
      allow_encrypt: false,
      allow_client_to_client: false,
      fixed_addresses: { 7: '10.70.0.9', 8: '10.70.0.10' }
    })

    const other = useProtocolEditor()
    other.startEdit({ id: 5, type: 'iwan', port: 4501, transport: 'udp', settings: payload.settings })
    expect(other.iwanForm).toMatchObject({ pool: '10.70.0.0/24', mtu: 1380, allowEncrypt: false, fixedAddresses: '7=10.70.0.9\n8=10.70.0.10' })
  })

  it('loads a template into the editor and the form', () => {
    const editor = useProtocolEditor()
    editor.startCreate()
    editor.applyTemplate({ name: 'Trojan', type: 'trojan', default_port: 9443, tls: 1, transport: 'ws', settings: '{"a":1}' })
    expect(JSON.parse(editor.jsonEditorContent.value)).toMatchObject({ type: 'trojan', port: 9443, tls: 1, transport: 'ws', settings: { a: 1 } })
    expect(editor.protocolForm).toMatchObject({ type: 'trojan', port: 9443, tls: 1, transport: 'ws' })
    expect(editor.selectedTemplate.value).toBe('Trojan')
  })

  it('offers only the transports and TLS modes the protocol type runs on', async () => {
    const editor = useProtocolEditor()
    editor.startEdit({ id: 7, type: 'hysteria2', port: 11111, tls: 1, transport: 'udp' })
    editor.protocolForm.mode = 'visual'
    await nextTick()
    expect(editor.protocolForm).toMatchObject({ type: 'hysteria2', tls: 1, transport: 'udp' })

    // Switching to Shadowsocks drops Hysteria2's UDP and TLS.
    editor.protocolForm.type = 'shadowsocks'
    await nextTick()
    expect(editor.protocolForm).toMatchObject({ tls: 0, transport: 'tcp' })
    expect(editor.buildPayload().payload).toMatchObject({ type: 'shadowsocks', tls: 0, transport: 'tcp' })

    // A VLESS transport is kept, and Reality moves it to one Reality runs on.
    editor.protocolForm.type = 'vless'
    editor.protocolForm.transport = 'ws'
    await nextTick()
    editor.protocolForm.tls = 2
    await nextTick()
    expect(editor.protocolForm.transport).toBe('tcp')
  })

  it('refuses a transport the protocol cannot run on when saving JSON', () => {
    const editor = useProtocolEditor()
    editor.startCreate()
    editor.protocolForm.mode = 'json'
    editor.jsonEditorContent.value = JSON.stringify({ type: 'shadowsocks', port: 8388, tls: 0, transport: 'ws' })
    expect(editor.buildPayload()).toMatchObject({ error: 'unsupported', problem: { field: 'transport', type: 'shadowsocks', value: 'ws' } })
    editor.jsonEditorContent.value = JSON.stringify({ type: 'vmess', port: 443, tls: 2, transport: 'tcp' })
    expect(editor.buildPayload()).toMatchObject({ error: 'unsupported', problem: { field: 'tls', type: 'vmess', value: 2 } })
    // The tcp an old editor stored for Hysteria2 is sent as udp.
    editor.jsonEditorContent.value = JSON.stringify({ type: 'hysteria2', port: 443, tls: 1, transport: 'tcp' })
    expect(editor.buildPayload().payload).toMatchObject({ transport: 'udp', tls: 1 })
  })

  it('keeps a stored h2 transport without offering it', () => {
    expect(transportsFor('vless', 1, 'tcp')).not.toContain('h2')
    expect(transportsFor('vless', 1, 'h2')).toContain('h2')
    expect(transportsFor('vless', 2, 'h2')).not.toContain('h2')
    expect(transportProblem({ type: 'vless', tls: 2, transport: 'h2' })).toMatchObject({ field: 'transport', value: 'h2' })

    // The JSON tab takes h2 only for the protocol that already has it.
    const h2 = { type: 'vless', port: 443, tls: 1, transport: 'h2' }
    const editor = useProtocolEditor()
    editor.startEdit(h2)
    editor.protocolForm.mode = 'json'
    expect(editor.buildPayload().payload).toMatchObject({ transport: 'h2' })
    editor.startCreate()
    editor.protocolForm.mode = 'json'
    editor.jsonEditorContent.value = JSON.stringify(h2)
    expect(editor.buildPayload()).toMatchObject({ error: 'unsupported', problem: { field: 'transport', value: 'h2' } })
  })
})

describe('protocol form fields', () => {
  it('shows the fields of the protocol, TLS mode and transport', () => {
    const names = protocol => fieldsFor(protocol).map(field => field.key)
    expect(names({ type: 'vless', tls: 2, transport: 'tcp' })).toEqual(['flow', 'server_name', 'fingerprint', 'dest', 'short_id', 'private_key', 'public_key'])
    expect(names({ type: 'vmess', tls: 1, transport: 'ws' })).toEqual(['path', 'host', 'server_name', 'fingerprint', 'allowInsecure'])
    expect(names({ type: 'trojan', tls: 1, transport: 'grpc' })).toContain('serviceName')
    expect(names({ type: 'shadowsocks', tls: 0, transport: 'tcp', settings: {} })).toEqual(['method'])
    expect(names({ type: 'shadowsocks', tls: 0, transport: 'tcp', settings: { method: '2022-blake3-aes-128-gcm' } })).toEqual(['method', 'server_key'])
    expect(names({ type: 'hysteria2', tls: 1, transport: 'udp' })).toEqual(['up_mbps', 'down_mbps', 'obfs', 'server_name', 'allowInsecure'])
    expect(names({ type: 'tuic', tls: 1, transport: 'udp' })).toEqual(['congestion_control', 'server_name', 'allowInsecure'])
  })

  it('writes one key and keeps the others, removing empty values', () => {
    const flow = PROTOCOL_FIELDS.find(field => field.key === 'flow')
    const method = PROTOCOL_FIELDS.find(field => field.key === 'method')
    let protocol = { settings: { flow: 'x', custom: 1 } }
    protocol = writeField(protocol, flow, 'xtls-rprx-vision')
    expect(protocol.settings).toEqual({ flow: 'xtls-rprx-vision', custom: 1 })
    protocol = writeField(protocol, flow, '')
    expect(protocol.settings).toEqual({ custom: 1 })
    // The Shadowsocks method is written to the alias already stored.
    expect(writeField({ settings: { cipher: 'aes-128-gcm' } }, method, 'aes-256-gcm').settings).toEqual({ cipher: 'aes-256-gcm' })
    expect(writeField({ settings: {} }, method, 'aes-256-gcm').settings).toEqual({ method: 'aes-256-gcm' })
    expect(readField({ settings: {} }, method)).toBe('aes-256-gcm')
  })

  it('seeds Reality and the settings of a new type, and keeps custom_config', async () => {
    const editor = useProtocolEditor()
    editor.startCreate()
    editor.protocolForm.tls = 2
    const model = editor.protocolModel.value
    expect(model.reality_settings.dest).toBe('www.apple.com:443')
    expect(model.reality_settings.short_id).toMatch(/^[0-9a-f]{16}$/)
    expect(model.tls_settings).toMatchObject({ server_name: 'www.apple.com', fingerprint: 'chrome' })

    editor.protocolForm.type = 'shadowsocks'
    expect(editor.protocolForm).toMatchObject({ tls: 0, transport: 'tcp' })
    expect(JSON.parse(editor.protocolForm.settings)).toEqual({ method: 'aes-256-gcm' })

    const stored = useProtocolEditor()
    stored.startEdit({ id: 3, type: 'vless', port: 443, tls: 0, custom_config: '{"a":1}' })
    expect(stored.protocolForm.mode).toBe('visual')
    expect(stored.buildPayload().payload).toMatchObject({ custom_config: '{"a":1}' })
    // The JSON tab shows the form, then the form shows what the JSON tab changed.
    stored.protocolForm.mode = 'json'
    expect(JSON.parse(stored.jsonEditorContent.value)).toMatchObject({ type: 'vless', custom_config: { a: 1 } })
    stored.jsonEditorContent.value = JSON.stringify({ type: 'trojan', port: 8443, tls: 1, transport: 'ws', settings: {}, transport_settings: { path: '/w' } })
    stored.protocolForm.mode = 'visual'
    expect(stored.protocolForm).toMatchObject({ type: 'trojan', port: 8443, tls: 1, transport: 'ws' })
    expect(stored.protocolModel.value.transport_settings).toEqual({ path: '/w' })
  })
})

describe('Shadowsocks 2022 server key', () => {
  const methodField = PROTOCOL_FIELDS.find(field => field.key === 'method')
  const keyField = PROTOCOL_FIELDS.find(field => field.key === 'server_key')
  const keyLength = (protocol) => atob(readField(protocol, keyField)).length

  it('is generated with the key length of the cipher when a 2022 cipher is chosen', () => {
    const plain = { type: 'shadowsocks', tls: 0, transport: 'tcp', settings: defaultSettingsFor('shadowsocks') }
    expect(plain.settings.server_key).toBeUndefined()
    const aes128 = fillGenerated(writeField(plain, methodField, '2022-blake3-aes-128-gcm'), methodField)
    expect(keyLength(aes128)).toBe(16)
    const aes256 = fillGenerated(writeField(plain, methodField, '2022-blake3-aes-256-gcm'), methodField)
    expect(keyLength(aes256)).toBe(32)
    expect(readField(aes256, keyField)).not.toBe(readField(fillGenerated(writeField(plain, methodField, '2022-blake3-aes-256-gcm'), methodField), keyField))
  })

  it('keeps an existing key and lets the admin clear it', () => {
    const protocol = { type: 'shadowsocks', settings: { method: '2022-blake3-aes-256-gcm', server_key: 'own' } }
    expect(readField(fillGenerated(protocol, methodField), keyField)).toBe('own')
    expect(readField(fillGenerated(writeField(protocol, keyField, ''), keyField), keyField)).toBe('')
  })
})

describe('Snell protocol', () => {
  it('is TCP without TLS and starts with a random PSK', async () => {
    const editor = useProtocolEditor()
    editor.startCreate()
    editor.protocolForm.type = 'snell'
    await nextTick()
    expect(editor.protocolForm).toMatchObject({ tls: 0, transport: 'tcp' })
    const { payload } = editor.buildPayload()
    expect(payload).toMatchObject({ type: 'snell', tls: 0, transport: 'tcp' })
    const settings = JSON.parse(payload.settings)
    expect(settings.version).toBe(4)
    expect(settings.psk).toMatch(/^[0-9a-f]{32}$/)
    expect(defaultSettingsFor('snell').psk).not.toBe(settings.psk)
    expect(fieldsFor({ type: 'snell', tls: 0, transport: 'tcp', settings }).map(field => field.key)).toEqual(['psk', 'version', 'obfs', 'mode'])
    expect(transportProblem({ type: 'snell', tls: 1, transport: 'tcp' })).toMatchObject({ field: 'tls' })
    expect(transportProblem({ type: 'snell', tls: 0, transport: 'ws' })).toMatchObject({ field: 'transport' })
  })

  it('gets a random PSK from the template too', () => {
    const editor = useProtocolEditor()
    editor.startCreate()
    editor.applyTemplate({ type: 'snell', name: 'Snell', default_port: 6160, tls: 0, transport: 'tcp', settings: '{"version":4}' })
    const settings = JSON.parse(editor.buildPayload().payload.settings)
    expect(settings).toMatchObject({ version: 4 })
    expect(settings.psk).toMatch(/^[0-9a-f]{32}$/)
  })
})

describe('ANX protocol fields', () => {
  const anx = { type: 'anx', tls: 0, transport: 'tcp', settings: {}, tls_settings: {}, reality_settings: {}, transport_settings: {} }

  it('takes a whole "dest_behavior": {…} line', () => {
    const object = { session_tickets: '266/266', flight_records: 'none', max_ccs: 32 }
    expect(parseJsonObject('"dest_behavior": {"session_tickets": "266/266", "flight_records": "none", "max_ccs": 32},', 'dest_behavior')).toEqual(object)
    expect(parseJsonObject('{"session_tickets": "266/266", "flight_records": "none", "max_ccs": 32}', 'dest_behavior')).toEqual(object)
    expect(parseJsonObject('{"session_tickets": ', 'dest_behavior')).toBeNull()
    expect(parseJsonObject('[1]', 'dest_behavior')).toBeNull()
    expect(parseJsonObject('session_tickets=266', 'dest_behavior')).toBeNull()
  })

  it('warns while the dest lacks its site data', () => {
    const withSettings = settings => ({ ...anx, settings })
    expect(anxDestWarnings(withSettings({}))).toEqual(['anxDestBehaviorMissing'])
    expect(anxDestWarnings(withSettings({ dest_behavior: { session_tickets: 'none' } }))).toEqual(['anxDestBehaviorMissing'])
    expect(anxDestWarnings(withSettings({ dest_behavior: { session_tickets: 'none', flight_records: '122/1803' } }))).toEqual([])
    // A dest list: each dest is checked on dest_behavior merged with its own entry.
    const list = { dest: 'a.example:443, b.example:443', dest_behavior: { flight_records: 'none' }, dest_behaviors: { 'a.example:443': { session_tickets: 'none' } } }
    expect(anxDestWarnings(withSettings(list))).toEqual(['anxDestBehaviorMissing'])
    const both = { ...list, dest_behaviors: { ...list.dest_behaviors, 'b.example:443': { session_tickets: '200/200' } } }
    expect(anxDestWarnings(withSettings(both))).toEqual([])
    expect(anxDestBehaviorsWarnings(withSettings({ ...both, dest_behaviors: { ...both.dest_behaviors, 'old.example:443': {} } }))).toEqual(['anxDestBehaviorsStale'])
    expect(fieldsFor(withSettings(list)).map(field => field.key)).toContain('dest_behaviors')
    expect(anxDestWarnings(withSettings({ dest: '' }))).toEqual([])
  })

  it('shows every A2 option and starts from the defaults', () => {
    expect(fieldsFor(anx).map(field => field.key)).toEqual(['server_names', 'dest', 'alpn', 'dest_stack', 'dest_behavior', 'allow_no_sni', 'shape_plain', 'max_streams', 'wg_listen_port', 'bare_listen_port', 'wire_gen', 'min_wire_gen'])
    expect(defaultSettingsFor('anx')).toEqual({
      server_names: ['www.apple.com'],
      dest: 'www.apple.com:443',
      alpn: ['h2', 'http/1.1']
    })
  })

  it('edits lists as arrays and drops an emptied list', () => {
    const names = PROTOCOL_FIELDS.find(field => field.key === 'server_names')
    const edited = writeField(anx, names, ['a.example.com', 'b.example.com'])
    expect(edited.settings.server_names).toEqual(['a.example.com', 'b.example.com'])
    expect(readField(edited, names)).toEqual(['a.example.com', 'b.example.com'])
    expect(writeField(edited, names, []).settings).toEqual({})
  })

  it('stores the A2 switches only when on', () => {
    const noSni = PROTOCOL_FIELDS.find(field => field.key === 'allow_no_sni')
    const on = writeField(anx, noSni, true)
    expect(on.settings).toEqual({ allow_no_sni: true })
    expect(writeField(on, noSni, false).settings).toEqual({})
  })
})

describe('node data', () => {
  it('builds the node body the form has always sent', () => {
    const form = nodeFormFrom({ id: 3, name: 'hk', host: 'hk.example', tags: 'HK', rate: 1.5, sort: 2, status: 1, parent_id: 1, monthly_limit: 2 * 1024 ** 3, monthly_reset_day: 5 })
    expect(buildNodePayload(form)).toEqual({
      name: 'hk', host: 'hk.example', tags: 'HK', rate: 1.5, sort: 2, parent_id: 1, monthly_limit: 2 * 1024 ** 3, monthly_reset_day: 5, status: 1
    })
  })

  it('sends the hosting type only once the form has one from the hosting view', () => {
    const form = nodeFormFrom({ id: 3, name: 'cloud', host: 'a.example', status: 1 })
    expect(form).not.toHaveProperty('hosting_type')
    form.hosting_type = 'big_cloud'
    expect(buildNodePayload(form).hosting_type).toBe('big_cloud')
    expect(buildNodePayload(nodeFormFrom({ id: 4, name: 'x', host: 'b.example', status: 1 }))).not.toHaveProperty('hosting_type')
  })

  it('leaves the node and its descendants out of the parent candidates', () => {
    const nodes = [{ id: 1 }, { id: 2, parent_id: 1 }, { id: 3, parent_id: 2 }, { id: 4 }]
    expect(parentCandidatesFor(nodes, { id: 1 }).map(n => n.id)).toEqual([4])
    expect(parentCandidatesFor(nodes, null)).toHaveLength(4)
  })

  it('derives online and offline from the last heartbeat, as the list endpoint does', () => {
    const now = 1_800_000_000_000
    const seconds = now / 1000
    expect(displayStatus({ status: 2, last_check_at: seconds - 60 }, now)).toBe(1)
    expect(displayStatus({ status: 1, last_check_at: seconds - 600 }, now)).toBe(2)
    expect(displayStatus({ status: 3, last_check_at: seconds - 60 }, now)).toBe(3)
    expect(displayStatus({ status: 0 }, now)).toBe(0)
  })
})
