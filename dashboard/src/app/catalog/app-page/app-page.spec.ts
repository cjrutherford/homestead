import { describe, expect, it, beforeEach, afterEach } from 'vitest';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { of } from 'rxjs';
import { AppPage, splitDescription } from './app-page';
import { InstallDrafts } from '../install-drafts';

const PACKAGES = [
  { name: 'jellyfin', version: '12.2', title: 'Jellyfin', blurb: 'Media server you control.', category: 'media', icon: 'mdi:plex' },
  { name: 'gridcraft', version: '0.7.0', title: 'GridCraft', blurb: 'Spreadsheet.', category: 'craft', icon: 'x', installed: true },
];

const MANIFEST = {
  Name: 'jellyfin',
  Version: '12.2',
  Title: 'Jellyfin',
  Blurb: 'Media server you control.',
  Description: 'Streams media. Libraries live on bulk storage.',
  Category: 'media',
  Services: [{ Name: 'jellyfin', Image: 'jellyfin/jellyfin:12.2', Exposes: 'web' }],
  Requirements: { MemoryMB: 2048, Storage: [{ Class: 'bulk', MinBytes: 1073741824 }], Ports: [8096] },
  Exposure: { Package: 'jellyfin', Endpoints: [{ Endpoint: 'web', Recommended: 'local', AllowWider: true, Warnings: [] }] },
  BackupPaths: ['config'],
};

const NO_NAMES = { resolver: { enabled: false, running: false, listening: [], names: [], router_hint: '' }, apps: [] };

