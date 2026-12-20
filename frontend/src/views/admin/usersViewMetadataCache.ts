import type { AdminGroup, UserAttributeDefinition } from '@/types'

export const USERS_VIEW_METADATA_CACHE_TTL_MS = 60_000

interface MetadataCacheEntry<T> {
  data: T
  fetchedAt: number
}

let cachedAttributeDefinitions: MetadataCacheEntry<UserAttributeDefinition[]> | null = null
let cachedAllGroups: MetadataCacheEntry<AdminGroup[]> | null = null
let cachedAllGroupsForApiKeyFilter: MetadataCacheEntry<AdminGroup[]> | null = null

const isFresh = <T>(entry: MetadataCacheEntry<T> | null): entry is MetadataCacheEntry<T> => {
  if (!entry) return false
  const age = Date.now() - entry.fetchedAt
  return age >= 0 && age < USERS_VIEW_METADATA_CACHE_TTL_MS
}

export function getCachedAttributeDefinitions(): UserAttributeDefinition[] | null {
  return isFresh(cachedAttributeDefinitions) ? cachedAttributeDefinitions.data : null
}

export function setCachedAttributeDefinitions(data: UserAttributeDefinition[]): void {
  cachedAttributeDefinitions = { data, fetchedAt: Date.now() }
}

export function getCachedAllGroups(): AdminGroup[] | null {
  return isFresh(cachedAllGroups) ? cachedAllGroups.data : null
}

export function setCachedAllGroups(data: AdminGroup[]): void {
  cachedAllGroups = { data, fetchedAt: Date.now() }
}

export function getCachedAllGroupsForApiKeyFilter(): AdminGroup[] | null {
  return isFresh(cachedAllGroupsForApiKeyFilter) ? cachedAllGroupsForApiKeyFilter.data : null
}

export function setCachedAllGroupsForApiKeyFilter(data: AdminGroup[]): void {
  cachedAllGroupsForApiKeyFilter = { data, fetchedAt: Date.now() }
}

export function invalidateUsersViewGroupsCache(): void {
  cachedAllGroups = null
  cachedAllGroupsForApiKeyFilter = null
}

export function resetUsersViewMetadataCache(): void {
  cachedAttributeDefinitions = null
  cachedAllGroups = null
  cachedAllGroupsForApiKeyFilter = null
}
