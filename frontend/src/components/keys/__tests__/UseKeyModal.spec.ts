import { describe, expect, it, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { nextTick } from 'vue'

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string) => key
  })
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({
    copyToClipboard: vi.fn().mockResolvedValue(true)
  })
}))

// Mocking the catalog API also severs the real api/client → i18n import chain,
// keeping the partial vue-i18n mock above sufficient.
const getMePricingCatalog = vi.fn()
const getPublicPricing = vi.fn()
const getAPIKeyCapabilities = vi.fn()
const { saveAsMock } = vi.hoisted(() => ({ saveAsMock: vi.fn() }))
vi.mock('file-saver', () => ({ saveAs: saveAsMock }))

function readBlobAsText(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result))
    reader.onerror = reject
    reader.readAsText(blob)
  })
}
vi.mock('@/api/me-pricing', () => ({
  getMePricingCatalog: (...args: unknown[]) => getMePricingCatalog(...args)
}))
vi.mock('@/api/pricing', () => ({
  getPublicPricing: (...args: unknown[]) => getPublicPricing(...args)
}))
vi.mock('@/api/api-key-capabilities', () => ({
  getAPIKeyCapabilities: (...args: unknown[]) => getAPIKeyCapabilities(...args)
}))

import { TK_QUICKSTART_CLIENTS } from '@/constants/clientIntegrations.tk'
import UseKeyModal from '../UseKeyModal.vue'
import UseKeyGuide from '../UseKeyGuide.vue'

const STUBS = {
  BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' },
  Icon: { template: '<span />' }
}

function mountModal(props: Record<string, unknown>) {
  return mount(UseKeyModal, {
    props: { show: true, apiKey: 'sk-test', baseUrl: 'https://example.com/v1', ...props },
    global: { stubs: STUBS }
  })
}

function mountQuickstartGuide(props: Record<string, unknown>) {
  return mount(UseKeyGuide, {
    props: {
      apiKey: 'sk-test',
      apiKeyId: 7,
      baseUrl: 'https://example.com',
      platform: null,
      routingMode: 'universal',
      showClientTabs: false,
      ...props,
    },
    global: { stubs: STUBS },
  })
}

beforeEach(() => {
  saveAsMock.mockReset()
  getMePricingCatalog.mockReset()
  getPublicPricing.mockReset()
  getAPIKeyCapabilities.mockReset()
  getMePricingCatalog.mockResolvedValue({ models: [] })
  getPublicPricing.mockResolvedValue({ data: [] })
  getAPIKeyCapabilities.mockResolvedValue({ api_key_id: 42, routing_mode: 'universal', models: [] })
})

