// since says in words how long ago something last moved, for lists: "just
// now", "12 min", "3 h", "yesterday", "4 days", "2 weeks". No "ago": the
// column it stands in is the age.
export function since(iso: string | undefined, now = Date.now()): string {
  if (!iso) return ""
  const t = Date.parse(iso)
  if (Number.isNaN(t)) return ""
  const s = Math.max(0, (now - t) / 1000)
  if (s < 60) return "just now"
  if (s < 3600) return `${Math.floor(s / 60)} min`
  if (s < 86400) return `${Math.floor(s / 3600)} h`
  const days = Math.floor(s / 86400)
  if (days === 1) return "yesterday"
  if (days < 7) return `${days} days`
  const weeks = Math.floor(days / 7)
  if (days < 12) return "1 week"
  if (days < 14) return `${days} days`
  return `${weeks} weeks`
}
