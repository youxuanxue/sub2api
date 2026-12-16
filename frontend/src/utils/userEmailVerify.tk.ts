const PLACEHOLDER_DOMAINS = new Set([
  'tk.com',
  '2fa.vc',
  'example.com',
  'example.org',
  'example.net',
  'localhost',
  'invalid',
  'test',
  'local',
])

const PLACEHOLDER_SUFFIXES = ['.invalid', '.local', '.localhost', '.test', '.example']

/**
 * Returns true if the given email is empty, malformed, or belongs to an internal/synthetic
 * placeholder domain (such as @tk.com) that cannot receive real external verification mail.
 */
export function isPlaceholderOrInternalEmail(raw?: string | null): boolean {
  const normalized = (raw ?? '').trim().toLowerCase()
  if (!normalized) return true
  const at = normalized.lastIndexOf('@')
  if (at <= 0 || at === normalized.length - 1) return true
  const domain = normalized.slice(at + 1).replace(/\.$/, '')
  if (!domain || !domain.includes('.')) return true
  if (PLACEHOLDER_DOMAINS.has(domain)) return true
  return PLACEHOLDER_SUFFIXES.some((suffix) => domain.endsWith(suffix))
}
