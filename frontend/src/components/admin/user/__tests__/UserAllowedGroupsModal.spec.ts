import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import type { AdminUser } from '@/types'
import UserAllowedGroupsModal from '../UserAllowedGroupsModal.vue'

const mocks = vi.hoisted(() => ({ list: vi.fn(), update: vi.fn(), showSuccess: vi.fn(), showError: vi.fn() }))
vi.mock('@/api/admin', () => ({ adminAPI: { groups: { list: mocks.list }, users: { update: mocks.update } } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: mocks.showSuccess, showError: mocks.showError }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
afterEach(() => vi.restoreAllMocks())
const response = { items: [{ id: 7, name: 'Exclusive', platform: 'openai', is_exclusive: true, subscription_type: 'standard', status: 'active', rate_multiplier: 1 }] }
beforeEach(() => {
  vi.clearAllMocks()
  vi.spyOn(console, 'error').mockImplementation(() => {})
  mocks.list.mockResolvedValue(response)
  mocks.update.mockResolvedValue(undefined)
})
async function openDialog() {
  const wrapper = mount(UserAllowedGroupsModal, {
    props: { show: false, user: { id: 1, email: 'user@example.com', allowed_groups: [7], group_rates: { 7: 0.5 } } as AdminUser },
    global: { stubs: { BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' }, PlatformIcon: true } }
  })
  await wrapper.setProps({ show: true })
  return wrapper
}

describe('UserAllowedGroupsModal load readiness', () => {
  it('cannot save an empty configuration while groups are loading', async () => {
    let resolve!: (value: typeof response) => void
    mocks.list.mockReturnValueOnce(new Promise(res => { resolve = res }))
    const wrapper = await openDialog()
    const save = wrapper.get('button.btn-primary')
    expect(save.attributes('disabled')).toBeDefined()
    await save.trigger('click')
    expect(mocks.update).not.toHaveBeenCalled()
    resolve(response)
    await flushPromises()
    expect(save.attributes('disabled')).toBeUndefined()
  })

  it('cannot save after loading fails', async () => {
    mocks.list.mockRejectedValueOnce(new Error('Offline'))
    const wrapper = await openDialog()
    await flushPromises()
    const save = wrapper.get('button.btn-primary')
    expect(save.attributes('disabled')).toBeDefined()
    await save.trigger('click')
    expect(mocks.update).not.toHaveBeenCalled()
  })

  it('does not reuse a previous successful load after reopening fails', async () => {
    const wrapper = await openDialog()
    await flushPromises()
    await wrapper.setProps({ show: false })
    mocks.list.mockRejectedValueOnce(new Error('Offline'))
    await wrapper.setProps({ show: true })
    await flushPromises()
    expect(wrapper.get('button.btn-primary').attributes('disabled')).toBeDefined()
    expect(mocks.update).not.toHaveBeenCalled()
  })

  it('preserves existing grants and rates on a successful save', async () => {
    const wrapper = await openDialog()
    await flushPromises()
    await wrapper.get('button.btn-primary').trigger('click')
    await flushPromises()
    expect(mocks.update).toHaveBeenCalledWith(1, { allowed_groups: [7], restrict_public_groups: false, group_rates: { 7: 0.5 } })
    expect(wrapper.emitted('success')).toHaveLength(1)
  })

  it('shows inline error with retry button on load failure and recovers on retry', async () => {
    mocks.list.mockRejectedValueOnce(new Error('Offline'))
    const wrapper = await openDialog()
    await flushPromises()

    expect(mocks.showError).toHaveBeenCalledWith('Offline')
    expect(wrapper.find('[data-testid="load-groups-error"]').exists()).toBe(true)
    expect(wrapper.get('button.btn-primary').attributes('disabled')).toBeDefined()

    mocks.list.mockResolvedValueOnce(response)
    await wrapper.get('[data-testid="retry-load-groups"]').trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-testid="load-groups-error"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('Exclusive')
    expect(wrapper.get('button.btn-primary').attributes('disabled')).toBeUndefined()
  })

  it('clears stale group cards when reopening fails after a previous successful load', async () => {
    const wrapper = await openDialog()
    await flushPromises()
    expect(wrapper.text()).toContain('Exclusive')

    await wrapper.setProps({ show: false })
    mocks.list.mockRejectedValueOnce(new Error('Network timeout'))
    await wrapper.setProps({ show: true })
    await flushPromises()

    expect(wrapper.text()).not.toContain('Exclusive')
    expect(wrapper.find('input[type="checkbox"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="load-groups-error"]').exists()).toBe(true)
    expect(mocks.showError).toHaveBeenCalledWith('Network timeout')
  })

  it('ignores stale in-flight responses when user changes while open', async () => {
    let resolveFirst!: (value: typeof response) => void
    let resolveSecond!: (value: typeof response) => void
    mocks.list
      .mockReturnValueOnce(new Promise((res) => { resolveFirst = res }))
      .mockReturnValueOnce(new Promise((res) => { resolveSecond = res }))

    const wrapper = mount(UserAllowedGroupsModal, {
      props: {
        show: true,
        user: { id: 1, email: 'first@example.com', allowed_groups: [7], group_rates: { 7: 0.5 } } as AdminUser,
      },
      global: {
        stubs: {
          BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' },
          PlatformIcon: true,
        },
      },
    })
    // Initial lazy-mount with show=true should load exactly once
    expect(mocks.list).toHaveBeenCalledTimes(1)

    await wrapper.setProps({
      user: { id: 2, email: 'second@example.com', allowed_groups: [], group_rates: {} } as AdminUser,
    })
    expect(mocks.list).toHaveBeenCalledTimes(2)

    // First (stale) request resolves before second -> must be ignored, save stays disabled
    resolveFirst(response)
    await flushPromises()
    expect(wrapper.get('button.btn-primary').attributes('disabled')).toBeDefined()

    // Second (current) request resolves -> populates state for user 2 and enables save
    resolveSecond(response)
    await flushPromises()
    expect(wrapper.get('button.btn-primary').attributes('disabled')).toBeUndefined()

    await wrapper.get('button.btn-primary').trigger('click')
    await flushPromises()
    expect(mocks.update).toHaveBeenCalledWith(2, {
      allowed_groups: [],
      restrict_public_groups: false,
      group_rates: undefined,
    })
  })

  it('ignores in-flight load failures after close or unmount', async () => {
    let rejectFirst!: (reason?: unknown) => void
    mocks.list.mockReturnValueOnce(new Promise((_, rej) => { rejectFirst = rej }))

    const wrapper = await openDialog()
    await wrapper.setProps({ show: false })
    rejectFirst(new Error('Closed before settle'))
    await flushPromises()
    expect(mocks.showError).not.toHaveBeenCalled()

    let rejectSecond!: (reason?: unknown) => void
    mocks.list.mockReturnValueOnce(new Promise((_, rej) => { rejectSecond = rej }))
    await wrapper.setProps({ show: true })
    wrapper.unmount()
    rejectSecond(new Error('Unmounted before settle'))
    await flushPromises()
    expect(mocks.showError).not.toHaveBeenCalled()
  })

  it('shows error toast when saving fails', async () => {
    mocks.update.mockRejectedValueOnce(new Error('Permission denied'))
    const wrapper = await openDialog()
    await flushPromises()

    await wrapper.get('button.btn-primary').trigger('click')
    await flushPromises()

    expect(mocks.showError).toHaveBeenCalledWith('Permission denied')
    expect(wrapper.emitted('success')).toBeUndefined()
    expect(wrapper.emitted('close')).toBeUndefined()
  })
})
