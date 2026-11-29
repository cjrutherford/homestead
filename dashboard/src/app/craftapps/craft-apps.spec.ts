import { describe, expect, it, beforeEach, afterEach } from 'vitest';
import { provideRouter } from '@angular/router';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideHttpClient } from '@angular/common/http';
import { provideHttpClientTesting, HttpTestingController } from '@angular/common/http/testing';
import { CraftApp } from '../core/api.service';
import { CraftApps } from './craft-apps';

const app = (over: Partial<CraftApp> = {}): CraftApp => ({
  name: 'gridcraft',
  title: 'GridCraft',
  version: '0.7.0',
  status: 'installed',
  url: 'https://gridcraft.lan/',
  ...over,
});

describe('CraftApps', () => {
  let fixture: ComponentFixture<CraftApps>;
  let http: HttpTestingController;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [CraftApps],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    }).compileComponents();
    fixture = TestBed.createComponent(CraftApps);
    http = TestBed.inject(HttpTestingController);
    fixture.detectChanges();
  });
  afterEach(() => http.verify());

  const text = () => fixture.nativeElement.textContent as string;
  const load = (apps: CraftApp[]) => {
    http.expectOne('/api/v1/catalog').flush([{ name: 'gridcraft', icon: 'mdi:table' }]);
    http.expectOne('/api/v1/craft/apps').flush({ apps });
    fixture.detectChanges();
  };

  it('shows a loading state first', () => {
    expect(fixture.nativeElement.querySelector('app-loading[aria-busy="true"]')).not.toBeNull();
    load([]);
  });

  it('shows the empty state through StateMessage', () => {
    load([]);
    expect(text()).toContain('No craft apps are installed');
    expect(fixture.nativeElement.querySelectorAll('[data-testid="craft-app"]').length).toBe(0);
  });

  it('links each app in a new tab with rel=noopener', () => {
    load([app(), app({ name: 'pdfcraft', title: 'PdfCraft', url: 'https://pdfcraft.lan/' })]);
    const links = Array.from(
      fixture.nativeElement.querySelectorAll('a[target="_blank"]'),
    ) as HTMLAnchorElement[];
    expect(links.map((a) => a.getAttribute('href'))).toEqual([
      'https://gridcraft.lan/',
      'https://pdfcraft.lan/',
    ]);
    for (const a of links) {
      expect(a.getAttribute('target')).toBe('_blank');
      expect(a.getAttribute('rel')).toContain('noopener');
    }
    expect(text()).toContain('Version 0.7.0');
  });

  it('is a card grid: one article per app, title heading linking to its app page, no nested controls', () => {
    load([app(), app({ name: 'pdfcraft', title: 'PdfCraft' })]);
    const cards = fixture.nativeElement.querySelectorAll('article.catalog-card');
    expect(cards.length).toBe(2);
    const title = cards[0].querySelector('h3 a.catalog-card-link') as HTMLAnchorElement;
    expect(title.getAttribute('href')).toBe('/admin/catalog/gridcraft');
    expect(cards[0].querySelectorAll('a a, button a, a button').length).toBe(0);
    expect(fixture.nativeElement.querySelector('.catalog-list')).toBeNull();
  });

  it('offers the Edge page when an app has no address', () => {
    load([app({ url: '', url_reason: 'No edge route serves this app yet.' })]);
    const edge = fixture.nativeElement.querySelector('a[href="/admin/edge"]') as HTMLAnchorElement;
    expect(edge.textContent).toContain('Add an address');
  });

  it('lists an app without a route with no link and the reason', () => {
    load([app({ url: '', url_reason: 'No edge route serves this app yet.' })]);
    const links = Array.from(fixture.nativeElement.querySelectorAll('a')) as HTMLAnchorElement[];
    expect(links.some((a) => a.getAttribute('target') === '_blank')).toBe(false);
    expect(fixture.nativeElement.querySelector('[data-testid="no-url"]').textContent).toContain(
      'No edge route serves this app yet.',
    );
  });

  it('shows an error with retry when the load fails', () => {
    http.expectOne('/api/v1/catalog').flush([]);
    http.expectOne('/api/v1/craft/apps').flush('boom', { status: 500, statusText: 'x' });
    fixture.detectChanges();
    expect(text()).toContain('boom');
    (fixture.nativeElement.querySelector('button') as HTMLButtonElement).click();
    load([app()]);
    expect(text()).toContain('GridCraft');
  });

  it('shows the one-line purpose under the title when the API returns one', () => {
    load([app({ blurb: 'Spreadsheet that runs in your browser.' }), app({ name: 'pdfcraft', title: 'PdfCraft' })]);
    const blurbs = fixture.nativeElement.querySelectorAll('[data-testid="craft-blurb"]');
    expect(blurbs.length).toBe(1);
    expect(blurbs[0].textContent).toContain('Spreadsheet that runs in your browser.');
  });
});
