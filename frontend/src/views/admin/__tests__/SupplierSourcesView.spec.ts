import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { nextTick } from 'vue'

import SupplierSourcesView from '../SupplierSourcesView.vue'

const { list, create, update, priorityPreview, discoverChannelScopedDefaults, discover, getDiscoverJob, validate, sync, routeQuery, channelTypes } = vi.hoisted(() => ({
  list: vi.fn(),
  create: vi.fn(),
  update: vi.fn(),
  priorityPreview: vi.fn(),
  discoverChannelScopedDefaults: vi.fn(),
  discover: vi.fn(),
  getDiscoverJob: vi.fn(),
  validate: vi.fn(),
  sync: vi.fn(),
  routeQuery: {} as Record<string, unknown>,
  channelTypes: { value: [
    { channel_type: 1, name: 'OpenAI', base_url: 'https://api.openai.com/v1' },
    { channel_type: 14, name: 'Anthropic', base_url: 'https://api.anthropic.com' },
    { channel_type: 17, name: 'Ali', base_url: 'https://dashscope.aliyuncs.com/compatible-mode/v1' },
    { channel_type: 46, name: 'Baidu V2', base_url: 'https://qianfan.baidubce.com' },
  ] },
}))

vi.mock('@/composables/useNewApiChannelTypes', () => ({
  useNewApiChannelTypes: () => ({
    types: channelTypes,
    loading: false,
    error: null,
    load: vi.fn().mockResolvedValue(undefined),
  }),
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    supplierSources: {
      list,
      create,
      update,
      priorityPreview,
      discoverChannelScopedDefaults,
      discover,
      getDiscoverJob,
      validate,
      sync,
    },
  },
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return { ...actual, useI18n: () => ({ t: (key: string) => key }) }
})

vi.mock('vue-router', () => ({
  useRoute: () => ({ query: routeQuery }),
}))

const source = {
  id: 7,
  supplier_name: '佳杰',
  supplier_lane: 'stbl-5',
  channel_type: 1,
  endpoint: 'https://token.vstecscloud.com/v1',
  base_priority: 100,
  account_concurrency: 1000,
  notes: '首批最低折扣',
  models: [{
    client_model_id: 'deepseek-v4-pro',
    upstream_model_id: 'deepseek-v4-pro',
    purchase_ratio: 0.5,
  }],
  created_at: '2026-08-28T01:00:00Z',
  updated_at: '2026-08-28T01:00:00Z',
}

