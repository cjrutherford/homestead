import { describe, expect, it, beforeEach, afterEach } from 'vitest';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { provideHttpClient } from '@angular/common/http';
import { provideHttpClientTesting, HttpTestingController } from '@angular/common/http/testing';
import { Monitoring } from './monitoring';
import { MonitoringPlan, MonitoringStatus } from '../core/api.service';

const OFF: MonitoringStatus = {
  enabled: false, installed: true, kuma_version: '', verified: true, pending: [], synced_at: null, monitors: [],
};

const ON: MonitoringStatus = {
  ...OFF, enabled: true, kuma_version: '2.5.13', synced_at: '2026-12-22T12:00:00Z',
  monitors: [
    { ref: 'app:immich', name: 'Immich', type: 'http', managed: true, status: 'down', message: 'timeout', since: '2026-12-22T11:00:00Z' },
    { ref: 'kuma:3', name: 'Router', type: 'ping', managed: false, status: 'up', message: '', since: '2026-12-22T10:00:00Z' },
  ],
};

const PLAN: MonitoringPlan = {
  enabled: true,
  changes: ['Homestead adds the monitors below to Uptime Kuma.'],
  actions: [{ op: 'add', key: 'app:immich', name: 'Immich' }],
  monitors: [{ key: 'app:immich', name: 'Immich', type: 'http', url: 'http://immich-server:2283/' }],
  warnings: [], blockers: [], digest: 'd1g',
};

describe('Monitoring', () => {
  let fixture: ComponentFixture<Monitoring>;
  let http: HttpTestingController;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [Monitoring],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    }).compileComponents();
    fixture = TestBed.createComponent(Monitoring);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  const host = () => fixture.nativeElement as HTMLElement;
  const text = () => host().textContent ?? '';
  const button = (label: string) =>
    Array.from(host().querySelectorAll('button')).find((b) => b.textContent?.trim() === label) as HTMLButtonElement;

  function load(status: MonitoringStatus): void {
    fixture.detectChanges();
    http.expectOne('/api/v1/monitoring').flush(status);
    fixture.detectChanges();
    http.expectOne('/api/v1/ntfy').flush({ ready: false, address: '', public: false, iphone: false });
    http.expectOne('/api/v1/mail').flush({ configured: false, host: '', port: 0, security: '', username: '', from: '' });
    fixture.detectChanges();
  }

  function review(plan: MonitoringPlan): void {
    http.expectOne('/api/v1/monitoring/plan').flush(plan);
    fixture.detectChanges();
  }

  it('shows each monitor, its state and who keeps it', () => {
    load(ON);
    const rows = Array.from(host().querySelectorAll('table[aria-label="Monitors"] tbody tr')).map((r) => r.textContent ?? '');
    expect(rows[0]).toContain('Down');
    expect(rows[0]).toContain('timeout');
    expect(rows[0]).toContain('Homestead');
    expect(rows[1]).toContain('Up');
    expect(rows[1]).toContain('You');
  });

  it('turns on only through the reviewed plan', () => {
    load(OFF);
    button('Review turning them on').click();
    review(PLAN);
    expect(host().querySelector('table[aria-label="Monitor changes"]')?.textContent).toContain('http://immich-server:2283/');
    button('Approve and turn on').click();
    const apply = http.expectOne('/api/v1/monitoring/apply');
    expect(apply.request.body).toEqual({ enabled: true, digest: 'd1g' });
    apply.flush(ON);
    fixture.detectChanges();
    expect(button('Review turning them off')).toBeTruthy();
  });

  it('says who measures a monitor without an address', () => {
    load(OFF);
    button('Review turning them on').click();
    review({ ...PLAN, actions: [{ op: 'add', key: 'health:disk', name: 'Disk space' }], monitors: [{ key: 'health:disk', name: 'Disk space', type: 'push' }] });
    expect(host().querySelector('table[aria-label="Monitor changes"]')?.textContent).toContain('Measured by Homestead');
  });

  it('cannot approve a blocked plan', () => {
    load(OFF);
    button('Review turning them on').click();
    review({ ...PLAN, actions: [], blockers: ['Uptime Kuma: it asks for its own login.'] });
    expect(text()).toContain('asks for its own login');
    expect(button('Approve and turn on').disabled).toBe(true);
  });

  it('asks for a fresh review when the plan changed', () => {
    load(OFF);
    button('Review turning them on').click();
    review(PLAN);
    button('Approve and turn on').click();
    http.expectOne('/api/v1/monitoring/apply').flush('changed', { status: 409, statusText: 'Conflict' });
    fixture.detectChanges();
    expect(text()).toContain('Review it again');
  });

  it('points to the catalog when Uptime Kuma is missing', () => {
    load({ ...OFF, installed: false });
    expect(text()).toContain('Uptime Kuma is not installed');
    expect(button('Review turning them on')).toBeUndefined();
    expect(host().querySelector('a')?.getAttribute('href')).toBe('/admin/catalog/uptime-kuma');
  });

  it('says when changes wait for a checked version', () => {
    load({ ...ON, verified: false, pending: [{ op: 'add', key: 'app:memos', name: 'Memos' }] });
    expect(text()).toContain('1 monitor change(s) wait');
  });
});