describe('UseKeyModal — preserved snippet correctness', () => {
  it('renders GPT-5.5 and goals feature in OpenAI Codex config', () => {
    const wrapper = mountModal({ platform: 'openai' })
    const codeBlocks = wrapper.findAll('pre code').map((code) => code.text())
    const configToml = codeBlocks.find((content) => content.includes('model_provider = "OpenAI"'))

    expect(configToml).toBeDefined()
    expect(configToml).toContain('model = "gpt-5.5"')
    expect(configToml).toContain('review_model = "gpt-5.5"')
    expect(configToml).toContain('[features]')
    expect(configToml).toContain('api_key_model_discovery = true')
    expect(configToml).toContain('goals = true')
    expect(configToml).not.toContain('model_reasoning_effort = "xhigh"')
    expect(codeBlocks).toContain('{\n  "OPENAI_API_KEY": "sk-test"\n}')
    expect(wrapper.text()).toContain('auth.json')
  })

  it('normalizes OpenAI Codex and Claude base URLs independently', async () => {
    const wrapper = mount(UseKeyModal, {
      props: {
        show: true,
        apiKey: 'sk-test',
        baseUrl: 'https://example.com',
        platform: 'openai',
        allowMessagesDispatch: true
      },
      global: {
        stubs: {
          BaseDialog: {
            template: '<div><slot /><slot name="footer" /></div>'
          },
          Icon: {
            template: '<span />'
          }
        }
      }
    })

    const codexConfig = wrapper.findAll('pre code')
      .map((code) => code.text())
      .find((content) => content.includes('model_provider = "OpenAI"'))
    expect(codexConfig).toContain('base_url = "https://example.com/v1"')

    const claudeTab = wrapper.findAll('button').find((button) =>
      button.text().includes('keys.useKeyModal.cliTabs.claudeCode')
    )
    expect(claudeTab).toBeDefined()
    await claudeTab!.trigger('click')
    await nextTick()

    const claudeConfig = wrapper.findAll('pre code')
      .map((code) => code.text())
      .find((content) => content.startsWith('export ANTHROPIC_BASE_URL'))
    expect(claudeConfig).toContain('ANTHROPIC_BASE_URL="https://example.com"')
  })

  it('renders GPT-5.5 in OpenAI Codex WebSocket config', async () => {
    const wrapper = mountModal({ platform: 'openai' })
    const wsTab = wrapper.findAll('button').find((b) => b.text().includes('keys.useKeyModal.cliTabs.codexCliWs'))
    expect(wsTab).toBeDefined()
    await wsTab!.trigger('click')
    await nextTick()

    const codeBlocks = wrapper.findAll('pre code').map((code) => code.text())
    const configToml = codeBlocks.find((content) => content.includes('supports_websockets = true'))
    expect(configToml).toBeDefined()
    expect(configToml).toContain('model = "gpt-5.5"')
    expect(configToml).toContain('requires_openai_auth = true')
    expect(configToml).not.toContain('x-openai-actor-authorization')
    expect(configToml).toContain('[features]')
    expect(configToml).toContain('api_key_model_discovery = true')
    expect(configToml).toContain('responses_websockets_v2 = true')
    expect(configToml).toContain('goals = true')
    expect(codeBlocks).toContain('{\n  "OPENAI_API_KEY": "sk-test"\n}')
    expect(wrapper.text()).toContain('auth.json')
  })

  it('uses the current API-key auth contract without legacy actor headers', () => {
    const wrapper = mountModal({ platform: 'openai' })
    const codeBlocks = wrapper.findAll('pre code').map((code) => code.text())
    const configToml = codeBlocks.find((content) => content.includes('model_provider = "OpenAI"'))

    expect(configToml).toBeDefined()
    expect(configToml).toContain('requires_openai_auth = true')
    expect(configToml).not.toContain('experimental_bearer_token')
    expect(configToml).not.toContain('x-openai-actor-authorization')
    expect(codeBlocks).toContain('{\n  "OPENAI_API_KEY": "sk-test"\n}')
  })

  it('retains the current Codex auth contract when the modal reopens or platform changes', async () => {
    const wrapper = mountModal({ platform: 'openai' })
    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true })
    await nextTick()

    expect(wrapper.findAll('pre code').map((code) => code.text()).join('\n')).toContain('requires_openai_auth = true')

    await wrapper.setProps({ platform: 'gemini' })
    await wrapper.setProps({ platform: 'openai' })
    await nextTick()

    const code = wrapper.findAll('pre code').map((block) => block.text()).join('\n')
    expect(code).toContain('requires_openai_auth = true')
    expect(code).not.toContain('x-openai-actor-authorization')
  })

  it('renders GPT-5.4 mini entry in OpenCode config', async () => {
    const wrapper = mountModal({ platform: 'openai' })
    const opencodeTab = wrapper.findAll('button').find((b) => b.text().includes('keys.useKeyModal.cliTabs.opencode'))
    await opencodeTab!.trigger('click')
    await nextTick()

    const codeBlock = wrapper.find('pre code')
    expect(codeBlock.text()).toContain('"name": "GPT-5.4 Mini"')
  })

  it('renders the current GPT-5.5 and GPT-5.4 reasoning variants in OpenCode config', async () => {
    const wrapper = mount(UseKeyModal, {
      props: {
        show: true,
        apiKey: 'sk-test',
        baseUrl: 'https://example.com/v1',
        platform: 'openai'
      },
      global: {
        stubs: {
          BaseDialog: {
            template: '<div><slot /><slot name="footer" /></div>'
          },
          Icon: {
            template: '<span />'
          }
        }
      }
    })

    const opencodeTab = wrapper.findAll('button').find((button) =>
      button.text().includes('keys.useKeyModal.cliTabs.opencode')
    )
    expect(opencodeTab).toBeDefined()
    await opencodeTab!.trigger('click')
    await nextTick()

    const parsed = JSON.parse(wrapper.find('pre code').text())
    const models = parsed.provider.openai.models
    for (const model of ['gpt-5.5', 'gpt-5.4', 'gpt-5.4-mini', 'gpt-5.6', 'gpt-5.6-sol', 'gpt-5.6-terra', 'gpt-5.6-luna', 'gpt-6.3-astra', 'gpt-6.2-sol', 'gpt-6.2-astra', 'gpt-6.1-sol', 'gpt-6-sol', 'gpt-6-luna']) {
      expect(models[model]).toBeDefined()
      expect(models[model].variants).toHaveProperty('xhigh')
    }
    expect(models['gpt-5.5'].name).toBe('GPT-5.5')
    expect(models['gpt-5.4-mini'].name).toBe('GPT-5.4 Mini')
    expect(models['gpt-5.6'].name).toBe('GPT-5.6 (Sol)')
    for (const model of ['gpt-6.3-astra', 'gpt-6.2-sol', 'gpt-6.2-astra']) {
      expect(models[model].variants).toHaveProperty('max')
      expect(models[model].variants).not.toHaveProperty('none')
      expect(models[model].variants).not.toHaveProperty('minimal')
      expect(models[model].variants).not.toHaveProperty('ultra')
      expect(models[model].variants).not.toHaveProperty('persistent')
      expect(models[model].limit).toEqual({ context: 1050000, output: 128000 })
    }
    expect(models['gpt-6.1-sol'].variants).not.toHaveProperty('none')
    expect(models['gpt-6.1-terra']).toEqual({
      name: 'GPT-6.1 Terra',
      limit: { context: 1050000, output: 128000 },
      options: { store: false },
      variants: { none: {}, low: {}, medium: {}, high: {}, xhigh: {}, max: {} }
    })
    expect(models['gpt-6-sol'].variants).toHaveProperty('none')
    expect(models['gpt-6-luna'].limit).toEqual({ context: 1050000, output: 128000 })
  })

  it('exports Claude 5.5 models on the Anthropic provider with adaptive defaults', async () => {
    const wrapper = mount(UseKeyModal, {
      props: { show: true, apiKey: 'sk-test', baseUrl: 'https://example.com/v1', platform: 'anthropic' },
      global: { stubs: { BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' }, Icon: { template: '<span />' } } }
    })
    const tab = wrapper.findAll('button').find(button => button.text().includes('keys.useKeyModal.cliTabs.opencode'))
    expect(tab).toBeDefined()
    await tab!.trigger('click')
    await nextTick()
    const models = JSON.parse(wrapper.find('pre code').text()).provider.anthropic.models
    expect(models['claude-opus-5-5'].limit).toEqual({ context: 1000000, output: 128000 })
    expect(models['claude-opus-5-5'].options).toEqual({ thinking: { type: 'adaptive' }, effort: 'medium' })
    expect(models['claude-opus-5-5'].variants.xhigh.effort).toBe('xhigh')
    expect(models['claude-opus-5-5'].variants).not.toHaveProperty('none')
    expect(models['claude-sonnet-5-5'].limit).toEqual({ context: 1000000, output: 128000 })
    expect(models['claude-sonnet-5-5'].options).toEqual({ thinking: { type: 'adaptive' }, effort: 'high' })
    expect(models['claude-sonnet-5-5'].variants.xhigh.effort).toBe('xhigh')
    expect(models['claude-sonnet-5-5'].variants).not.toHaveProperty('none')
  })

  it.each([
    ['claude-fable-5-1', 'Claude Fable 5.1'],
    ['claude-fable-5-2', 'Claude Fable 5.2'],
    ['claude-mythos-5-2', 'Claude Mythos 5.2']
  ])('exports %s on Anthropic with adaptive thinking and all supported effort levels', async (model, name) => {
    const wrapper = mount(UseKeyModal, {
      props: { show: true, apiKey: 'sk-test', baseUrl: 'https://example.com/v1', platform: 'anthropic' },
      global: { stubs: { BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' }, Icon: { template: '<span />' } } }
    })
    const tab = wrapper.findAll('button').find(button => button.text().includes('keys.useKeyModal.cliTabs.opencode'))
    expect(tab).toBeDefined()
    await tab!.trigger('click')
    await nextTick()
    const config = JSON.parse(wrapper.find('pre code').text()).provider.anthropic.models[model]
    expect(config.name).toBe(name)
    expect(config.limit).toEqual({ context: 1000000, output: 128000 })
    expect(config.modalities).toEqual({ input: ['text', 'image', 'pdf'], output: ['text'] })
    expect(config.options).toEqual({ thinking: { type: 'adaptive' }, effort: 'high' })
    expect(config.variants).toEqual({
      low: { effort: 'low' },
      medium: { effort: 'medium' },
      high: { effort: 'high' },
      xhigh: { effort: 'xhigh' },
      max: { effort: 'max' }
    })
  })

  it('renders Claude Fable 5 OpenCode config with adaptive thinking', async () => {
    const wrapper = mountModal({ platform: 'antigravity' })
    const opencodeTab = wrapper.findAll('button').find((b) => b.text().includes('keys.useKeyModal.cliTabs.opencode'))
    await opencodeTab!.trigger('click')
    await nextTick()

    const claudeConfig = wrapper.findAll('pre code').map((c) => c.text()).find((c) => c.includes('"antigravity-claude"'))
    expect(claudeConfig).toBeDefined()
    const fable = JSON.parse(claudeConfig!).provider['antigravity-claude'].models['claude-fable-5']
    expect(fable.name).toBe('Claude Fable 5')
    expect(fable.options.thinking).toEqual({ type: 'adaptive' })
  })

  it('renders converged gemini ids in antigravity Gemini OpenCode config', async () => {
    const wrapper = mountModal({ platform: 'antigravity' })
    const opencodeTab = wrapper.findAll('button').find((b) => b.text().includes('keys.useKeyModal.cliTabs.opencode'))
    await opencodeTab!.trigger('click')
    await nextTick()

    const geminiConfig = wrapper.findAll('pre code').map((c) => c.text()).find((c) => c.includes('"antigravity-gemini"'))
    const models = JSON.parse(geminiConfig!).provider['antigravity-gemini'].models
    expect(models['gemini-3.8-flash'].name).toBe('Gemini 3.8 Flash')
    expect(models['gemini-4-argon'].name).toBe('Gemini 4 Argon')
    expect(models['gemini-4-neon'].name).toBe('Gemini 4 Neon')
    expect(models['gemini-helium'].name).toBe('Gemini Helium')
    expect(models['gemini-3.1-flash-image']).toBeDefined()
    expect(models['gemini-pro-agent']).toBeUndefined()
    expect(models['gemini-2.5-flash']).toBeUndefined()
    expect(models['gpt-oss-120b-medium']).toBeUndefined()
  })

  it('renders anti-down-grading env vars in Claude Code tab, NONESSENTIAL_TRAFFIC commented out', async () => {
    const wrapper = mountModal({ platform: 'openai', allowMessagesDispatch: true })
    const claudeTab = wrapper.findAll('button').find((b) => b.text().includes('keys.useKeyModal.cliTabs.claudeCode'))
    await claudeTab!.trigger('click')
    await nextTick()

    const joined = wrapper.findAll('pre code').map((c) => c.text()).join('\n')
    expect(joined).toContain('CLAUDE_CODE_DISABLE_ADAPTIVE_THINKING')
    expect(joined).toContain('31999')
    expect(joined).toContain('gpt-5.5[1m]')
    const activeBlocks = wrapper.findAll('pre code').map((c) => c.text())
      .filter((s) => /^\s*export CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1\s*$/m.test(s))
    expect(activeBlocks).toHaveLength(0)
  })

  it('hides Claude flavor for an antigravity group without claude scope', async () => {
    const wrapper = mountModal({ platform: 'antigravity', supportedModelScopes: ['gemini_text', 'gemini_image'] })
    await nextTick()
    expect(wrapper.findAll('button').find((b) => b.text().includes('keys.useKeyModal.cliTabs.claudeCode'))).toBeUndefined()
    const opencodeTab = wrapper.findAll('button').find((b) => b.text().includes('keys.useKeyModal.cliTabs.opencode'))
    await opencodeTab!.trigger('click')
    await nextTick()
    const blocks = wrapper.findAll('pre code').map((c) => c.text())
    expect(blocks.some((c) => c.includes('"antigravity-claude"'))).toBe(false)
    expect(blocks.some((c) => c.includes('"antigravity-gemini"'))).toBe(true)
  })
})

describe('UseKeyGuide — tool-first Quickstart contracts', () => {
  it('generates current Qwen Code settings with the key isolated in .env', async () => {
    getAPIKeyCapabilities.mockResolvedValue({
      api_key_id: 42,
      routing_mode: 'universal',
      models: [{ id: 'qwen3-coder-plus', protocols: ['anthropic'], modalities: ['chat'], routes: [] }],
    })
    const wrapper = mountQuickstartGuide({ selectedClient: 'qwen-code', selectedProtocol: 'anthropic' })
    await flushPromises()
    const files = wrapper.findAll('pre code').map((code) => code.text())
    expect(files[0]).toBe('TOKENKEY_API_KEY=sk-test')
    const settings = JSON.parse(files[1])
    expect(settings.security.auth.selectedType).toBe('anthropic')
    expect(settings.modelProviders.anthropic[0]).toMatchObject({
      envKey: 'TOKENKEY_API_KEY',
      baseUrl: 'https://example.com/v1',
    })
    expect(files[1]).not.toContain('sk-test')
    expect(wrapper.find('[data-tk="quickstart-environment-picker"]').exists()).toBe(true)
  })

  it('switches Qwen Code to OpenAI Chat Completions provider without claiming Responses', async () => {
    getAPIKeyCapabilities.mockResolvedValue({
      api_key_id: 42,
      routing_mode: 'universal',
      models: [{ id: 'qwen3-coder-plus', protocols: ['openai'], modalities: ['chat'], routes: [] }],
    })
    const wrapper = mountQuickstartGuide({ selectedClient: 'qwen-code', selectedProtocol: 'openai' })
    await flushPromises()
    const settings = JSON.parse(wrapper.findAll('pre code')[1].text())
    expect(settings.security.auth.selectedType).toBe('openai')
    expect(settings.modelProviders.openai[0].baseUrl).toBe('https://example.com/v1')
    expect(wrapper.text()).not.toContain('Responses')
  })

  it('routes Qwen Code Anthropic requests through the Antigravity prefix for a direct key', async () => {
    const wrapper = mountQuickstartGuide({
      selectedClient: 'qwen-code',
      selectedProtocol: 'anthropic',
      platform: 'antigravity',
      routingMode: 'direct',
    })
    await flushPromises()
    const settings = JSON.parse(wrapper.findAll('pre code')[1].text())
    expect(settings.modelProviders.anthropic[0].baseUrl).toBe('https://example.com/antigravity/v1')
  })

  it('renders exact Cline OpenAI Compatible fields without an OS selector or client tabs', async () => {
    getAPIKeyCapabilities.mockResolvedValue({
      api_key_id: 42,
      routing_mode: 'universal',
      models: [{ id: 'gpt-5.5', protocols: ['openai'], modalities: ['chat'], routes: [] }],
    })
    const wrapper = mountQuickstartGuide({ selectedClient: 'cline' })
    await flushPromises()
    const fields = wrapper.find('pre code').text()
    expect(fields).toContain('API Provider: OpenAI Compatible')
    expect(fields).toContain('Base URL: https://example.com/v1')
    expect(fields).toContain('Model ID: gpt-5.5')
    expect(wrapper.find('[data-tk="quickstart-environment-picker"]').exists()).toBe(false)
    expect(wrapper.find('[data-tk="quickstart-config-toggle-0"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('keys.useKeyModal.cliTabs.codexCli')
  })


  it.each([
    {
      client: 'trae',
      needles: ['Settings → Models → Add model', 'Provider: Custom / OpenAI Compatible', 'Base URL: https://example.com/v1', 'Model ID: gpt-5.5'],
    },
    {
      client: 'kilo-code',
      needles: ['Settings → Providers → Custom provider', 'API Provider: OpenAI Compatible', 'Model ID: gpt-5.5'],
    },
    {
      client: 'qoder',
      needles: ['Provider: Custom → OpenAI Compatible', 'API type: Chat Completions', 'Base URL: https://example.com/v1'],
      notes: ['quickstart.qoderConfigNote', 'quickstart.qoderSecretHint'],
    },
  ])('renders $client OpenAI Compatible fields', async ({ client, needles, notes }) => {
    getAPIKeyCapabilities.mockResolvedValue({
      api_key_id: 42,
      routing_mode: 'universal',
      models: [{ id: 'gpt-5.5', protocols: ['openai'], modalities: ['chat'], routes: [] }],
    })
    const wrapper = mountQuickstartGuide({ selectedClient: client })
    await flushPromises()
    const fields = wrapper.find('pre code').text()
    for (const needle of needles) {
      expect(fields).toContain(needle)
    }
    for (const note of notes ?? []) {
      expect(wrapper.text()).toContain(note)
    }
    expect(wrapper.find('[data-tk="quickstart-environment-picker"]').exists()).toBe(false)
  })

  it('renders OpenClaw provider JSON for ~/.openclaw/openclaw.json', async () => {
    getAPIKeyCapabilities.mockResolvedValue({
      api_key_id: 42,
      routing_mode: 'universal',
      models: [{ id: 'gpt-5.5', protocols: ['openai'], modalities: ['chat'], routes: [] }],
    })
    const wrapper = mountQuickstartGuide({ selectedClient: 'openclaw' })
    await flushPromises()
    const config = JSON.parse(wrapper.find('pre code').text())
    expect(config.models.providers.tokenkey.baseUrl).toBe('https://example.com/v1')
    expect(config.models.providers.tokenkey.apiKey).toBe('sk-test')
    expect(config.models.providers.tokenkey.api).toBe('openai-completions')
    expect(config.models.providers.tokenkey.models[0].id).toBe('gpt-5.5')
    expect(config.agents.defaults.model.primary).toBe('tokenkey/gpt-5.5')
    expect(wrapper.text()).toContain('quickstart.openclawConfigNote')
    expect(wrapper.text()).toContain('quickstart.openclawSecretHint')
  })

  it('renders Hermes config.yaml and hermes config set commands', async () => {
    getAPIKeyCapabilities.mockResolvedValue({
      api_key_id: 42,
      routing_mode: 'universal',
      models: [{ id: 'gpt-5.5', protocols: ['openai'], modalities: ['chat'], routes: [] }],
    })
    const wrapper = mountQuickstartGuide({ selectedClient: 'hermes' })
    await flushPromises()
    const codes = wrapper.findAll('pre code').map((node) => node.text())
    expect(codes[0]).toContain('provider: custom')
    expect(codes[0]).toContain('base_url: https://example.com/v1')
    expect(codes[0]).toContain('default: gpt-5.5')
    expect(codes[0]).toContain('api_mode: chat_completions')
    expect(codes[1]).toContain('hermes config set model.provider custom')
    expect(codes[1]).toContain('hermes config set OPENAI_API_KEY sk-test')
    expect(wrapper.text()).toContain('quickstart.hermesConfigNote')
    expect(wrapper.text()).toContain('quickstart.hermesSecretHint')
  })

  it('limits OpenCode models to the selected direct key live menu', async () => {
    getMePricingCatalog.mockResolvedValue({
      models: [
        { model_id: 'gpt-5.4-mini', capabilities: [], context_window: 400000, max_output_tokens: 128000 },
        { model_id: 'tenant-custom-model', capabilities: [] },
      ],
    })
    const wrapper = mountQuickstartGuide({
      selectedClient: 'opencode',
      platform: 'openai',
      routingMode: 'direct',
    })
    await flushPromises()

    const config = JSON.parse(wrapper.find('pre code').text())
    expect(Object.keys(config.provider.openai.models)).toEqual([
      'gpt-5.4-mini',
      'tenant-custom-model',
    ])
    expect(config.provider.openai.models['gpt-5.4-mini'].name).toBe('GPT-5.4 Mini')
    expect(config.provider.openai.models['tenant-custom-model']).toEqual({ name: 'tenant-custom-model' })
    expect(config.provider.openai.models['gpt-5.5']).toBeUndefined()
  })

  it('does not advertise the default OpenCode catalog when universal discovery fails', async () => {
    getAPIKeyCapabilities.mockRejectedValue(new Error('capability unavailable'))

    const wrapper = mountQuickstartGuide({ selectedClient: 'opencode' })
    await flushPromises()

    const config = JSON.parse(wrapper.find('pre code').text())
    expect(config.provider.openai.models).toEqual({})
    expect(config.provider.openai.models['gpt-5.5']).toBeUndefined()
  })

  it.each([
    { platform: 'anthropic', alias: 'sonnet-prod' },
    { platform: 'gemini', alias: 'flash-prod' },
  ])('keeps a direct $platform custom alias in OpenCode models', async ({ platform, alias }) => {
    getMePricingCatalog.mockResolvedValue({
      models: [{ model_id: alias, capabilities: [] }],
    })
    const wrapper = mountQuickstartGuide({
      selectedClient: 'opencode',
      platform,
      routingMode: 'direct',
    })
    await flushPromises()

    const config = JSON.parse(wrapper.find('pre code').text())
    expect(config.provider[platform].models).toEqual({
      [alias]: { name: alias },
    })
  })

  it('uses client-specific copy for cURL instead of Codex setup instructions', async () => {
    const wrapper = mountQuickstartGuide({ selectedClient: 'curl' })
    await flushPromises()
    expect(wrapper.text()).toContain('quickstart.clientConfigNote')
    expect(wrapper.text()).not.toContain('keys.useKeyModal.openai.note')
    expect(wrapper.text()).not.toContain('keys.useKeyModal.openai.description')
  })

  it('renders Dify Tool Call config and TokenKey ceilings without claiming streaming validation', async () => {
    getAPIKeyCapabilities.mockResolvedValue({
      api_key_id: 42,
      routing_mode: 'universal',
      models: [{ id: 'gpt-5.5', protocols: ['openai'], modalities: ['chat'], routes: [] }],
    })
    const wrapper = mountQuickstartGuide({
      selectedClient: 'dify',
      keyQuota: 100,
      rateLimit5h: 25,
      rateLimit1d: 0,
      rateLimit7d: 80,
    })
    await flushPromises()
    const files = wrapper.findAll('pre code').map((code) => code.text())
    expect(files[0]).toContain('Function Call Type: Tool Call')
    expect(files[0]).not.toContain('Stream function calling')
    expect(files[1]).toContain('quickstart.keyQuota: $100')
    expect(files[1]).toContain('quickstart.limit1d: quickstart.unlimited')
    expect(wrapper.text()).toContain('quickstart.testToolCall')
    expect(wrapper.text()).toContain('quickstart.difyLimitHint')
  })

  it('renders WorkBuddy models.json with chat/completions URL and tool calling enabled', async () => {
    getMePricingCatalog.mockResolvedValue({
      models: [
        {
          model_id: 'gpt-5.5',
          capabilities: ['tools', 'reasoning'],
          context_window: 200000,
          max_output_tokens: 16384,
        },
      ],
    })
    const wrapper = mountQuickstartGuide({
      selectedClient: 'workbuddy',
      platform: 'openai',
      routingMode: 'direct',
    })
    await flushPromises()
    const config = JSON.parse(wrapper.find('pre code').text())
    expect(config.models[0]).toEqual({
      id: 'gpt-5.5',
      name: 'gpt-5.5',
      vendor: 'TokenKey',
      apiKey: '${TK_FULLTEST_KEY}',
      url: 'https://example.com/v1/chat/completions',
      maxInputTokens: 200000,
      maxOutputTokens: 16384,
      supportsToolCall: true,
      supportsImages: false,
      supportsReasoning: true,
    })
    expect(config.availableModels).toEqual(['gpt-5.5'])
    expect(wrapper.text()).toContain('quickstart.workbuddyModelsHint')
    expect(wrapper.text()).toContain('quickstart.codebuddyModelsConfigNote')
    expect(wrapper.text()).toContain('quickstart.testToolCall')
  })

  it('renders CodeBuddy models.json at ~/.codebuddy/models.json', async () => {
    getMePricingCatalog.mockResolvedValue({
      models: [{ model_id: 'gpt-5.5', capabilities: ['tools'] }],
    })
    const wrapper = mountQuickstartGuide({
      selectedClient: 'codebuddy',
      platform: 'openai',
      routingMode: 'direct',
    })
    await flushPromises()
    expect(wrapper.find('pre code').text()).toContain('"url": "https://example.com/v1/chat/completions"')
    expect(wrapper.text()).toContain('~/.codebuddy/models.json')
  })
})

describe('UseKeyModal — redesign (picker / test / CC-only / raw tabs)', () => {
  it('injects the live servable model into the Gemini CLI snippet (no free-text hint)', async () => {
    getMePricingCatalog.mockResolvedValue({
      models: [
        { model_id: 'gemini-3.8-flash', capabilities: ['vision'], context_window: 1048576 },
        { model_id: 'gemini-3-flash', capabilities: [] }
      ]
    })
    const wrapper = mountModal({ platform: 'gemini', apiKeyId: 42 })
    await flushPromises()
    await nextTick()

    expect(getMePricingCatalog).toHaveBeenCalledWith({ apiKeyId: 42 })
    const joined = wrapper.findAll('pre code').map((c) => c.text()).join('\n')
    // first servable gemini model is injected; trailing /v1 is stripped from GOOGLE_GEMINI_BASE_URL
    expect(joined).toContain('GOOGLE_GEMINI_BASE_URL="https://example.com"')
    expect(joined).toContain('GEMINI_MODEL="gemini-3.8-flash"')
    expect(joined).not.toContain('gemini-3-flash-preview')
    const settingsBlock = wrapper.findAll('pre code').map((c) => c.text()).find((c) => c.includes('"selectedType"'))!
    const settings = JSON.parse(settingsBlock)
    expect(settings.security.auth.selectedType).toBe('gemini-api-key')
    expect(settings.experimental.dynamicModelConfiguration).toBe(true)
    expect(settings.modelConfigs.modelDefinitions['gemini-3.8-flash'].isVisible).toBe(true)
    expect(settings.modelConfigs.modelDefinitions['gemini-3-flash'].isVisible).toBe(true)
    expect(settings.modelConfigs.modelIdResolutions['gemini-3.8-flash']).toEqual({
      default: 'gemini-3.8-flash',
      contexts: [],
    })
    // the picker offers exactly the servable ids
    const options = wrapper.findAll('option').map((o) => o.text())
    expect(options).toContain('gemini-3.8-flash')
    expect(options).toContain('gemini-3-flash')
  })

  it('generates Antigravity CLI (agy) shell env and settings.json with bare customModels and /antigravity prefix for direct antigravity keys', async () => {
    getMePricingCatalog.mockResolvedValue({
      models: [
        { model_id: 'gemini-4-argon', capabilities: ['thinking'], context_window: 1048576 },
        { model_id: 'gemini-3-flash', capabilities: [] },
        { model_id: 'gemini-3.1-flash-image', capabilities: [] },
      ]
    })
    const wrapper = mount(UseKeyGuide, {
      props: {
        apiKey: 'sk-test-1234567890abcdef',
        baseUrl: 'https://example.com/v1',
        platform: 'antigravity',
        routingMode: 'direct',
        apiKeyId: 43,
        selectedClient: 'antigravity-cli',
      },
      global: { stubs: STUBS }
    })
    await flushPromises()
    await nextTick()

    const blocks = wrapper.findAll('pre code').map((c) => c.text())
    expect(blocks[0]).toContain('export GOOGLE_GEMINI_BASE_URL="https://example.com/antigravity"')
    expect(blocks[0]).toContain('export GEMINI_API_KEY="sk-test-1234567890abcdef"')
    const settings = JSON.parse(blocks[1]!)
    expect(settings.modelProvider).toBe('gemini')
    expect(settings.model).toBe('Gemini 4 Argon (High)')
    expect(settings.customModelsConfig.customModels['gemini-4-argon']).toEqual({
      modelName: 'gemini-4-argon',
      label: 'gemini-4-argon',
      toolFormatterType: 'TOOL_FORMATTER_TYPE_NONE',
    })
    expect(settings.customModelsConfig.customModels['gemini-3-flash'].modelName).toBe('gemini-3-flash')
    expect(settings.customModelsConfig.customModels['gemini-3.1-flash-image']).toBeUndefined()
  })

  it('CC-only anthropic group offers only Claude Code (no curl/python/opencode) + warning', async () => {
    const wrapper = mountModal({ platform: 'anthropic', apiKeyId: 7, claudeCodeOnly: true })
    await flushPromises()
    await nextTick()

    const tabLabels = wrapper.findAll('button').map((b) => b.text())
    expect(tabLabels.some((t) => t.includes('keys.useKeyModal.cliTabs.claudeCode'))).toBe(true)
    expect(tabLabels.some((t) => t.includes('keys.useKeyModal.cliTabs.curl'))).toBe(false)
    expect(tabLabels.some((t) => t.includes('keys.useKeyModal.cliTabs.python'))).toBe(false)
    expect(tabLabels.some((t) => t.includes('keys.useKeyModal.cliTabs.opencode'))).toBe(false)
    expect(wrapper.text()).toContain('keys.useKeyModal.ccOnlyWarning')
  })

  it('adds cURL + Python tabs for a non-CC anthropic group with a correct curl body', async () => {
    const wrapper = mountModal({ platform: 'anthropic', apiKeyId: 9, claudeCodeOnly: false })
    await flushPromises()
    await nextTick()

    const curlTab = wrapper.findAll('button').find((b) => b.text().includes('keys.useKeyModal.cliTabs.curl'))
    expect(curlTab).toBeDefined()
    await curlTab!.trigger('click')
    await nextTick()

    const snippet = wrapper.findAll('pre code').map((c) => c.text()).join('\n')
    expect(snippet).toContain('/v1/messages')
    expect(snippet).toContain('x-api-key: sk-test')
    expect(snippet).toContain('anthropic-version: 2023-06-01')
  })

  it('emits a correct OpenAI-compat curl (Bearer auth, /v1/chat/completions)', async () => {
    const wrapper = mountModal({ platform: 'openai', apiKeyId: 11 })
    await flushPromises()
    await nextTick()
    const curlTab = wrapper.findAll('button').find((b) => b.text().includes('keys.useKeyModal.cliTabs.curl'))
    await curlTab!.trigger('click')
    await nextTick()
    const snippet = wrapper.findAll('pre code').map((c) => c.text()).join('\n')
    expect(snippet).toContain('/v1/chat/completions')
    expect(snippet).toContain('Authorization: Bearer sk-test')
    expect(snippet).toContain('"max_tokens": 64')
  })

  it('appends kimi-k3 video chat+base64 and responses snippets without replacing the text ping', async () => {
    getMePricingCatalog.mockResolvedValue({
      models: [
        { model_id: 'gpt-5.5', capabilities: [] },
        { model_id: 'kimi-k3', capabilities: [] },
      ],
    })
    const wrapper = mountModal({ platform: 'openai', apiKeyId: 11, initialModel: 'kimi-k3' })
    await flushPromises()
    await nextTick()
    const curlTab = wrapper.findAll('button').find((b) => b.text().includes('keys.useKeyModal.cliTabs.curl'))
    await curlTab!.trigger('click')
    await nextTick()
    expect(wrapper.find('[data-testid="quickstart-kimi-k3-video-hint"]').exists()).toBe(true)
    const snippet = wrapper.findAll('pre code').map((c) => c.text()).join('\n')
    expect(snippet).toContain('"content": "Hello"')
    expect(snippet).toContain('/v1/chat/completions')
    expect(snippet).toContain('data:video/mp4;base64')
    expect(snippet).toContain('/v1/responses')
    expect(snippet).toContain('input_video')
    expect(snippet).toContain('video_url')
  })

  it('Test key button verifies the key live and shows the verbatim error', async () => {
    getMePricingCatalog.mockResolvedValue({ models: [{ model_id: 'gpt-5.5', capabilities: [] }] })
    const fetchMock = vi.fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({ data: [{ id: 'gpt-5.5' }] }), { status: 200 }))
      .mockResolvedValueOnce(new Response('{"error":{"message":"Invalid API key"}}', { status: 401 }))
    vi.stubGlobal('fetch', fetchMock)

    const wrapper = mountModal({ platform: 'openai', apiKeyId: 3 })
    await flushPromises()
    await nextTick()

    const testBtn = wrapper.findAll('button').find((b) => b.text().includes('keys.useKeyModal.testKey'))
    expect(testBtn).toBeDefined()
    await testBtn!.trigger('click')
    await flushPromises()
    await nextTick()

    expect(fetchMock).toHaveBeenCalledTimes(2)
    expect(fetchMock.mock.calls[0][0] as string).toContain('/v1/models')
    expect(fetchMock.mock.calls[1][0] as string).toContain('/v1/chat/completions')
    expect(wrapper.text()).toContain('Invalid API key')

    vi.unstubAllGlobals()
  })
})

describe('UseKeyModal — universal keys', () => {
  it('shows client guide without requiring a fixed group platform', async () => {
    const wrapper = mountModal({
      platform: null,
      routingMode: 'universal',
      apiKeyId: 42,
    })
    await flushPromises()

    expect(wrapper.text()).not.toContain('keys.useKeyModal.noGroupTitle')
    expect(wrapper.text()).toContain('keys.useKeyModal.cliTabs.claudeCode')
    expect(wrapper.text()).toContain('keys.useKeyModal.cliTabs.codexCli')
  })

  it('loads the automatic-routing model menu from the per-key capability SSOT', async () => {
    getAPIKeyCapabilities.mockResolvedValue({
      api_key_id: 42,
      routing_mode: 'universal',
      models: [{
        id: 'claude-opus-4-8',
        protocols: ['anthropic'],
        modalities: ['chat'],
        routes: [],
      }],
    })

    const wrapper = mountModal({
      platform: null,
      routingMode: 'universal',
      apiKeyId: 42,
    })
    await flushPromises()

    expect(getAPIKeyCapabilities).toHaveBeenCalledWith(42)
    expect(getMePricingCatalog).not.toHaveBeenCalled()
    expect(getPublicPricing).not.toHaveBeenCalled()
    expect(wrapper.text()).not.toContain('keys.useKeyModal.modelsEmpty')
    expect(wrapper.find('select').findAll('option').some((o) => o.text().includes('claude-opus-4-8'))).toBe(true)
  })

  it('rejects a deep-linked model outside the live catalog', async () => {
    getAPIKeyCapabilities.mockResolvedValue({ api_key_id: 42, routing_mode: 'universal', models: [] })

    const wrapper = mountModal({
      platform: null,
      routingMode: 'universal',
      apiKeyId: 42,
      initialModel: 'claude-haiku-4-5',
    })
    await flushPromises()

    expect(wrapper.text()).toContain('keys.useKeyModal.modelsEmpty')
    expect(wrapper.find('[data-tk="use-key-model-select"]').exists()).toBe(false)
    expect(wrapper.get('[data-tk="use-key-model-manual"]').element).toMatchObject({ value: 'claude-haiku-4-5' })
    expect(wrapper.findAll('pre code').map((code) => code.text()).join('\n')).toContain('claude-haiku-4-5')
  })

  it('keeps copyable setup snippets when the automatic-routing menu is empty', async () => {
    getAPIKeyCapabilities.mockResolvedValue({ api_key_id: 7, routing_mode: 'universal', models: [] })

    const wrapper = mountQuickstartGuide({ selectedClient: 'claude-code' })
    await flushPromises()

    expect(wrapper.text()).toContain('keys.useKeyModal.modelsEmpty')
    expect(wrapper.find('[data-tk="use-key-model-select"]').exists()).toBe(false)
    expect(wrapper.get('[data-tk="use-key-model-manual"]').element).toMatchObject({ value: 'YOUR_MODEL_ID' })
    const snippet = wrapper.findAll('pre code').map((code) => code.text()).join('\n')
    expect(snippet).toContain('export ANTHROPIC_BASE_URL=')
    expect(snippet).toContain('YOUR_MODEL_ID')
    expect(wrapper.get('[data-tk="use-key-test"]').attributes('disabled')).toBeDefined()
    expect(wrapper.emitted('modelChange')?.at(-1)).toEqual([''])

    await wrapper.get('[data-tk="use-key-model-manual"]').setValue('claude-opus-4-8')
    await nextTick()
    expect(wrapper.findAll('pre code').map((code) => code.text()).join('\n')).toContain('claude-opus-4-8')
    expect(wrapper.get('[data-tk="use-key-test"]').attributes('disabled')).toBeDefined()
  })

  it('blocks invented model probes but still shows setup snippets, then recovers after retry', async () => {
    getAPIKeyCapabilities
      .mockRejectedValueOnce(new Error('capability unavailable'))
      .mockResolvedValueOnce({
        api_key_id: 42,
        routing_mode: 'universal',
        models: [{
          id: 'claude-opus-4-8',
          protocols: ['anthropic'],
          modalities: ['chat'],
          routes: [],
        }],
      })

    const wrapper = mountQuickstartGuide({ selectedClient: 'claude-code' })
    await flushPromises()

    expect(wrapper.find('[data-tk="use-key-model-select"]').exists()).toBe(false)
    expect(wrapper.get('[data-tk="use-key-model-manual"]').element).toMatchObject({ value: 'YOUR_MODEL_ID' })
    expect(wrapper.get('[data-tk="use-key-test"]').attributes('disabled')).toBeDefined()
    expect(wrapper.findAll('pre code').map((code) => code.text()).join('\n')).toContain('YOUR_MODEL_ID')
    expect(wrapper.get('[data-tk="use-key-models-error"]').text()).toContain('keys.useKeyModal.modelsLoadError')
    expect(wrapper.emitted('modelChange')?.at(-1)).toEqual([''])

    await wrapper.get('[data-tk="use-key-models-retry"]').trigger('click')
    await flushPromises()

    expect(getAPIKeyCapabilities).toHaveBeenCalledTimes(2)
    const select = wrapper.get('[data-tk="use-key-model-select"]')
    expect(select.findAll('option').map((option) => option.text())).toEqual(['claude-opus-4-8'])
    expect(wrapper.get('[data-tk="use-key-test"]').attributes('disabled')).toBeUndefined()
    expect(wrapper.findAll('pre code').map((code) => code.text()).join('\n')).toContain('claude-opus-4-8')
  })
})

describe('UseKeyGuide — model picker persistence', () => {
  it('keeps a manually picked model when the URL deep-link prop catches up', async () => {
    getMePricingCatalog.mockResolvedValue({
      models: [
        { model_id: 'claude-fable-5', capabilities: [] },
        { model_id: 'claude-sonnet-4-6', capabilities: [] },
      ],
    })

    const wrapper = mountQuickstartGuide({
      selectedClient: 'claude-code',
      platform: 'anthropic',
      routingMode: 'direct',
      initialModel: null,
    })
    await flushPromises()

    const select = wrapper.get('[data-tk="use-key-model-select"]')
    expect((select.element as HTMLSelectElement).value).toBe('claude-fable-5')

    await select.setValue('claude-sonnet-4-6')
    await flushPromises()
    expect((select.element as HTMLSelectElement).value).toBe('claude-sonnet-4-6')

    await wrapper.setProps({ initialModel: 'claude-sonnet-4-6' })
    await flushPromises()
    expect((select.element as HTMLSelectElement).value).toBe('claude-sonnet-4-6')
    expect(wrapper.emitted('modelChange')?.at(-1)).toEqual(['claude-sonnet-4-6'])
  })

  it('restores a deep-linked anthropic model after the live catalog loads', async () => {
    getMePricingCatalog.mockResolvedValue({
      models: [
        { model_id: 'claude-fable-5', capabilities: [] },
        { model_id: 'claude-sonnet-4-6', capabilities: [] },
      ],
    })

    const wrapper = mountQuickstartGuide({
      selectedClient: 'claude-code',
      platform: 'anthropic',
      routingMode: 'direct',
      initialModel: 'claude-sonnet-4-6',
    })
    await flushPromises()

    const select = wrapper.get('[data-tk="use-key-model-select"]')
    expect((select.element as HTMLSelectElement).value).toBe('claude-sonnet-4-6')
    expect(wrapper.emitted('modelChange')?.at(-1)).toEqual(['claude-sonnet-4-6'])
  })

  // Scenario: API Key users can load a routed catalog remotely or download it for older clients.
  it('offers remote and downloadable Codex catalogs for Composite API keys', async () => {
    const manifest = {
      models: [
        {
          slug: 'claude-opus-4-8',
          default_reasoning_level: 'medium',
          supported_reasoning_levels: [{ effort: 'max', description: 'Maximum reasoning depth' }],
          input_modalities: ['text'],
          model_messages: { instructions_template: 'Use the routed model.' }
        },
        {
          slug: 'grok-4.6',
          default_reasoning_level: 'high',
          supported_reasoning_levels: [{ effort: 'xhigh', description: 'Extra-high reasoning depth' }],
          input_modalities: ['text'],
          model_messages: { instructions_template: 'Use the routed model.' }
        }
      ]
    }
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      status: 200,
      text: async () => JSON.stringify(manifest)
    })
    vi.stubGlobal('fetch', fetchMock)

    const wrapper = mount(UseKeyModal, {
      props: {
        show: true,
        apiKey: 'sk-composite-test',
        baseUrl: 'https://example.com/v1',
        platform: 'composite'
      },
      global: {
        stubs: {
          BaseDialog: {
            template: '<div><slot /><slot name="footer" /></div>'
          },
          Icon: {
            template: '<span />'
          }
        }
      }
    })

    const codexTab = wrapper.findAll('button').find((button) =>
      button.text().includes('keys.useKeyModal.cliTabs.codexCli')
    )
    expect(codexTab).toBeDefined()
    await codexTab!.trigger('click')
    await nextTick()

    const unixConfig = wrapper.findAll('pre code')
      .map((code) => code.text())
      .find((content) => content.includes('[model_providers.OpenAI]'))
    expect(unixConfig).toContain('model_catalog_url = "https://example.com/v1/models"')
    expect(unixConfig).toContain('requires_openai_auth = true')

    await wrapper.get('[data-testid="codex-model-catalog-mode"]').setValue('file')

    await wrapper.get('[data-testid="codex-model-catalog-fetch"]').trigger('click')
    await flushPromises()

    expect(fetchMock).toHaveBeenCalledWith(
      'https://example.com/v1/models?format=codex',
      expect.objectContaining({
        headers: expect.objectContaining({ Authorization: 'Bearer sk-composite-test' })
      })
    )
    expect(wrapper.get('[data-testid="codex-model-catalog"]').text())
      .toContain('keys.useKeyModal.codexModelCatalog.download')

    const loadedUnixConfig = wrapper.findAll('pre code')
      .map((code) => code.text())
      .find((content) => content.includes('[model_providers.OpenAI]'))
    expect(loadedUnixConfig).toContain('model = "claude-opus-4-8"')
    expect(loadedUnixConfig).toContain('review_model = "claude-opus-4-8"')
    expect(loadedUnixConfig).not.toContain('model = "gpt-5.5"')
    expect(loadedUnixConfig).toContain('model_catalog_json = "~/.codex/codex-models.json"')
    expect(loadedUnixConfig).not.toContain('model_catalog_url')

    const downloadButton = wrapper.findAll('button').find((button) =>
      button.text().includes('keys.useKeyModal.codexModelCatalog.download')
    )
    expect(downloadButton).toBeDefined()
    await downloadButton!.trigger('click')
    expect(saveAsMock).toHaveBeenCalledWith(expect.any(Blob), 'codex-models.json')
    const downloadedBlob = saveAsMock.mock.calls[0]?.[0] as Blob
    expect(JSON.parse(await readBlobAsText(downloadedBlob))).toEqual(manifest)

    const windowsTab = wrapper.findAll('button').find((button) => button.text().trim() === 'Windows')
    expect(windowsTab).toBeDefined()
    await windowsTab!.trigger('click')
    await nextTick()

    const windowsConfig = wrapper.findAll('pre code')
      .map((code) => code.text())
      .find((content) => content.includes('[model_providers.OpenAI]'))
    // Codex does not expand %userprofile% in config.toml; it only expands ~/.
    expect(windowsConfig).toContain('model_catalog_json = "~/.codex/codex-models.json"')
    expect(windowsConfig).not.toContain('%userprofile%')
    expect(wrapper.get('[data-testid="codex-model-catalog"]').text())
      .toContain('%userprofile%\\.codex\\codex-models.json')
  })

  it.each(['anthropic', 'gemini', 'antigravity', 'grok', 'kimi', 'zhipu', 'deepseek', 'minimax', 'opencode_go'] as const)(
    'offers Codex catalog configuration for the %s routed group',
    async (platform) => {
      const wrapper = mount(UseKeyModal, {
        props: {
          show: true,
          apiKey: `sk-${platform}-test`,
          baseUrl: 'https://example.com/v1',
          platform
        },
        global: {
          stubs: {
            BaseDialog: {
              template: '<div><slot /><slot name="footer" /></div>'
            },
            Icon: {
              template: '<span />'
            }
          }
        }
      })

      const codexTab = wrapper.findAll('button').find((button) =>
        button.text().includes('keys.useKeyModal.cliTabs.codexCli')
      )
      expect(codexTab).toBeDefined()
      await codexTab!.trigger('click')
      await nextTick()

      expect(wrapper.find('[data-testid="codex-model-catalog"]').exists()).toBe(true)
      const config = wrapper.findAll('pre code')
        .map((code) => code.text())
        .find((content) => content.includes('[model_providers.OpenAI]'))
      expect(config).toContain('model_catalog_url = "https://example.com/v1/models"')
      expect(config).toContain('base_url = "https://example.com/v1"')
      expect(config).toContain('wire_api = "responses"')
    }
  )

  // Scenario: the platform-preferred model remains selected when the downloaded catalog contains it.
  it('keeps the preferred Composite default when it exists in the catalog', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
      ok: true,
      status: 200,
      text: async () => JSON.stringify({
        models: [
          { slug: 'claude-opus-4-8' },
          { slug: 'gpt-5.5' }
        ]
      })
    }))

    const wrapper = mount(UseKeyModal, {
      props: {
        show: true,
        apiKey: 'sk-composite-test',
        baseUrl: 'https://example.com/v1',
        platform: 'composite'
      },
      global: {
        stubs: {
          BaseDialog: {
            template: '<div><slot /><slot name="footer" /></div>'
          },
          Icon: {
            template: '<span />'
          }
        }
      }
    })

    const codexTab = wrapper.findAll('button').find((button) =>
      button.text().includes('keys.useKeyModal.cliTabs.codexCli')
    )
    expect(codexTab).toBeDefined()
    await codexTab!.trigger('click')
    await wrapper.get('[data-testid="codex-model-catalog-fetch"]').trigger('click')
    await flushPromises()

    const config = wrapper.findAll('pre code')
      .map((code) => code.text())
      .find((content) => content.includes('[model_providers.OpenAI]'))
    expect(config).toContain('model = "gpt-5.5"')
    expect(config).toContain('review_model = "gpt-5.5"')
  })

  it('offers remote and optional file catalogs for OpenAI in both transport modes and on both platforms', async () => {
    const fetchMock = vi.fn()
    vi.stubGlobal('fetch', fetchMock)
    const wrapper = mount(UseKeyModal, {
      props: {
        show: true,
        apiKey: 'sk-openai-test',
        baseUrl: 'https://example.com/v1',
        platform: 'openai'
      },
      global: {
        stubs: {
          BaseDialog: {
            template: '<div><slot /><slot name="footer" /></div>'
          },
          Icon: {
            template: '<span />'
          }
        }
      }
    })

    for (const transport of ['keys.useKeyModal.cliTabs.codexCli', 'keys.useKeyModal.cliTabs.codexCliWs']) {
      await wrapper.findAll('button').find((button) => button.text().trim() === transport)!.trigger('click')
      for (const os of ['macOS / Linux', 'Windows']) {
        await wrapper.findAll('button').find((button) => button.text().trim() === os)!.trigger('click')
        const configToml = wrapper.findAll('pre code')
          .map((code) => code.text())
          .find((content) => content.includes('model_provider = "OpenAI"'))
        expect(configToml).toContain('model = "gpt-5.5"')
        expect(configToml).toContain('[model_providers.OpenAI]\nname = "OpenAI"\nbase_url = "https://example.com/v1"\nmodel_catalog_url = "https://example.com/v1/models"')
        expect(configToml).not.toContain('model_catalog_json')
        expect(configToml).toContain('requires_openai_auth = true')
        expect(configToml).not.toContain('client_version')
        expect(wrapper.find('[data-testid="codex-model-catalog"]').exists()).toBe(true)

        await wrapper.get('[data-testid="codex-model-catalog-mode"]').setValue('file')
        const fileConfig = wrapper.findAll('pre code')
          .map((code) => code.text())
          .find((content) => content.includes('model_provider = "OpenAI"'))!
        expect(fileConfig).toContain('model_catalog_json = "~/.codex/codex-models.json"')
        expect(fileConfig).not.toContain('model_catalog_url')
        expect(fileConfig.indexOf('model_catalog_json')).toBeLessThan(fileConfig.indexOf('[model_providers.OpenAI]'))
        await wrapper.get('[data-testid="codex-model-catalog-mode"]').setValue('remote')
      }
    }
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it.each([1024 * 1024 - 1, 1024 * 1024, 1024 * 1024 + 1])(
    'uses file mode only when the manifest exceeds the remote byte limit (%s bytes)',
    async (responseBytes) => {
      const manifest = { models: [{ slug: 'gpt-5.5', description: '' }] }
      manifest.models[0]!.description = 'x'.repeat(responseBytes - JSON.stringify(manifest).length)
      const responseText = JSON.stringify(manifest)
      vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
        ok: true,
        status: 200,
        text: async () => responseText
      }))
      const wrapper = mount(UseKeyModal, {
        props: {
          show: true,
          apiKey: 'sk-test',
          baseUrl: 'https://example.com/v1',
          platform: 'openai'
        },
        global: {
          stubs: {
            BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' },
            Icon: { template: '<span />' }
          }
        }
      })

      await wrapper.get('[data-testid="codex-model-catalog-fetch"]').trigger('click')
      await flushPromises()

      const oversized = responseBytes > 1024 * 1024
      const mode = wrapper.get('[data-testid="codex-model-catalog-mode"]')
      expect((mode.element as HTMLSelectElement).value).toBe(oversized ? 'file' : 'remote')
      expect((mode.get('option[value="remote"]').element as HTMLOptionElement).disabled).toBe(oversized)
      const config = wrapper.findAll('pre code').map((code) => code.text())
        .find((content) => content.includes('model_provider = "OpenAI"'))!
      if (oversized) {
        expect(config).toContain('model_catalog_json = "~/.codex/codex-models.json"')
        expect(config).not.toContain('model_catalog_url')
        expect(wrapper.text()).toContain('keys.useKeyModal.codexModelCatalog.oversized')
        await wrapper.findAll('button').find((button) =>
          button.text().includes('keys.useKeyModal.codexModelCatalog.download')
        )!.trigger('click')
        const downloaded = saveAsMock.mock.calls[0]?.[0] as Blob
        expect(JSON.parse(await readBlobAsText(downloaded))).toEqual(manifest)

        await wrapper.setProps({ apiKey: 'sk-new-group' })
        expect((mode.get('option[value="remote"]').element as HTMLOptionElement).disabled).toBe(false)
        expect(wrapper.text()).not.toContain('keys.useKeyModal.codexModelCatalog.oversized')
      } else {
        expect(config).toContain('model_catalog_url = "https://example.com/v1/models"')
        expect(config).not.toContain('model_catalog_json')
      }
    }
  )

  // Codex rejects these removed top-level keys, and network_access now only
  // exists as a boolean under [sandbox_workspace_write].
  it('generates only config keys supported by current Codex clients', async () => {
    const wrapper = mount(UseKeyModal, {
      props: {
        show: true,
        apiKey: 'sk-test',
        baseUrl: 'https://example.com/v1',
        platform: 'openai'
      },
      global: {
        stubs: {
          BaseDialog: { template: '<div><slot /><slot name="footer" /></div>' },
          Icon: { template: '<span />' }
        }
      }
    })

    for (const transport of ['keys.useKeyModal.cliTabs.codexCli', 'keys.useKeyModal.cliTabs.codexCliWs']) {
      const transportTab = wrapper.findAll('button').find(
        (button) => button.text().trim() === transport
      )
      expect(transportTab).toBeDefined()
      await transportTab!.trigger('click')
      await nextTick()

      const configToml = wrapper.findAll('pre code')
        .map((code) => code.text())
        .find((content) => content.includes('model_provider = "OpenAI"'))!
      expect(configToml).not.toContain('disable_response_storage')
      expect(configToml).not.toContain('windows_wsl_setup_acknowledged')
      expect(configToml).not.toMatch(/^network_access = "enabled"$/m)
      expect(configToml).toContain('[sandbox_workspace_write]\nnetwork_access = true')
    }

    await wrapper.setProps({ platform: 'deepseek' })
    await nextTick()
    const codexTab = wrapper.findAll('button').find(
      (button) => button.text().includes('keys.useKeyModal.cliTabs.codexCli')
    )
    expect(codexTab).toBeDefined()
    await codexTab!.trigger('click')
    await nextTick()

    const routedConfig = wrapper.findAll('pre code')
      .map((code) => code.text())
      .find((content) => content.includes('[model_providers.OpenAI]'))!
    expect(routedConfig).not.toContain('disable_response_storage')
    expect(routedConfig).not.toContain('windows_wsl_setup_acknowledged')
    expect(routedConfig).not.toMatch(/^network_access = "enabled"$/m)
  })
})


