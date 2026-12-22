import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { NtfySettings } from './ntfy-settings';

describe('NtfySettings (S572)', () => {
  let fixture: ComponentFixture<NtfySettings>;
  let http: HttpTestingController;
  const el = () => fixture.nativeElement as HTMLElement;
  const text = () => (el().textContent ?? '').replace(/\s+/g, ' ');
  const box = () => el().querySelector<HTMLInputElement>('input[type="checkbox"]');

  beforeEach(() => {
    TestBed.configureTestingModule({ providers: [provideHttpClient(), provideHttpClientTesting(), provideRouter([])] });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(NtfySettings);
    fixture.detectChanges();
  });
  afterEach(() => http.verify());

  function load(status: object) {
    http.expectOne('/api/v1/ntfy').flush(status);
    fixture.detectChanges();
  }

  it('offers to install ntfy', () => {
    load({ ready: false, address: '', public: false, iphone: false });
    expect(text()).toContain('Install ntfy');
    expect(box()).toBeNull();
  });

  it('switches the iPhone signal, and back when that fails', () => {
    const local = { ready: true, address: 'https://ntfy.local', public: false, iphone: false };
    load(local);
    expect(text()).toContain('That works only at home.');
    box()!.click();
    const req = http.expectOne('/api/v1/ntfy');
    expect(req.request.method).toBe('PUT');
    expect(req.request.body).toEqual({ iphone: true });
    req.flush({ ...local, public: true, iphone: true });
    fixture.detectChanges();
    expect(box()!.checked).toBe(true);
    expect(text()).not.toContain('only at home');
    box()!.click();
    http.expectOne('/api/v1/ntfy').flush('no', { status: 500, statusText: 'Error' });
    fixture.detectChanges();
    expect(box()!.checked).toBe(true);
    expect(text()).toContain('was not changed');
  });
});
