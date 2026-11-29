import { PackageSummary } from '../core/api.service';

/** One chip on the catalog page: manifest categories that read as the same shelf share it. */
export interface CategoryGroup {
  id: string;
  label: string;
}

/**
 * The display map (S525): manifest `category` values are short machine words
 * and several mean the same shelf to an owner. Chips follow this order; a
 * category the map does not know gets its own chip, capitalised.
 */
const GROUPS: readonly (CategoryGroup & { categories: readonly string[] })[] = [
  { id: 'craft', label: 'Craft office', categories: ['craft'] },
  { id: 'media', label: 'Media', categories: ['media', 'music', 'audio'] },
  { id: 'reading', label: 'Notes & reading', categories: ['notes', 'bookmarks', 'feeds', 'books'] },
  { id: 'productivity', label: 'Productivity', categories: ['productivity'] },
  { id: 'documents', label: 'Documents', categories: ['documents'] },
  { id: 'files', label: 'Files', categories: ['files'] },
  { id: 'finance', label: 'Finance', categories: ['finance'] },
  { id: 'home', label: 'Home', categories: ['recipes'] },
  { id: 'games', label: 'Games', categories: ['games'] },
  { id: 'passwords', label: 'Passwords', categories: ['passwords'] },
  { id: 'development', label: 'Development', categories: ['development'] },
  { id: 'system', label: 'System', categories: ['identity', 'monitoring'] },
];

/** The chip a manifest category belongs to. */
export function categoryGroup(category: string): CategoryGroup {
  const known = GROUPS.find((group) => group.categories.includes(category));
  if (known) {
    return { id: known.id, label: known.label };
  }
  const label = category ? category.charAt(0).toUpperCase() + category.slice(1) : 'Other';
  return { id: category || 'other', label };
}

/** The chips to show: only groups that hold at least one app, in display order. */
export function categoryChips(packages: readonly Pick<PackageSummary, 'category'>[]): CategoryGroup[] {
  const present = new Map<string, CategoryGroup>();
  for (const pkg of packages) {
    const group = categoryGroup(pkg.category);
    present.set(group.id, group);
  }
  const known = GROUPS.filter((group) => present.has(group.id)).map(({ id, label }) => ({ id, label }));
  const extra = [...present.values()]
    .filter((group) => !GROUPS.some((g) => g.id === group.id))
    .sort((a, b) => a.label.localeCompare(b.label));
  return [...known, ...extra];
}