describe('UseKeyGuide public preview', () => {
  it.each(TK_QUICKSTART_CLIENTS)('renders $name through the shared generator without credential requests', async client => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockRejectedValue(new Error('preview must be offline'))
    const wrapper = mountQuickstartGuide({
      preview: true, apiKey: 'YOUR_TOKENKEY_API_KEY', apiKeyId: undefined,
      selectedClient: client.guideId,
    })
    await flushPromises()
    const config = wrapper.findAll('pre code').map(block => block.text()).join('\n')
    // Some clients reference a local environment variable in their file.
    expect(wrapper.text()).toContain('YOUR_TOKENKEY_API_KEY')
    expect(config).toContain('YOUR_MODEL_ID')
    expect(wrapper.text()).not.toContain('keys.useKeyModal.testConnection')
    wrapper.vm.runTest()
    await wrapper.vm.warmupGateway()
    expect(getAPIKeyCapabilities).not.toHaveBeenCalled()
    expect(getPublicPricing).not.toHaveBeenCalled()
    expect(getMePricingCatalog).not.toHaveBeenCalled()
    expect(fetchMock).not.toHaveBeenCalled()
    wrapper.unmount()
    fetchMock.mockRestore()
  })
})


describe('Gemini image alias instructions', () => {
  it.each(['nano-2', 'nano-pro'])('requests image output for %s in cURL and Python', async (model) => {
    getMePricingCatalog.mockResolvedValue({ models: [{ model_id: model, capabilities: ['image'] }] })
    const wrapper = mountModal({ platform: 'gemini', apiKeyId: 42 })
    await flushPromises()
    for (const tab of ['curl', 'python']) {
      await wrapper.findAll('button').find((button) => button.text().includes(`keys.useKeyModal.cliTabs.${tab}`))!.trigger('click')
      await nextTick()
      const snippet = wrapper.findAll('pre code').map((code) => code.text()).join('\n')
      expect(snippet).toContain(`${model}:generateContent`)
      const payload = tab === 'curl'
        ? JSON.parse(snippet.split("--data-binary '")[1].split("' \\")[0])
        : JSON.parse(JSON.parse(snippet.match(/payload = json.loads\((.*)\)/)![1]))
      expect(payload.generationConfig.responseModalities).toEqual(['TEXT', 'IMAGE'])
    }
  })
})


