import { describe, expect, it, beforeEach, afterEach } from 'vitest';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { provideHttpClient } from '@angular/common/http';
import {
  provideHttpClientTesting,
  HttpTestingController,
} from '@angular/common/http/testing';
import { Catalog } from './catalog';
import { InstallDrafts } from './install-drafts';

const PACKAGES = [
  {
    name: 'jellyfin',
    version: '12.2',
    title: 'Jellyfin',
    blurb: 'Media server you control.',
    category: 'media',
    icon: 'mdi:plex',
  },
  {
    name: 'gridcraft',
    version: '0.7.0',
    title: 'GridCraft',
    blurb: 'Spreadsheet that runs in your browser.',
    category: 'productivity',
    icon: 'x',
    installed: true,
  },
];

describe('Catalog', () => {
  let fixture: ComponentFixture<Catalog>;
  let http: HttpTestingController;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [Catalog],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    }).compileComponents();
    fixture = TestBed.createComponent(Catalog);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    // The app page's Public address panel (S290) reads its own status; app-public.spec covers it.
    http.match((r) => /^\/api\/v1\/catalog\/[^/]+\/(public|move)$/.test(r.url));
    http.match((r) => /^\/api\/v1\/apps\/[^/]+\/read-links$/.test(r.url));
    // Bundle grading (S344) is advisory; bundles.spec-style tests flush it explicitly.
    http.match('/api/v1/catalog/bundles');
    http.verify();
  });

  function text(): string {
    return (fixture.nativeElement as HTMLElement).textContent!.replace(/\s+/g, ' ');
  }

  function load(packages: unknown[] = PACKAGES): void {
    fixture.detectChanges();
    http.expectOne('/api/v1/catalog').flush(packages);
    fixture.detectChanges();
  }

  const BUNDLE = {
    Bundle: 'starter',
    Title: 'Starter',
    Blurb: 'Files, media and passwords on a modest appliance.',
    Members: [
      { Name: 'jellyfin', Available: true, MemoryMB: 2048 },
      { Name: 'gridcraft', Available: true, MemoryMB: 256 },
      { Name: 'vaultwarden', Available: false, MemoryMB: 0 },
    ],
    Missing: ['vaultwarden'],
    Complete: false,
    TotalMemory: 2048,
    HostMemory: 16384,
    Storage: [{ Class: 'application', Needed: 2147483648, Free: 5, Known: true, OK: true }],
    Passed: true,
    Detail: 'bundle fits',
  };

  function loadWithBundle(bundle: unknown = BUNDLE): void {
    fixture.detectChanges();
    http.expectOne('/api/v1/catalog').flush(PACKAGES);
    http.expectOne('/api/v1/catalog/bundles').flush([bundle]);
    fixture.detectChanges();
  }

  const root = () => fixture.nativeElement as HTMLElement;
  const titles = () => Array.from(root().querySelectorAll('.catalog-card h3')).map((h) => h.textContent!.trim());
  const pressable = (label: string) =>
    Array.from(root().querySelectorAll('button')).find((b) => b.textContent!.replace(/\s+/g, ' ').trim() === label)!;

  function search(value: string): void {
    const input = root().querySelector('#catalog-search') as HTMLInputElement;
    input.value = value;
    input.dispatchEvent(new Event('input'));
    fixture.detectChanges();
  }

  it('shows each bundle as a compact collection card, not a wall of text (S525)', () => {
    loadWithBundle();
    const card = root().querySelector('.catalog-collection')!;
    expect(card.textContent).toContain('Starter');
    expect(card.textContent).toContain('2 apps · fits this appliance · 2.0 GiB');
    expect(card.getAttribute('title')).toBe('bundle fits');
    expect(text()).not.toContain('Not in the catalog yet');
    expect(text()).not.toContain('bytes needed');
  });

  it('tolerates a bundle with empty lists', () => {
    loadWithBundle({ ...BUNDLE, Members: [], Missing: null, Storage: null });
    expect(root().querySelector('.catalog-collection')!.textContent).toContain('0 apps');
  });

  it('filters the grid to a collection and clears it (S525)', () => {
    loadWithBundle({ ...BUNDLE, Members: [{ Name: 'gridcraft', Available: true, MemoryMB: 1 }] });
    expect(titles()).toEqual(['Jellyfin', 'GridCraft']);
    (root().querySelector('.catalog-collection') as HTMLButtonElement).click();
    fixture.detectChanges();
    expect(titles()).toEqual(['GridCraft']);
    expect(text()).toContain('Showing the Starter collection.');
    pressable('Clear collection').click();
    fixture.detectChanges();
    expect(titles()).toEqual(['Jellyfin', 'GridCraft']);
  });

  it('lists curated packages as cards without the old intro paragraph', () => {
    load();
    expect(text()).not.toContain('Browse the curated apps');
    expect(titles()).toEqual(['Jellyfin', 'GridCraft']);
    expect(text()).toContain('Media server you control.');
    expect(root().querySelector('input#catalog-search')?.getAttribute('placeholder')).toBe('Search 2 apps');
    expect(root().querySelectorAll('.catalog-card button button, .catalog-card a button').length).toBe(0);
  });

  it('searches titles and blurbs, ignoring case', () => {
    load();
    search('SPREADSHEET');
    expect(titles()).toEqual(['GridCraft']);
    search('jelly');
    expect(titles()).toEqual(['Jellyfin']);
    search('nothing like this');
    expect(titles()).toEqual([]);
    expect(text()).toContain('No apps match.');
    expect(root().querySelector('[role="status"]')?.textContent).toContain('0 apps shown');
  });

  it('filters by category chip, with display labels and only groups that hold an app', () => {
    load();
    const chips = Array.from(root().querySelectorAll('.catalog-chip')).map((c) => c.textContent!.trim());
    expect(chips).toEqual(['All', 'Media', 'Productivity']);
    pressable('Media').click();
    fixture.detectChanges();
    expect(titles()).toEqual(['Jellyfin']);
    expect(pressable('Media').getAttribute('aria-pressed')).toBe('true');
    (root().querySelector('.catalog-chip') as HTMLButtonElement).click();
    fixture.detectChanges();
    expect(titles().length).toBe(2);
  });

  it('filters to installed apps and counts them', () => {
    load();
    expect(text()).toContain('Installed · 1');
    pressable('Installed · 1').click();
    fixture.detectChanges();
    expect(titles()).toEqual(['GridCraft']);
    expect(pressable('Installed · 1').getAttribute('aria-pressed')).toBe('true');
  });

  it('shows Updates only when a recorded update exists, filters to it and marks the card (S529)', () => {
    load([{ ...PACKAGES[1], update: { version: '0.8.0', checked_at: '2026-11-29T10:00:00Z' } }, PACKAGES[0]]);
    expect(text()).toContain('Updates · 1');
    expect(root().querySelector('.catalog-card .badge-warn')?.textContent).toBe('Update ready');
    pressable('Updates · 1').click();
    fixture.detectChanges();
    expect(titles()).toEqual(['GridCraft']);
    expect(pressable('Updates · 1').getAttribute('aria-pressed')).toBe('true');
  });

  it('shows no Updates segment when no check recorded an update (S529)', () => {
    load();
    expect(text()).not.toContain('Updates ·');
    expect(root().querySelector('.catalog-card .badge-warn')).toBeNull();
  });

  it('hides the collections shelf once a filter or search is active', () => {
    loadWithBundle();
    expect(root().querySelector('.catalog-shelf')).not.toBeNull();
    search('grid');
    expect(root().querySelector('.catalog-shelf')).toBeNull();
  });

  it('starts the install wizard with Get, with no inline install form', () => {
    load();
    const link = root().querySelector('a[href="/admin/catalog/jellyfin/install"]');
    expect(link?.textContent?.replace(/\s+/g, ' ').trim()).toBe('Get Jellyfin');
    expect(root().querySelector('input[name="domain"]')).toBeNull();
    expect(text()).not.toContain('Review plan');
  });

  it('offers Manage, not Get, for an installed app, as a link to its page (S526)', () => {
    load();
    expect(root().querySelector('a[href="/admin/catalog/gridcraft/install"]')).toBeNull();
    expect(text()).toContain('Installed');
    const manage = root().querySelector('a[href="/admin/catalog/gridcraft"].button');
    expect(manage?.textContent?.replace(/\s+/g, ' ').trim()).toBe('Manage GridCraft');
    expect(text()).not.toContain('Uninstall GridCraft');
    expect(root().querySelector('.catalog-manage')).toBeNull();
  });

  it('links every card title to the app page, with no nested controls', () => {
    load();
    const link = root().querySelector('.catalog-card h3 a');
    expect(link?.getAttribute('href')).toBe('/admin/catalog/jellyfin');
    expect(root().querySelector('.catalog-card h3 a')?.textContent).toBe('Jellyfin');
    expect(root().querySelectorAll('.catalog-card a a, .catalog-card a button, .catalog-card button button').length).toBe(0);
  });

  it('marks an app whose setup stopped and shows the setup in its card (S324)', () => {
    fixture.detectChanges();
    http.expectOne('/api/v1/catalog').flush([PACKAGES[0], { ...PACKAGES[1], setup: 'stopped' }]);
    fixture.detectChanges();
    expect(text()).toContain('Setup stopped');
    http.expectOne('/api/v1/catalog/gridcraft/setup').flush({
      app: 'gridcraft',
      status: 'stopped',
      reason: 'Stopped at the public address: the plan changed after it was approved',
      steps: [
        { name: 'address', state: 'done', digest: 'a' },
        { name: 'publish', state: 'changed', digest: 'p' },
      ],
    });
    fixture.detectChanges();
    expect(text()).toContain("GridCraft's setup stopped");
    expect(text()).toContain('Public address Plan changed');
    const review = Array.from((fixture.nativeElement as HTMLElement).querySelectorAll('button')).find((b) => b.textContent!.trim() === 'Review');
    expect(review).toBeDefined();
  });

  it('points an install that is still being set up back to its wizard', () => {
    TestBed.inject(InstallDrafts).save('gridcraft', { installOperation: 7 } as never);
    load();
    const link = (fixture.nativeElement as HTMLElement).querySelector('a[href="/admin/catalog/gridcraft/install"]');
    expect(link?.textContent?.replace(/\s+/g, ' ').trim()).toBe('Continue setting up GridCraft');
    expect(text()).toContain('Setting up');
    expect(root().querySelector('.badge-ok')).toBeNull();
  });

  it('invites a first step when the catalog is empty', () => {
    fixture.detectChanges();
    http.expectOne('/api/v1/catalog').flush([]);
    fixture.detectChanges();
    expect(text()).toContain('The catalog is empty.');
  });

  it('says how to fix an unreachable appliance', () => {
    fixture.detectChanges();
    http.expectOne('/api/v1/catalog').error(new ProgressEvent('error'), { status: 0 });
    fixture.detectChanges();
    expect(text()).toContain('Cannot reach the appliance. Check that homestead-server is running');
  });

  it('warns on an installed app whose sign-in is open and links the re-plan (S552)', () => {
    load([
      { ...PACKAGES[1], name: 'immich', title: 'Immich', sign_in_open: true },
      { ...PACKAGES[1], name: 'gitea', title: 'Gitea' },
    ]);
    const warnings = (fixture.nativeElement as HTMLElement).querySelectorAll('[data-sign-in-open]');
    expect(warnings.length).toBe(1);
    expect(warnings[0].textContent).toContain('open to everyone with an Authentik account');
    const link = warnings[0].querySelector('a')!;
    expect(link.textContent).toContain('Re-plan sign-in');
    expect(link.getAttribute('href')).toBe('/admin/catalog/immich?replan=sign-in');
  });
});