describe('SupplierSourcesView', () => {
  beforeEach(() => {
    for (const key of Object.keys(routeQuery)) delete routeQuery[key]
    list.mockReset().mockResolvedValue([])
    create.mockReset()
    update.mockReset()
    priorityPreview.mockReset().mockResolvedValue({ entries: [], warnings: [] })
    discoverChannelScopedDefaults.mockReset().mockResolvedValue({ channel_types: [14] })
    discover.mockReset().mockResolvedValue({
      source_id: 7,
      probe_status: 'completed',
      probe_total: 0,
      probe_done: 0,
      upstream_models: [],
      normalized_models: source.models,
      normalized_changes: [],
      suggested_appends: [],
      rejected_candidates: [],
      configured_issues: [],
      probe_results: [],
      needs_confirmation: false,
    })
    getDiscoverJob.mockReset()
    validate.mockReset().mockResolvedValue({ source_id: 7, probe_results: [] })
    sync.mockReset()
  })

  it('fills AppLayout viewport without an in-page title shell', async () => {
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()

    const root = wrapper.get('[data-test="supplier-sources-page"]')
    expect(root.classes()).toEqual(expect.arrayContaining(['supplier-sources-page', 'w-full', 'min-w-0', 'flex', 'flex-col']))
    expect(root.classes()).not.toContain('max-w-7xl')
    expect(root.classes()).not.toContain('mx-auto')
    expect(root.classes()).not.toContain('space-y-6')
    expect(wrapper.find('h1').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('admin.supplierSources.description')
    expect(wrapper.find('[data-test="supplier-sources-workspace"]').exists()).toBe(true)
    expect(wrapper.find('[data-test="priority-preview-button"]').exists()).toBe(true)
  })

  it('defaults a new source to channel default and base priority 100', async () => {
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()

    expect((wrapper.get('[data-test="supplier-lane"]').element as HTMLInputElement).value).toBe('default')
    expect((wrapper.get('[data-test="base-priority"]').element as HTMLInputElement).value).toBe('100')
  })

  it('offers and hydrates BaiduV2 while preserving a custom endpoint during source selection', async () => {
    const qianfanSource = {
      ...source,
      channel_type: 46,
      endpoint: 'https://qianfan.baidubce.com',
    }
    const aliSource = {
      ...source,
      id: 8,
      supplier_name: 'Ali',
      channel_type: 17,
      endpoint: 'https://dashscope-proxy.example.com',
    }
    list.mockResolvedValueOnce([qianfanSource, aliSource])
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()

    const channelType = wrapper.get('[data-test="channel-type"]')
    expect(channelType.findAll('option').map(option => option.attributes('value'))).toContain('46')

    await channelType.setValue('46')
    await nextTick()
    expect((wrapper.get('[data-test="endpoint"]').element as HTMLInputElement).value).toBe(
      'https://qianfan.baidubce.com',
    )

    await wrapper.get('[data-test="source-select-7"]').trigger('click')
    await nextTick()
    expect((channelType.element as HTMLSelectElement).value).toBe('46')

    await wrapper.get('[data-test="source-select-8"]').trigger('click')
    await nextTick()
    expect((channelType.element as HTMLSelectElement).value).toBe('17')
    expect((wrapper.get('[data-test="endpoint"]').element as HTMLInputElement).value).toBe(
      aliSource.endpoint,
    )
    expect(wrapper.get('[data-test="sync-source"]').attributes('disabled')).toBeUndefined()
    expect(wrapper.get('[data-test="discover-source"]').attributes('disabled')).toBeUndefined()
    expect(wrapper.get('[data-test="save-source"]').attributes('disabled')).toBeDefined()
    expect(wrapper.find('[data-test="sync-save-first"]').exists()).toBe(false)
    expect(wrapper.findAll('[data-test="discover-source"], [data-test="save-source"], [data-test="validate-source"], [data-test="sync-source"]').map(button => button.attributes('data-test'))).toEqual([
      'discover-source',
      'save-source',
      'validate-source',
      'sync-source',
    ])
  })

  it('shows blank purchase ratio as dynamic single-account mode with priority base plus 100', async () => {
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()

    expect(wrapper.get('[data-test="model-band-0"]').text()).toContain('admin.supplierSources.singleAccountDynamicMode')
    expect(wrapper.get('[data-test="model-priority-0"]').text()).toContain('200')

    await wrapper.get('[data-test="purchase-ratio"]').setValue('0.18')
    await nextTick()
    expect(wrapper.get('[data-test="model-priority-0"]').text()).toContain('118')
  })

  it('renders single-account dynamic mode and legacy bands cleanly in global priority preview', async () => {
    priorityPreview.mockResolvedValueOnce({
      entries: [
        {
          source_id: 14,
          supplier_name: 'tokensea',
          supplier_lane: 'anthropic',
          single_account_mode: true,
          discount_band: 0,
          discount_priority: 18,
          priority: 118,
          client_model_ids: ['claude-opus-4-6'],
        },
        {
          source_id: 9,
          supplier_name: 'cloudwise',
          supplier_lane: 'openai',
          single_account_mode: false,
          discount_band: 2,
          discount_priority: 20,
          priority: 120,
          client_model_ids: ['gpt-5.2'],
        },
      ],
      warnings: [],
    })
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()

    await wrapper.get('[data-test="priority-preview-button"]').trigger('click')
    await flushPromises()

    expect(wrapper.get('[data-test="preview-mode-14-18"]').text()).toContain('admin.supplierSources.singleAccountDynamicMode')
    expect(wrapper.get('[data-test="preview-mode-14-18"]').text()).toContain('+18')
    expect(wrapper.get('[data-test="preview-mode-9-20"]').text()).toContain('admin.supplierSources.discountBand')
    expect(wrapper.get('[data-test="preview-mode-9-20"]').text()).toContain('2')
  })

  it('sorts mapping rows by ratio without changing saved order or editing and removing the wrong model', async () => {
    const models = [
      { client_model_id: 'high', upstream_model_id: 'high', purchase_ratio: 0.8 },
      { client_model_id: 'low', upstream_model_id: 'low', purchase_ratio: 0.2 },
      { client_model_id: 'equal', upstream_model_id: 'equal', purchase_ratio: 0.2 },
      { client_model_id: 'blank', upstream_model_id: 'blank', purchase_ratio: null },
      { client_model_id: 'full', upstream_model_id: 'full', purchase_ratio: 1 },
    ]
    list.mockResolvedValueOnce([{ ...source, models }])
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()
    await wrapper.get('[data-test="source-select-7"]').trigger('click')
    const displayedModels = () => wrapper.findAll<HTMLInputElement>('[data-test="client-model-id"]')
      .map(input => input.element.value)

    expect(displayedModels()).toEqual(['low', 'equal', 'high', 'blank', 'full'])
    expect(wrapper.get('[data-test="save-source"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-test="sync-source"]').attributes('disabled')).toBeUndefined()

    const lowRow = wrapper.findAll('[data-test="model-mapping-row"]')[0]
    await lowRow.get('[data-test="purchase-ratio"]').setValue('0.9')
    await lowRow.get('[data-test="upstream-model-id"]').setValue('low-upstream')
    expect(displayedModels()).toEqual(['equal', 'high', 'low', 'blank', 'full'])
    await wrapper.findAll('[data-test="model-mapping-row"]')[0].get('button').trigger('click')
    expect(displayedModels()).toEqual(['high', 'low', 'blank', 'full'])

    const savedModels = [models[0], { ...models[1], upstream_model_id: 'low-upstream', purchase_ratio: 0.9 }, models[3], models[4]]
    update.mockResolvedValueOnce({ ...source, models: savedModels })
    await wrapper.get('[data-test="save-source"]').trigger('submit')
    await flushPromises()
    expect(update).toHaveBeenCalledWith(7, expect.objectContaining({ models: savedModels }))
    expect(models.map(model => model.client_model_id)).toEqual(['high', 'low', 'equal', 'blank', 'full'])
    expect(models[1].purchase_ratio).toBe(0.2)

    await wrapper.get('[data-test="copy-source"]').trigger('click')
    expect(displayedModels()).toEqual(['high', 'low', 'blank', 'full'])
  })

  it('selects the supplier source requested by source_id after loading the list', async () => {
    routeQuery.source_id = '7'
    list.mockResolvedValueOnce([
      { ...source, id: 8, supplier_name: 'FMGo', supplier_lane: 'seedance' },
      source,
    ])

    const wrapper = mount(SupplierSourcesView)
    await flushPromises()

    expect((wrapper.get('[data-test="supplier-name"]').element as HTMLInputElement).value).toBe('佳杰')
    expect(wrapper.get('[data-test="source-select-7"]').classes()).toContain('border-primary-500')
  })

  it('saves new and existing sources through create or update only', async () => {
    create.mockResolvedValueOnce(source)
    list.mockResolvedValueOnce([source])
    update.mockResolvedValueOnce({ ...source, notes: '合同已复核' })
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()

    await wrapper.get('[data-test="new-source"]').trigger('click')
    await wrapper.get('[data-test="supplier-name"]').setValue('佳杰')
    await wrapper.get('[data-test="supplier-lane"]').setValue('stbl-5')
    await wrapper.get('[data-test="endpoint"]').setValue('https://token.vstecscloud.com/v1')
    await wrapper.get('[data-test="credential"]').setValue('secret')
    await wrapper.get('[data-test="save-source"]').trigger('submit')
    await flushPromises()

    expect(create).toHaveBeenCalledWith(expect.objectContaining({ base_priority: 100, models: [] }))
    expect(priorityPreview).not.toHaveBeenCalled()
    expect(sync).not.toHaveBeenCalled()

    await wrapper.get('[data-test="source-select-7"]').trigger('click')
    await wrapper.get('[data-test="notes"]').setValue('合同已复核')
    await wrapper.get('[data-test="save-source"]').trigger('submit')
    await flushPromises()

    expect(update).toHaveBeenCalledWith(7, expect.objectContaining({ credential: '', notes: '合同已复核' }))
  })

  it('serializes probe and sync submissions for the selected source', async () => {
    list.mockResolvedValueOnce([source])
    let resolveProbe!: (value: Record<string, unknown>) => void
    discover.mockReturnValueOnce(new Promise(resolve => { resolveProbe = resolve }))
    let resolveSync!: (value: {
      source_id: number
      probe_results: never[]
      changes: never[]
    }) => void
    sync.mockReturnValueOnce(new Promise(resolve => { resolveSync = resolve }))
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()
    await wrapper.get('[data-test="source-select-7"]').trigger('click')

    expect(wrapper.get('[data-test="save-source"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[data-test="discover-source"]').trigger('click')
    await nextTick()

    expect(wrapper.get('[data-test="discover-source"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-test="sync-source"]').attributes('disabled')).toBeDefined()

    resolveProbe({
      source_id: 7,
      probe_status: 'completed',
      probe_total: 0,
      probe_done: 0,
      upstream_models: [],
      normalized_models: source.models,
      normalized_changes: [],
      suggested_appends: [],
      rejected_candidates: [],
      configured_issues: [],
      probe_results: [],
      needs_confirmation: false,
    })
    await flushPromises()
    await wrapper.get('[data-test="validate-source"]').trigger('click')
    await wrapper.get('[data-test="sync-source"]').trigger('click')
    await nextTick()

    expect(wrapper.get('[data-test="sync-source"]').attributes('disabled')).toBeDefined()
    expect(discover).toHaveBeenCalledWith(7, {})
    expect(validate).toHaveBeenCalledWith(7)
    expect(sync).toHaveBeenCalledWith(7)

    resolveSync({ source_id: 7, probe_results: [], changes: [] })
    await flushPromises()
  })

  it('defaults channel-scoped discover only for Anthropic and can enable it for other channels', async () => {
    list.mockResolvedValueOnce([source])
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()
    await wrapper.get('[data-test="source-select-7"]').trigger('click')

    const checkbox = wrapper.get('[data-test="discover-channel-scoped"] input')
    expect((checkbox.element as HTMLInputElement).checked).toBe(false)
    await wrapper.get('[data-test="discover-source"]').trigger('click')
    await flushPromises()
    expect(discover).toHaveBeenCalledWith(7, {})

    discover.mockClear()
    await checkbox.setValue(true)
    await wrapper.get('[data-test="discover-source"]').trigger('click')
    await flushPromises()
    expect(discover).toHaveBeenCalledWith(7, { channelScoped: true })

    const anthropicSource = { ...source, id: 8, channel_type: 14, supplier_lane: 'anthropic' }
    list.mockResolvedValueOnce([anthropicSource])
    const anthropicWrapper = mount(SupplierSourcesView)
    await flushPromises()
    await anthropicWrapper.get('[data-test="source-select-8"]').trigger('click')
    expect(
      (anthropicWrapper.get('[data-test="discover-channel-scoped"] input').element as HTMLInputElement).checked,
    ).toBe(true)
    discover.mockClear()
    await anthropicWrapper.get('[data-test="discover-source"]').trigger('click')
    await flushPromises()
    expect(discover).toHaveBeenCalledWith(8, { channelScoped: true })
  })

  it('requires saving edited supplier facts before syncing the selected source', async () => {
    list.mockResolvedValueOnce([source])
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()
    await wrapper.get('[data-test="source-select-7"]').trigger('click')

    await wrapper.get('[data-test="notes"]').setValue('尚未保存的修改')
    await nextTick()

    expect(wrapper.get('[data-test="sync-source"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-test="discover-source"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-test="sync-save-first"]').text()).toContain(
      'admin.supplierSources.saveBeforeAction',
    )
    await wrapper.get('[data-test="sync-source"]').trigger('click')
    await wrapper.get('[data-test="discover-source"]').trigger('click')
    await wrapper.get('[data-test="validate-source"]').trigger('click')
    expect(discover).not.toHaveBeenCalled()
    expect(sync).not.toHaveBeenCalled()

    await wrapper.get('[data-test="notes"]').setValue(source.notes)
    await nextTick()

    expect(wrapper.get('[data-test="sync-source"]').attributes('disabled')).toBeUndefined()
    expect(wrapper.find('[data-test="sync-save-first"]').exists()).toBe(false)
  })

  it('drafts normalize and probe-passed suggestions into the form without saving', async () => {
    list.mockResolvedValueOnce([source])
    discover.mockResolvedValueOnce({
      source_id: 7,
      probe_status: 'completed',
      probe_total: 1,
      probe_done: 1,
      upstream_models: [{ id: 'deepseek-v4-pro', type: 'chat' }, { id: 'glm-5.1', type: 'chat' }],
      normalized_models: [{
        client_model_id: 'deepseek-v4-pro',
        upstream_model_id: 'deepseek-v4-pro',
        purchase_ratio: 0.5,
      }],
      normalized_changes: [{
        from_client_model_id: 'DeepSeek-V4-Pro',
        from_upstream_model_id: 'DeepSeek-V4-Pro',
        to_client_model_id: 'deepseek-v4-pro',
        to_upstream_model_id: 'deepseek-v4-pro',
      }],
      suggested_appends: [{
        client_model_id: 'glm-5.1',
        upstream_model_id: 'glm-5.1',
        purchase_ratio: 1,
      }],
      rejected_candidates: [{
        upstream_model_id: 'embedding-v1',
        type: 'embeddings',
        reason: 'non_chat_type',
      }],
      configured_issues: [],
      probe_results: [{
        client_model_id: 'glm-5.1',
        upstream_model_id: 'glm-5.1',
        status: 'passed',
      }],
      needs_confirmation: true,
    })
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()
    await wrapper.get('[data-test="source-select-7"]').trigger('click')
    await wrapper.get('[data-test="discover-source"]').trigger('click')
    await flushPromises()

    expect(sync).not.toHaveBeenCalled()
    expect(wrapper.get('[data-test="discover-source"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-test="discover-needs-save"]').text()).toContain(
      'admin.supplierSources.discoverNeedsSave',
    )
    expect(wrapper.get('[data-test="discover-suggested-drafted"]').text()).toContain(
      'admin.supplierSources.suggestedAppendsDrafted',
    )
    const upstreamInputs = wrapper.findAll('[data-test="upstream-model-id"]')
    expect(upstreamInputs).toHaveLength(2)
    expect((upstreamInputs[0].element as HTMLInputElement).value).toBe('deepseek-v4-pro')
    expect((upstreamInputs[1].element as HTMLInputElement).value).toBe('glm-5.1')
    expect(wrapper.find('[data-test="append-suggested"]').exists()).toBe(false)
    expect(wrapper.get('[data-test="sync-source"]').attributes('disabled')).toBeDefined()
  })

  it('drafts probe-passed suggestions alone without auto-sync', async () => {
    list.mockResolvedValueOnce([source])
    discover.mockResolvedValueOnce({
      source_id: 7,
      probe_status: 'completed',
      probe_total: 1,
      probe_done: 1,
      upstream_models: [{ id: 'deepseek-v4-pro', type: 'chat' }, { id: 'glm-5.1', type: 'chat' }],
      normalized_models: source.models,
      normalized_changes: [],
      suggested_appends: [{
        client_model_id: 'glm-5.1',
        upstream_model_id: 'glm-5.1',
        purchase_ratio: 1,
      }],
      rejected_candidates: [],
      configured_issues: [],
      probe_results: [],
      needs_confirmation: true,
    })
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()
    await wrapper.get('[data-test="source-select-7"]').trigger('click')
    await wrapper.get('[data-test="discover-source"]').trigger('click')
    await flushPromises()

    expect(sync).not.toHaveBeenCalled()
    expect(wrapper.get('[data-test="discover-suggested-drafted"]').exists()).toBe(true)
    expect(wrapper.get('[data-test="discover-needs-save"]').exists()).toBe(true)
    expect(wrapper.findAll('[data-test="upstream-model-id"]')).toHaveLength(2)
    expect(wrapper.get('[data-test="sync-source"]').attributes('disabled')).toBeDefined()
  })

  it('polls a running probe job until completed without syncing', async () => {
    vi.useFakeTimers()
    list.mockResolvedValueOnce([source])
    discover.mockResolvedValueOnce({
      source_id: 7,
      job_id: 'job-async-1',
      probe_status: 'running',
      probe_total: 2,
      probe_done: 0,
      upstream_models: [{ id: 'deepseek-v4-pro', type: 'chat' }, { id: 'glm-5.1', type: 'chat' }],
      normalized_models: source.models,
      // Reproduce pre-fix backend JSON null empty slices (blank-screen crash).
      normalized_changes: null as unknown as [],
      suggested_appends: null as unknown as [],
      rejected_candidates: null as unknown as [],
      configured_issues: null as unknown as [],
      probe_results: null as unknown as [],
      needs_confirmation: false,
    })
    getDiscoverJob
      .mockResolvedValueOnce({
        source_id: 7,
        job_id: 'job-async-1',
        probe_status: 'running',
        probe_total: 2,
        probe_done: 1,
        upstream_models: [{ id: 'deepseek-v4-pro', type: 'chat' }, { id: 'glm-5.1', type: 'chat' }],
        normalized_models: source.models,
        normalized_changes: [],
        suggested_appends: [{
          client_model_id: 'glm-5.1',
          upstream_model_id: 'glm-5.1',
          purchase_ratio: 1,
        }],
        rejected_candidates: [],
        configured_issues: [],
        probe_results: [],
        needs_confirmation: false,
      })
      .mockResolvedValueOnce({
        source_id: 7,
        job_id: 'job-async-1',
        probe_status: 'completed',
        probe_total: 2,
        probe_done: 2,
        upstream_models: [{ id: 'deepseek-v4-pro', type: 'chat' }, { id: 'glm-5.1', type: 'chat' }],
        normalized_models: source.models,
        normalized_changes: [],
        suggested_appends: [{
          client_model_id: 'glm-5.1',
          upstream_model_id: 'glm-5.1',
          purchase_ratio: 1,
        }],
        rejected_candidates: [],
        configured_issues: [],
        probe_results: [],
        needs_confirmation: true,
      })
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()
    await wrapper.get('[data-test="source-select-7"]').trigger('click')
    await wrapper.get('[data-test="discover-source"]').trigger('click')
    await flushPromises()

    expect(wrapper.get('[data-test="discover-candidate-progress"]').exists()).toBe(true)
    expect(wrapper.find('[data-test="append-suggested"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="discover-suggested-drafted"]').exists()).toBe(false)
    expect(wrapper.findAll('[data-test="upstream-model-id"]')).toHaveLength(1)
    expect(sync).not.toHaveBeenCalled()

    await vi.advanceTimersByTimeAsync(1000)
    await flushPromises()
    expect(getDiscoverJob).toHaveBeenCalledWith(7, 'job-async-1')
    // Mid-probe: draft suggestions into the form immediately (not only after completed).
    expect(wrapper.get('[data-test="discover-suggested-drafted"]').exists()).toBe(true)
    expect(wrapper.get('[data-test="discover-needs-save"]').exists()).toBe(true)
    expect(wrapper.findAll('[data-test="upstream-model-id"]')).toHaveLength(2)
    expect(wrapper.find('[data-test="append-suggested"]').exists()).toBe(false)

    await vi.advanceTimersByTimeAsync(1000)
    await flushPromises()
    expect(sync).not.toHaveBeenCalled()
    expect(wrapper.find('[data-test="discover-candidate-progress"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="append-suggested"]').exists()).toBe(false)
    expect(wrapper.get('[data-test="discover-needs-save"]').exists()).toBe(true)
    expect(wrapper.findAll('[data-test="upstream-model-id"]')).toHaveLength(2)

    vi.useRealTimers()
  })

  it('does not fabricate discovery results from an unrelated API error', async () => {
    list.mockResolvedValueOnce([source])
    discover.mockRejectedValueOnce(Object.assign(new Error('temporarily unavailable'), {
      data: { retry_after: 30 },
    }))
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()
    await wrapper.get('[data-test="source-select-7"]').trigger('click')
    await wrapper.get('[data-test="discover-source"]').trigger('click')
    await flushPromises()

    expect(wrapper.get('[data-test="sync-error"]').text()).toContain('temporarily unavailable')
    expect(wrapper.find('[data-test="discover-result"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="discover-needs-save"]').exists()).toBe(false)
  })

  it('preserves the last discovery snapshot when polling returns an unrelated API error', async () => {
    vi.useFakeTimers()
    list.mockResolvedValueOnce([source])
    discover.mockResolvedValueOnce({
      source_id: 7,
      job_id: 'job-poll-error',
      probe_status: 'running',
      probe_total: 2,
      probe_done: 1,
      upstream_models: [{ id: 'glm-5.1', type: 'chat' }],
      normalized_models: source.models,
      normalized_changes: [],
      suggested_appends: [{ client_model_id: 'glm-5.1', upstream_model_id: 'glm-5.1', purchase_ratio: 1 }],
      rejected_candidates: [],
      configured_issues: [],
      probe_results: [],
      needs_confirmation: false,
    })
    getDiscoverJob.mockRejectedValueOnce(Object.assign(new Error('temporarily unavailable'), {
      data: { retry_after: 30 },
    }))
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()
    await wrapper.get('[data-test="source-select-7"]').trigger('click')
    await wrapper.get('[data-test="discover-source"]').trigger('click')
    await flushPromises()
    await vi.advanceTimersByTimeAsync(1000)
    await flushPromises()

    expect(wrapper.get('[data-test="sync-error"]').text()).toContain('temporarily unavailable')
    expect(wrapper.get('[data-test="discover-suggested-drafted"]').exists()).toBe(true)
    expect(wrapper.findAll('[data-test="upstream-model-id"]')).toHaveLength(2)
    expect(wrapper.get('[data-test="discover-needs-save"]').exists()).toBe(true)
    expect(wrapper.find('[data-test="discover-candidate-progress"]').exists()).toBe(false)
    expect(sync).not.toHaveBeenCalled()
    vi.useRealTimers()
  })

  it('shows probe failure message and failed_step outside the sync-result block', async () => {
    list.mockResolvedValueOnce([source])
    discover.mockRejectedValueOnce(Object.assign(
      new Error('Supplier model list request failed with HTTP 401'),
      {
        status: 502,
        data: {
          source_id: 7,
          probe_status: 'failed',
          probe_total: 0,
          probe_done: 0,
          upstream_models: [],
          normalized_models: null,
          normalized_changes: [],
          suggested_appends: null,
          rejected_candidates: [],
          configured_issues: [],
          probe_results: [],
          needs_confirmation: false,
          failed_step: 'list_upstream_models',
        },
      },
    ))
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()
    await wrapper.get('[data-test="source-select-7"]').trigger('click')
    await wrapper.get('[data-test="discover-source"]').trigger('click')
    await flushPromises()

    expect(wrapper.get('[data-test="sync-error"]').text()).toContain(
      'Supplier model list request failed with HTTP 401',
    )
    expect(wrapper.get('[data-test="discover-failed-step"]').text()).toContain('list_upstream_models')
    expect(wrapper.get('[data-test="discover-summary"]').text()).toBe(
      'admin.supplierSources.discoverSummary',
    )
    expect(wrapper.find('[data-test="sync-result"]').exists()).toBe(false)
    expect(sync).not.toHaveBeenCalled()
  })

  it('renders account changes returned by sync', async () => {
    list.mockResolvedValueOnce([source])
    sync.mockResolvedValueOnce({
      source_id: 7,
      probe_results: [],
      changes: [{
        account_id: 101, discount_band: 3, action: 'created',
        added_models: ['deepseek-v4-pro', 'qwen-3.7-max'], removed_models: [],
        priority_after: 130, schedulable_after: true,
      }],
    })
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()

    await wrapper.get('[data-test="source-select-7"]').trigger('click')
    await wrapper.get('[data-test="sync-source"]').trigger('click')
    await flushPromises()

    const result = wrapper.get('[data-test="sync-result"]').text()
    expect(result).toContain('deepseek-v4-pro')
    expect(result).toContain('qwen-3.7-max')
    expect(result).toContain('101')
    expect(result).toContain('created')
    expect(result).not.toContain('passed')
    expect(result).not.toContain('admin.supplierSources.configuredProbes')
    expect(validate).not.toHaveBeenCalled()
  })

  it('does not show success when a resolved sync result reports a failed step', async () => {
    list.mockResolvedValueOnce([source])
    sync.mockResolvedValueOnce({
      source_id: 7,
      probe_results: [],
      changes: [],
      failed_step: 'verify_band_3',
    })
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()

    await wrapper.get('[data-test="source-select-7"]').trigger('click')
    await wrapper.get('[data-test="sync-source"]').trigger('click')
    await flushPromises()

    const result = wrapper.get('[data-test="sync-result"]').text()
    expect(result).toContain('verify_band_3')
    expect(result).not.toContain('admin.supplierSources.syncSucceeded')
  })

  it('shows protocol_unsupported validate results from a 422 response without success wording', async () => {
    list.mockResolvedValueOnce([{ ...source, id: 9, supplier_name: 'FMGo', supplier_lane: 'seedance' }])
    const failedResult = {
      source_id: 9,
      probe_results: [{
        client_model_id: 'doubao-seedance-2-0-260128',
        upstream_model_id: 'feimiao-seedance-2-0-260128',
        status: 'protocol_unsupported',
        detail: 'supplier protocol unsupported',
      }],
      failed_step: 'validate',
    }
    validate.mockRejectedValueOnce(Object.assign(new Error('one or more supplier models failed validation'), {
      status: 422,
      reason: 'SUPPLIER_SOURCE_PROBE_FAILED',
      data: failedResult,
    }))
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()

    await wrapper.get('[data-test="source-select-9"]').trigger('click')
    await wrapper.get('[data-test="validate-source"]').trigger('click')
    await flushPromises()

    const result = wrapper.get('[data-test="validate-result"]').text()
    expect(result).toContain('protocol_unsupported')
    expect(result).toContain('doubao-seedance-2-0-260128')
    expect(wrapper.find('[data-test="sync-result"]').exists()).toBe(false)
    expect(sync).not.toHaveBeenCalled()
  })

  it('contains no state machine, audit, activation, pause, or account-group controls', async () => {
    list.mockResolvedValueOnce([source])
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()
    await wrapper.get('[data-test="source-select-7"]').trigger('click')

    const text = wrapper.text().toLowerCase()
    for (const forbidden of ['activation', 'activate', 'pause', 'audit', 'revision', 'group_ids', 'account group']) {
      expect(text).not.toContain(forbidden)
    }
    for (const testID of ['activate-source', 'pause-source', 'audit-history', 'activation-preview']) {
      expect(wrapper.find(`[data-test="${testID}"]`).exists()).toBe(false)
    }
  })

  it('does not offer copy until a saved source is selected', async () => {
    list.mockResolvedValueOnce([source])
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()

    expect(wrapper.find('[data-test="copy-source"]').exists()).toBe(false)
    expect(wrapper.get('[data-test="editor-title"]').text()).toBe('admin.supplierSources.editorNew')

    await wrapper.get('[data-test="source-select-7"]').trigger('click')
    expect(wrapper.get('[data-test="copy-source"]').text()).toBe('admin.supplierSources.copyAsNew')
    expect(wrapper.get('[data-test="editor-title"]').text()).toBe('admin.supplierSources.editorEdit')
  })

  it('copies the selected source into a new editor without saving or exposing credentials', async () => {
    list.mockResolvedValueOnce([
      source,
      { ...source, id: 8, supplier_lane: 'stbl-5 (admin.supplierSources.copySuffix)' },
    ])
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()
    await wrapper.get('[data-test="source-select-7"]').trigger('click')

    await wrapper.get('[data-test="copy-source"]').trigger('click')
    await nextTick()

    expect(wrapper.get('[data-test="editor-title"]').text()).toBe('admin.supplierSources.editorCopy')
    expect(wrapper.get('[data-test="copy-hint"]').text()).toBe('admin.supplierSources.copyHint')
    expect(wrapper.find('[data-test="copy-source"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="sync-source"]').exists()).toBe(false)
    expect(wrapper.get('[data-test="source-select-7"]').classes()).not.toContain('border-primary-500')
    expect((wrapper.get('[data-test="supplier-name"]').element as HTMLInputElement).value).toBe('佳杰')
    expect((wrapper.get('[data-test="supplier-lane"]').element as HTMLInputElement).value).toBe(
      'stbl-5 (admin.supplierSources.copySuffix 2)',
    )
    expect((wrapper.get('[data-test="endpoint"]').element as HTMLInputElement).value).toBe(source.endpoint)
    expect((wrapper.get('[data-test="credential"]').element as HTMLInputElement).value).toBe('')
    expect(wrapper.get('[data-test="credential"]').attributes('required')).toBeDefined()
    expect((wrapper.get('[data-test="client-model-id"]').element as HTMLInputElement).value).toBe('deepseek-v4-pro')
    expect((wrapper.get('[data-test="purchase-ratio"]').element as HTMLInputElement).value).toBe('0.5')
    expect(create).not.toHaveBeenCalled()
    expect(update).not.toHaveBeenCalled()

    await wrapper.get('[data-test="credential"]').setValue('copied-secret')
    await wrapper.get('[data-test="save-source"]').trigger('submit')
    await flushPromises()

    expect(create).toHaveBeenCalledWith(expect.objectContaining({
      supplier_name: '佳杰',
      supplier_lane: 'stbl-5 (admin.supplierSources.copySuffix 2)',
      credential: 'copied-secret',
      models: source.models,
    }))
    expect(update).not.toHaveBeenCalled()
  })

  it('copies unsaved form edits into the new editor instead of the last saved source', async () => {
    list.mockResolvedValueOnce([source])
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()
    await wrapper.get('[data-test="source-select-7"]').trigger('click')

    await wrapper.get('[data-test="supplier-lane"]').setValue('stbl-6')
    await wrapper.get('[data-test="notes"]').setValue('未保存的合同备注')
    await wrapper.get('[data-test="copy-source"]').trigger('click')
    await nextTick()

    expect((wrapper.get('[data-test="supplier-lane"]').element as HTMLInputElement).value).toBe(
      'stbl-6 (admin.supplierSources.copySuffix)',
    )
    expect((wrapper.get('[data-test="notes"]').element as HTMLTextAreaElement).value).toBe('未保存的合同备注')
    expect((wrapper.get('[data-test="credential"]').element as HTMLInputElement).value).toBe('')
    expect(create).not.toHaveBeenCalled()
    expect(update).not.toHaveBeenCalled()
  })

  it('filters the source list by supplier, channel, or model and reports no matches', async () => {
    list.mockResolvedValueOnce([
      source,
      {
        ...source,
        id: 9,
        supplier_name: 'FMGo',
        supplier_lane: 'seedance',
        models: [{
          client_model_id: 'doubao-seedance-2-0-260128',
          upstream_model_id: 'feimiao-seedance-2-0-260128',
          purchase_ratio: 0.5,
        }],
      },
    ])
    const wrapper = mount(SupplierSourcesView)
    await flushPromises()

    expect(wrapper.get('[data-test="source-list-count"]').text()).toBe('2')
    expect(wrapper.find('[data-test="source-select-7"]').exists()).toBe(true)
    expect(wrapper.find('[data-test="source-select-9"]').exists()).toBe(true)

    await wrapper.get('[data-test="source-search"]').setValue('seedance')
    await nextTick()

    expect(wrapper.get('[data-test="source-list-count"]').text()).toBe('1/2')
    expect(wrapper.find('[data-test="source-select-7"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="source-select-9"]').exists()).toBe(true)

    await wrapper.get('[data-test="source-search"]').setValue('unknown-model')
    await nextTick()

    expect(wrapper.get('[data-test="source-search-empty"]').text()).toBe('admin.supplierSources.noSearchResults')
    expect(wrapper.find('[data-test="source-select-7"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="source-select-9"]').exists()).toBe(false)
  })
})
