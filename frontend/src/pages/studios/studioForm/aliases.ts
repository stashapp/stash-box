type StudioEditAliasChanges = {
  added_aliases?: string[] | null;
  removed_aliases?: string[] | null;
};

/**
 * Rebuilds the aliases a studio edit would apply from the current target and
 * the edit's pending changes. This mirrors GetMergedStudioAliasesForEdit in
 * the backend: (target aliases - removed aliases) + added aliases, without
 * duplicates. Target order is kept and added aliases are appended in order.
 */
export const mergeStudioEditAliases = (
  targetAliases: string[] | null | undefined,
  { added_aliases, removed_aliases }: StudioEditAliasChanges,
): string[] => {
  const removed = new Set(removed_aliases ?? []);
  const seen = new Set<string>();
  const aliases: string[] = [];

  for (const alias of targetAliases ?? []) {
    if (removed.has(alias) || seen.has(alias)) continue;
    seen.add(alias);
    aliases.push(alias);
  }

  for (const alias of added_aliases ?? []) {
    if (seen.has(alias)) continue;
    seen.add(alias);
    aliases.push(alias);
  }

  return aliases;
};