describe('AppPage', () => {
  let fixture: ComponentFixture<AppPage>;
  let http: HttpTestingController;

  function setup(name: string): void {
    TestBed.configureTestingModule({
      imports: [AppPage],
      providers: [
        provideRouter([]),
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: ActivatedRoute, useValue: { paramMap: of(convertToParamMap({ name })) } },
      ],
    });
    fixture = TestBed.createComponent(AppPage);
    http = TestBed.inject(HttpTestingController);
  }

  afterEach(() => {
    http.match((r) => /^\/api\/v1\/catalog\/[^/]+\/(public|move|setup)$/.test(r.url));
    http.match((r) => /^\/api\/v1\/apps\/[^/]+\/read-links$/.test(r.url));
    http.verify();
  });

  const root = () => fixture.nativeElement as HTMLElement;
  const text = () => root().textContent!.replace(/\s+/g, ' ');
  const tab = (id: string) => root().querySelector(`#tab-${id}`) as HTMLButtonElement;

  /** Loads the page; an installed one reads names (and secrets when declared). */
  function load(name: string, manifest: object, installed: boolean, opts: { names?: unknown; routes?: unknown[]; secrets?: unknown[]; update?: { version?: string; checked_at: string } } = {}): void {
    setup(name);
    fixture.detectChanges();
    http.expectOne(`/api/v1/catalog/${name}`).flush(manifest);
    http.expectOne('/api/v1/catalog').flush(PACKAGES.map((p) => (p.name === name ? { ...p, installed, update: opts.update } : p)).concat(PACKAGES.filter((p) => p.name !== name)));
    if (installed) {
      http.expectOne('/api/v1/edge/routes').flush({ routes: opts.routes ?? [] });
      http.expectOne('/api/v1/names').flush(opts.names ?? NO_NAMES);
      if (opts.secrets) {
        http.expectOne(`/api/v1/catalog/${name}/secrets`).flush(opts.secrets);
      }
    }
    fixture.detectChanges();
  }

  const factsText = () =>
    Array.from(root().querySelectorAll('.app-facts div')).map((d) => `${d.querySelector('dt')!.textContent} ${d.querySelector('dd')!.textContent}`).join('|');

  describe('hero', () => {
    it('offers Get for an app that is not installed, with facts, description and no tabs', () => {
      load('jellyfin', MANIFEST, false);
      expect(root().querySelector('h1')?.textContent).toBe('Jellyfin');
      expect(text()).toContain('Media');
      const get = root().querySelector('a[href="/admin/catalog/jellyfin/install"]');
      expect(get?.textContent?.replace(/\s+/g, ' ').trim()).toBe('Get Jellyfin');
      expect(root().querySelector('[role="tablist"]')).toBeNull();
      expect(text()).toContain('Streams media.');
      expect(text()).toContain('What gets installed');
      expect(root().querySelector('a[href="/admin/catalog"]')?.textContent).toContain('Catalog');
    });

    it('shows only facts the manifest states', () => {
      load('jellyfin', MANIFEST, false);
      const facts = Array.from(root().querySelectorAll('.app-facts div')).map((d) => `${d.querySelector('dt')!.textContent} ${d.querySelector('dd')!.textContent}`);
      expect(facts).toEqual(['Version 12.2', 'Needs 2 GB memory · 1.0 GiB storage', 'Sign-in The app’s own', 'Access Your network']);
    });

    it('shows Authentik when the manifest has an OIDC adapter, and leaves a bare class out', () => {
      load('jellyfin', { ...MANIFEST, SSO: { Class: 'recommended', oidc: { adapter: 'x', service: 'jellyfin' } } }, false);
      expect(factsText()).toContain('Sign-in Authentik');
    });

    it('offers Open and Uninstall for an installed app with a local name', () => {
      load('jellyfin', MANIFEST, true, {
        routes: [{ Host: 'jellyfin.lan', Target: { Host: 'jellyfin', Port: 8096 }, Exposure: 'local', TLS: 'internal' }],
        names: { ...NO_NAMES, apps: [{ host: 'jellyfin.lan', names: ['jellyfin.lan', 'jellyfin.local'] }] },
      });
      const open = root().querySelector('a.button.primary[target="_blank"]') as HTMLAnchorElement;
      expect(open.getAttribute('href')).toBe('https://jellyfin.local');
      expect(open.textContent).toContain('Open');
      expect(text()).toContain('Uninstall Jellyfin');
      expect(root().querySelector('a[href="/admin/catalog/jellyfin/install"]')).toBeNull();
      expect(factsText()).toContain('Reach it at jellyfin.local');
    });

    it('omits Open when the app has no local address', () => {
      load('jellyfin', MANIFEST, true);
      expect(root().querySelector('a[target="_blank"]')).toBeNull();
      expect(text()).toContain('Uninstall Jellyfin');
    });

    it('offers Continue for an install still being set up', () => {
      TestBed.resetTestingModule();
      setup('jellyfin');
      TestBed.inject(InstallDrafts).save('jellyfin', { installOperation: 7 } as never);
      fixture.detectChanges();
      http.expectOne('/api/v1/catalog/jellyfin').flush(MANIFEST);
      http.expectOne('/api/v1/catalog').flush(PACKAGES);
      fixture.detectChanges();
      const link = root().querySelector('a[href="/admin/catalog/jellyfin/install"]');
      expect(link?.textContent?.replace(/\s+/g, ' ').trim()).toBe('Continue setting up Jellyfin');
      expect(text()).toContain('Setting up');
    });

    it('says when the app is not in the catalog', () => {
      setup('nope');
      fixture.detectChanges();
      http.expectOne('/api/v1/catalog/nope').flush('missing', { status: 404, statusText: 'Not Found' });
      http.match('/api/v1/catalog');
      fixture.detectChanges();
      expect(text()).toContain('This app is not in the catalog.');
    });
  });

  describe('description', () => {
    it('keeps the first sentences and puts the rest behind More', () => {
      const long = 'First sentence is here. ' + 'Another fairly long sentence goes on for a while to push well past the limit of the lead, with many words in it so it is long, and it keeps going with more and more words until it is past two hundred characters. '.repeat(2);
      const split = splitDescription(long);
      expect(split.lead).toBe('First sentence is here.');
      expect(split.more.startsWith('Another')).toBe(true);
      expect(splitDescription('Short one.')).toEqual({ lead: 'Short one.', more: '' });
      expect(splitDescription('A.\n\nB.')).toEqual({ lead: 'A.', more: 'B.' });
    });

    it('shows an Update ready fact, pill and link to Updates only for an installed app with a recorded update (S529)', () => {
      load('jellyfin', MANIFEST, true, { update: { version: '12.3', checked_at: '2026-11-29T10:00:00Z' } });
      expect(factsText()).toContain('Update Update ready (12.3)');
      expect(root().querySelector('.app-hero-tags .badge-warn')?.textContent).toBe('Update ready');
      expect(root().querySelector('.app-update-note a[href="/admin/updates"]')).not.toBeNull();
    });

    it('shows no update notice when no check recorded one (S529)', () => {
      load('jellyfin', MANIFEST, true);
      expect(factsText()).not.toContain('Update');
      expect(root().querySelector('.app-update-note')).toBeNull();
    });

    it('ignores a stale update on an app that is not installed (S529)', () => {
      load('jellyfin', MANIFEST, false, { update: { checked_at: 'x' } });
      expect(root().querySelector('.app-update-note')).toBeNull();
    });

    it('shows a More disclosure only when there is more', () => {
      load('jellyfin', { ...MANIFEST, Description: 'Short.\n\nLonger detail.' }, false);
      expect(root().querySelector('details.app-more summary')?.textContent).toBe('More');
      expect(text()).toContain('Longer detail.');
    });
  });

  describe('tabs', () => {
    it('is an ARIA tablist with the overview selected', () => {
      load('jellyfin', MANIFEST, true);
      const tabs = Array.from(root().querySelectorAll('[role="tablist"] [role="tab"]'));
      expect(tabs.map((t) => t.textContent!.trim())).toEqual(['Overview', 'Access', 'Settings', 'Secrets', 'Advanced']);
      expect(tab('overview').getAttribute('aria-selected')).toBe('true');
      expect(tab('access').getAttribute('aria-selected')).toBe('false');
      expect(tab('access').getAttribute('tabindex')).toBe('-1');
      const panel = root().querySelector('[role="tabpanel"]')!;
      expect(panel.getAttribute('aria-labelledby')).toBe('tab-overview');
      expect(root().querySelectorAll('[role="tabpanel"]').length).toBe(1);
    });

    it('moves with the arrow keys, Home and End, wrapping around', () => {
      load('jellyfin', MANIFEST, true);
      const press = (key: string) => {
        root().querySelector('[role="tablist"]')!.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true }));
        fixture.detectChanges();
      };
      press('ArrowRight');
      expect(tab('access').getAttribute('aria-selected')).toBe('true');
      press('End');
      expect(tab('advanced').getAttribute('aria-selected')).toBe('true');
      press('ArrowRight');
      expect(tab('overview').getAttribute('aria-selected')).toBe('true');
      press('ArrowLeft');
      expect(tab('advanced').getAttribute('aria-selected')).toBe('true');
      press('Home');
      expect(tab('overview').getAttribute('aria-selected')).toBe('true');
      expect(root().querySelector('[role="tabpanel"]')!.id).toBe('panel-overview');
    });

    it('puts the former manage sections on the right tabs', () => {
      load('jellyfin', MANIFEST, true);
      tab('access').click();
      fixture.detectChanges();
      http.match('/api/v1/catalog/jellyfin/public');
      expect(text()).toContain('Public address');
      tab('settings').click();
      fixture.detectChanges();
      expect(root().querySelector('app-app-move')).not.toBeNull();
      tab('advanced').click();
      fixture.detectChanges();
      expect(text()).toContain('Apply configuration');
      expect(text()).toContain('Settings to remove');
    });

    it('shows works with links on the overview and the local names', () => {
      load(
        'jellyfin',
        { ...MANIFEST, Works: [{ Kind: 'identity', Level: 'L2', Target: 'authentik', Title: 'Authentik', Note: 'Sign in through Authentik.' }] },
        true,
        {
          routes: [{ Host: 'jellyfin.lan', Target: { Host: 'jellyfin', Port: 8096 }, Exposure: 'local', TLS: 'internal' }],
          names: { ...NO_NAMES, apps: [{ host: 'jellyfin.lan', names: ['jellyfin.lan', 'jellyfin.local'] }] },
        },
      );
      expect(text()).toContain('Works with');
      expect(root().querySelector('a[href="/admin/catalog/authentik"]')?.textContent).toContain('Authentik');
      expect(text()).toContain('answers at jellyfin.lan, jellyfin.local.');
    });

    it('applies configuration variables', () => {
      load('jellyfin', MANIFEST, true);
      tab('advanced').click();
      fixture.detectChanges();
      fixture.componentInstance['applyConfig']();
      http.expectOne('/api/v1/catalog/jellyfin/configure').flush({ id: 8 });
      fixture.detectChanges();
      expect(root().querySelector('app-operation-progress a[href="/admin/operations/8"]')).not.toBeNull();
    });
  });

  describe('secrets', () => {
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

    it('registers, adopts and rotates without showing values', () => {
      load('jellyfin', { ...MANIFEST, Secrets: [{ Name: 'db_password', Immutable: false }] }, true, { secrets: [listed] });
      tab('secrets').click();
      fixture.detectChanges();
      expect(text()).toContain('db_password');
      expect(text()).toContain('missing');
      const page = fixture.componentInstance;
      page['patchSecretValue']('db_password', 'old-pass');
      page['registerSecret']('db_password');
      const register = http.expectOne('/api/v1/catalog/jellyfin/secrets/db_password');
      expect(register.request.body).toEqual({ value: 'old-pass', skip_verify: false, force: false });
      register.flush({ store_name: 'app_jellyfin_db_password' });
      http.expectOne('/api/v1/catalog/jellyfin/secrets').flush([{ ...listed, present: true }]);
      fixture.detectChanges();
      expect(text()).toContain('present');
      expect(text()).not.toContain('old-pass');
      expect(text()).toContain('Adopt secrets');
      page['adoptSecrets']();
      const adopt = http.expectOne('/api/v1/catalog/jellyfin/configure');
      expect(adopt.request.body).toEqual({ changes: [], adopt_secrets: true });
      adopt.flush({ id: 13 });
      page['rotateSecret']('db_password');
      const rotate = http.expectOne('/api/v1/catalog/jellyfin/configure');
      expect(rotate.request.body).toEqual({ changes: [], rotate_secrets: ['db_password'] });
      rotate.flush({ id: 12 });
    });

    it('reveals a credential after a confirmation (S312)', () => {
      load('jellyfin', { ...MANIFEST, Secrets: [{ Name: 'admin_password', Immutable: true }] }, true, {
        secrets: [
          { name: 'admin_password', store_name: 's', present: true, immutable: true, services: ['jellyfin'], database_password: false, wired: true, installed: true, reveal: true, note: 'Password for the administrator account "admin".' },
        ],
      });
      tab('secrets').click();
      fixture.detectChanges();
      const reveal = Array.from(root().querySelectorAll('button')).find((b) => b.textContent?.trim() === 'Reveal')!;
      reveal.click();
      fixture.detectChanges();
      expect(text()).toContain('Show this password?');
      http.expectNone('/api/v1/catalog/jellyfin/secrets/admin_password/reveal');
      fixture.componentInstance['confirmReveal']();
      const req = http.expectOne('/api/v1/catalog/jellyfin/secrets/admin_password/reveal');
      expect(req.request.body).toEqual({ confirm: true });
      req.flush({ name: 'admin_password', value: 'shown-once-pw', note: '' });
      fixture.detectChanges();
      expect(text()).toContain('shown-once-pw');
      fixture.componentInstance['hideRevealed']();
      fixture.detectChanges();
      expect(text()).not.toContain('shown-once-pw');
    });

    it('says so when Homestead keeps no passwords', () => {
      load('jellyfin', MANIFEST, true);
      tab('secrets').click();
      fixture.detectChanges();
      expect(text()).toContain('Homestead keeps no passwords for Jellyfin.');
    });
  });

  it('shows the setup of a stopped install above the tabs (S324)', () => {
    setup('gridcraft');
    fixture.detectChanges();
    http.expectOne('/api/v1/catalog/gridcraft').flush({ ...MANIFEST, Name: 'gridcraft', Title: 'GridCraft' });
    http.expectOne('/api/v1/catalog').flush([PACKAGES[0], { ...PACKAGES[1], setup: 'stopped' }]);
    http.expectOne('/api/v1/edge/routes').flush({ routes: [] });
    http.expectOne('/api/v1/names').flush(NO_NAMES);
    fixture.detectChanges();
    expect(text()).toContain('Setup stopped');
    http.expectOne('/api/v1/catalog/gridcraft/setup').flush({
      app: 'gridcraft',
      status: 'stopped',
      reason: 'Stopped at the public address: the plan changed after it was approved',
      steps: [{ name: 'publish', state: 'changed', digest: 'p' }],
    });
    fixture.detectChanges();
    expect(text()).toContain("GridCraft's setup stopped");
  });
});
