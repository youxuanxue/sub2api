import { computed } from 'vue'
import { getActiveFacadeVariant } from '@/utils/theme.tk'
import { resolveFacadeSkinId } from '@/features/home/marketProfile.tk'

export type VcSkinId = '02' | '03' | '04'

export function getActiveVcSkinId(): VcSkinId | null {
  if (getActiveFacadeVariant() !== 'c') return null
  const host = typeof window !== 'undefined' ? window.location.hostname : ''
  const id = resolveFacadeSkinId(host)
  return id === '02' || id === '03' || id === '04' ? id : '04'
}

export function useVcSkinId() {
  return computed<VcSkinId | null>(() => getActiveVcSkinId())
}
