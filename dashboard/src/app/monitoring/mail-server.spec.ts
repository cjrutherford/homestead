import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { MailServerForm } from './mail-server';

const NONE = { configured: false, host: '', port: 0, security: '', username: '', from: '' };
const SET = { configured: true, host: 'mail.example', port: 587, security: 'starttls', username: 'alerts', from: 'a@home.example' };

describe('MailServerForm', () => {
  let fixture: ComponentFixture<MailServerForm>;
  let http: HttpTestingController;
  const el = () => fixture.nativeElement as HTMLElement;
  const text = () => (el().textContent ?? '').replace(/\s+/g, ' ');
  const field = (name: string) => el().querySelector<HTMLInputElement>(`[name="${name}"]`)!;
  const button = (name: string) => Array.from(el().querySelectorAll('button')).find((b) => b.textContent?.trim() === name)!;

  beforeEach(() => {
    TestBed.configureTestingModule({ providers: [provideHttpClient(), provideHttpClientTesting()] });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(MailServerForm);
    fixture.detectChanges();
  });
  afterEach(() => http.verify());

  function load(server: object) {
    http.expectOne('/api/v1/mail').flush(server);
    fixture.detectChanges();
  }

  it('checks and saves a new server, and clears the password', () => {
    load(NONE);
    expect(field('port').value).toBe('465');
    for (const [name, value] of Object.entries({ host: ' mail.example ', username: 'alerts', password: 'pw', from: 'a@home.example' })) {
      field(name).value = value;
    }
    field('security').value = 'starttls';
    field('security').dispatchEvent(new Event('change'));
    el().querySelector('form')!.dispatchEvent(new Event('submit'));
    const req = http.expectOne('/api/v1/mail');
    expect(req.request.method).toBe('PUT');
    expect(req.request.body).toEqual({ host: 'mail.example', port: 587, security: 'starttls', username: 'alerts', from: 'a@home.example', password: 'pw' });
    req.flush(SET);
    fixture.detectChanges();
    expect(text()).toContain('signed in to the mail server and saved it');
    expect(field('password').value).toBe('');
  });

  it('keeps what was typed and says why when the server refuses', () => {
    load(NONE);
    field('host').value = 'mail.example';
    field('password').value = 'wrong';
    el().querySelector('form')!.dispatchEvent(new Event('submit'));
    http.expectOne('/api/v1/mail').flush('the mail server did not accept the username or password (535)', { status: 422, statusText: 'Unprocessable' });
    fixture.detectChanges();
    expect(text()).toContain('was not saved. Reason: the mail server did not accept the username or password (535).');
    expect(field('host').value).toBe('mail.example');
    expect(field('password').value).toBe('wrong');
  });

  it('asks before it removes the server', () => {
    load(SET);
    expect(field('security').value).toBe('starttls');
    expect(text()).toContain('Leave empty to keep the saved password');
    button('Remove').click();
    fixture.detectChanges();
    expect(text()).toContain('Email alerts stop for everyone');
    button('Remove the mail server').click();
    const req = http.expectOne('/api/v1/mail');
    expect(req.request.method).toBe('DELETE');
    req.flush(NONE);
    fixture.detectChanges();
    expect(text()).toContain('Nobody gets alerts by email now');
  });
});
