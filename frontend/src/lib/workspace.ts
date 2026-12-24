export function ticketQuery(scope: string, category: string, status: string, search: string) {
  const query = new URLSearchParams({ scope });
  if (category) query.set("category", category);
  if (status) query.set("status", status);
  if (search.trim()) query.set("q", search.trim());
  return query.toString();
}

export function matchesSearch(search: string, ...values: (string | undefined)[]) {
  return values.some(value => value?.toLowerCase().includes(search.trim().toLowerCase()));
}

export function groupPermissions<T extends { code: string; resource_type?: string; resource_domain?: string; group?: string; group_label?: string }>(entries: T[]) {
  const groups = new Map<string, T[]>();
  for (const entry of entries) {
    const name = [entry.resource_domain || entry.group_label || entry.group,
      entry.resource_type || entry.code.split(":")[0]].filter(Boolean).join(" / ");
    const rows = groups.get(name) || [];
    rows.push(entry);
    groups.set(name, rows);
  }
  return groups;
}
