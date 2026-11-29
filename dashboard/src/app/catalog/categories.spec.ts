import { describe, expect, it } from 'vitest';
import { categoryChips, categoryGroup } from './categories';

describe('catalog categories (S525)', () => {
  it('folds machine categories into the shelf an owner expects', () => {
    expect(categoryGroup('craft').label).toBe('Craft office');
    expect(categoryGroup('identity').label).toBe('System');
    expect(categoryGroup('monitoring').label).toBe('System');
    expect(categoryGroup('recipes').label).toBe('Home');
    expect(categoryGroup('music').id).toBe('media');
    expect(categoryGroup('audio').id).toBe('media');
    expect(categoryGroup('bookmarks').id).toBe('reading');
  });

  it('capitalises a category it does not know', () => {
    expect(categoryGroup('gardening')).toEqual({ id: 'gardening', label: 'Gardening' });
  });

  it('shows only groups with an app, in display order, one chip per group', () => {
    const chips = categoryChips([
      { category: 'identity' },
      { category: 'monitoring' },
      { category: 'craft' },
      { category: 'music' },
      { category: 'media' },
      { category: 'zebra' },
    ]);
    expect(chips.map((chip) => chip.label)).toEqual(['Craft office', 'Media', 'System', 'Zebra']);
  });
});
