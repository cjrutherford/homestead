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

const MANIFEST = {
  Name: 'jellyfin',
  Version: '12.2',
  Title: 'Jellyfin',
  Blurb: 'Media server you control.',
  Description: 'Streams media.',
  Category: 'media',
  Services: [{ Name: 'jellyfin', Image: 'jellyfin/jellyfin:12.2', Exposes: 'web' }],
  Requirements: {
    MemoryMB: 2048,
    Storage: [{ Class: 'bulk', MinBytes: 1 }],
    Ports: [8096],
  },
  Exposure: { Package: 'jellyfin', Endpoints: [] },
  BackupPaths: ['config'],
};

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

  function load(): void {
    fixture.detectChanges();
    http.expectOne('/api/v1/catalog').flush(PACKAGES);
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

  it('offers Manage, not Get, for an installed app, and Uninstall in its panel', () => {
    load();
    expect(root().querySelector('a[href="/admin/catalog/gridcraft/install"]')).toBeNull();
    expect(text()).toContain('Installed');
    expect(text()).toContain('Manage GridCraft');
    expect(text()).not.toContain('Uninstall GridCraft');
    openManage('GridCraft', 'gridcraft');
    expect(root().querySelector('#manage-gridcraft')?.textContent).toContain('Uninstall GridCraft');
  });

  function openManage(title: string, name: string): HTMLButtonElement {
    const button = pressable(`Manage ${title}`) as HTMLButtonElement;
    button.click();
    http.expectOne(`/api/v1/catalog/${name}`).flush({ ...MANIFEST, Name: name, Title: title });
    http.expectOne('/api/v1/edge/routes').flush({ routes: [] });
    http.expectOne('/api/v1/names').flush({ resolver: { enabled: false, running: false, listening: [], names: [], router_hint: '' }, apps: [] });
    fixture.detectChanges();
    http.match(`/api/v1/catalog/${name}/public`);
    http.match(`/api/v1/catalog/${name}/move`);
    return button;
  }

  it('opens the Manage panel full width below the grid and closes it again', () => {
    load();
    const button = openManage('GridCraft', 'gridcraft');
    expect(button.getAttribute('aria-expanded')).toBe('true');
    const panel = root().querySelector('#manage-gridcraft')!;
    expect(root().querySelector('.catalog-grid')!.contains(panel)).toBe(false);
    expect(root().querySelectorAll('.catalog-manage').length).toBe(1);
    button.click();
    fixture.detectChanges();
    expect(root().querySelector('#manage-gridcraft')).toBeNull();
    expect(button.getAttribute('aria-expanded')).toBe('false');
    pressable('Manage GridCraft').click();
    http.expectOne('/api/v1/catalog/gridcraft').flush({ ...MANIFEST, Name: 'gridcraft', Title: 'GridCraft' });
    http.expectOne('/api/v1/edge/routes').flush({ routes: [] });
    http.expectOne('/api/v1/names').flush({ resolver: { enabled: false, running: false, listening: [], names: [], router_hint: '' }, apps: [] });
    fixture.detectChanges();
    pressable('Close').click();
    fixture.detectChanges();
    expect(root().querySelector('#manage-gridcraft')).toBeNull();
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

  it('shows declared integrations as works with links (S341)', () => {
    load();
    fixture.componentInstance['select']('jellyfin');
    http.expectOne('/api/v1/catalog/jellyfin').flush({
      ...MANIFEST,
      Works: [
        {
          Kind: 'identity',
          Level: 'L2',
          Target: 'authentik',
          Title: 'Authentik',
          Note: 'Sign in through Authentik.',
        },
      ],
    });
    http.match('/api/v1/edge/routes');
    http.match('/api/v1/names');
    fixture.detectChanges();
    expect(text()).toContain('Works with');
    expect(text()).toContain('Sign in through Authentik.');
  });

  it('applies configuration variables to an installed package', () => {
    load();
    fixture.componentInstance['select']('jellyfin');
    http.expectOne('/api/v1/catalog/jellyfin').flush(MANIFEST);
    http.expectOne('/api/v1/edge/routes').flush({
      routes: [{ Host: 'jellyfin.lan', Target: { Host: MANIFEST.Services[0].Name, Port: 8096 }, Exposure: 'local', TLS: 'internal' }],
    });
    http.expectOne('/api/v1/names').flush({
      resolver: { enabled: false, running: false, listening: [], names: [], router_hint: '' },
      apps: [{ host: 'jellyfin.lan', names: ['jellyfin.lan', 'jellyfin.local'] }],
    });
    fixture.detectChanges();
    expect(text()).toContain('Manage Jellyfin');
    expect(text()).toContain('answers at jellyfin.lan, jellyfin.local.');
    fixture.componentInstance['applyConfig']();
    http.expectOne('/api/v1/catalog/jellyfin/configure').flush({ id: 8 });
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('app-operation-progress a[href="/admin/operations/8"]')).not.toBeNull();
  });

  it('registers and rotates secret-backed variables without showing values', () => {
    load();
    fixture.componentInstance['select']('jellyfin');
    http
      .expectOne('/api/v1/catalog/jellyfin')
      .flush({ ...MANIFEST, Secrets: [{ Name: 'db_password', Immutable: false }] });
    http.expectOne('/api/v1/edge/routes').flush({ routes: [] });
    http.expectOne('/api/v1/names').flush({ resolver: { enabled: false, running: false, listening: [], names: [], router_hint: '' }, apps: [] });
    const listed = {
      name: 'db_password',
      store_name: 'app_jellyfin_db_password',
      present: false,
      immutable: false,
      services: ['db'],
      database_password: true,
      wired: false,
      installed: true,
    };
    http.expectOne('/api/v1/catalog/jellyfin/secrets').flush([listed]);
    fixture.detectChanges();
    expect(text()).toContain('db_password');
    expect(text()).toContain('missing');

    fixture.componentInstance['patchSecretValue']('db_password', 'old-pass');
    fixture.componentInstance['registerSecret']('db_password');
    const register = http.expectOne('/api/v1/catalog/jellyfin/secrets/db_password');
    expect(register.request.body).toEqual({ value: 'old-pass', skip_verify: false, force: false });
    register.flush({ store_name: 'app_jellyfin_db_password' });
    http
      .expectOne('/api/v1/catalog/jellyfin/secrets')
      .flush([{ ...listed, present: true }]);
    fixture.detectChanges();
    expect(text()).toContain('present');
    expect(text()).not.toContain('old-pass');

    // Not wired: adoption is offered and rotation is not.
    expect(text()).toContain('Adopt secrets');
    fixture.componentInstance['adoptSecrets']();
    const adopt = http.expectOne('/api/v1/catalog/jellyfin/configure');
    expect(adopt.request.body).toEqual({ changes: [], adopt_secrets: true });
    adopt.flush({ id: 13 });

    fixture.componentInstance['rotateSecret']('db_password');
    const rotate = http.expectOne('/api/v1/catalog/jellyfin/configure');
    expect(rotate.request.body).toEqual({ changes: [], rotate_secrets: ['db_password'] });
    rotate.flush({ id: 12 });
  });

  it('reveals a credential meant for the owner after a confirmation (S312)', () => {
    load();
    fixture.componentInstance['select']('jellyfin');
    http
      .expectOne('/api/v1/catalog/jellyfin')
      .flush({ ...MANIFEST, Secrets: [{ Name: 'admin_password', Immutable: true }] });
    http.expectOne('/api/v1/edge/routes').flush({ routes: [] });
    http.expectOne('/api/v1/names').flush({ resolver: { enabled: false, running: false, listening: [], names: [], router_hint: '' }, apps: [] });
    http.expectOne('/api/v1/catalog/jellyfin/secrets').flush([
      {
        name: 'admin_password',
        store_name: 'app_jellyfin_admin_password',
        present: true,
        immutable: true,
        services: ['jellyfin'],
        database_password: false,
        wired: true,
        installed: true,
        reveal: true,
        note: 'Password for the administrator account "admin".',
      },
    ]);
    fixture.detectChanges();
    expect(text()).toContain('Password for the administrator account');
    const reveal = Array.from(fixture.nativeElement.querySelectorAll('button') as NodeListOf<HTMLButtonElement>).find(
      (b) => b.textContent?.trim() === 'Reveal',
    );
    expect(reveal).toBeDefined();
    reveal!.click();
    fixture.detectChanges();
    expect(text()).toContain('Show this password?');
    http.expectNone('/api/v1/catalog/jellyfin/secrets/admin_password/reveal');
    fixture.componentInstance['confirmReveal']();
    const req = http.expectOne('/api/v1/catalog/jellyfin/secrets/admin_password/reveal');
    expect(req.request.body).toEqual({ confirm: true });
    req.flush({ name: 'admin_password', value: 'shown-once-pw', note: '' });
    fixture.detectChanges();
    expect(text()).toContain('shown-once-pw');
    expect(text()).not.toContain('Show this password?');
    fixture.componentInstance['hideRevealed']();
    fixture.detectChanges();
    expect(text()).not.toContain('shown-once-pw');
  });
});
