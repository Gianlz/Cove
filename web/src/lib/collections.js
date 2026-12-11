// Immutable list helpers for id-keyed collections.

export function mergeMessages(existing, incoming) {
  const byID = new Map(existing.map((msg) => [msg.id, msg]));
  for (const msg of incoming) byID.set(msg.id, msg);
  return [...byID.values()].sort((a, b) => a.id.localeCompare(b.id));
}

export function upsert(items, item) {
  if (!items.some((entry) => entry.id === item.id)) return [...items, item];
  return items.map((entry) => (entry.id === item.id ? { ...entry, ...item } : entry));
}