describe('UseKeyModal shared Codex image authentication', () => {
  it.each(['codex', 'codex-ws'])('offers native image mode and preserves legacy setup for %s', async (client) => {
    const wrapper = mount(UseKeyGuide, { props: { apiKey: 'sk-test', baseUrl: 'https://example.com', platform: 'openai', selectedClient: 'codex', selectedTransport: client === 'codex-ws' ? 'websocket' : 'http' }, global: { stubs: STUBS } })
    expect(wrapper.findAll('pre code').map(block => block.text()).join('\n')).toContain('requires_openai_auth = true')
    await wrapper.get('[data-testid="codex-auth-mode-api-key"]').trigger('click')
    const code = wrapper.findAll('pre code').map(block => block.text()).join('\n')
    expect(code).toContain('requires_openai_auth = false')
    expect(code).toContain('experimental_bearer_token = "sk-test"')
    expect(code).toContain('x-openai-actor-authorization')
    expect(code).toContain('image_generation = true')
    expect(code).toContain('web_search = "live"')
    expect(code).not.toContain('"OPENAI_API_KEY"')
    await wrapper.get('[data-testid="codex-auth-mode-legacy"]').trigger('click')
    expect(wrapper.findAll('pre code').map(block => block.text()).join('\n')).toContain('"OPENAI_API_KEY": "sk-test"')
    wrapper.unmount()
  })
})
