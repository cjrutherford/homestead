import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { BrowserPush, browserName } from './browser-push';
import { AlertChoices } from './alert-choices';
import { SessionService } from '../auth/session.service';

const VIEW = {
  monitoring: true,
  choices: [
    { subject: 'immich', title: 'Immich', on: false },
    { subject: 'memos', title: 'Memos', on: true },
  ],
  recent: [{ subject: 'immich', title: 'Immich', state: 'unreachable', at: '2026-12-22T10:00:00Z' }],
  devices: [] as object[],
  push_key: 'BAAB',
  email: { ready: false, address: '' },
  ntfy: { ready: false, address: '', public: false, iphone: false },
};

describe('AlertChoices (S568)', () => {
  let fixture: ComponentFixture<AlertChoices>;
  let http: HttpTestingController;

  const el = () => fixture.nativeElement as HTMLElement;
  const text = () => (el().textContent ?? '').replace(/\s+/g, ' ');
  const boxes = () => Array.from(el().querySelectorAll<HTMLInputElement>('input[type="checkbox"]'));

  const button = (name: string) => Array.from(el().querySelectorAll('button')).find((b) => b.textContent?.trim() === name);
  const PHONE = { id: 3, kind: 'push', name: 'Chrome on Android', mark: 'abc', created_at: '2026-12-22T09:00:00Z', failed_at: null };
  let push: { block: () => string | null; mark: () => Promise<string | null>; subscribe: (key: string) => Promise<object | null>; unsubscribe: () => Promise<void> };
  let ended = 0;

  beforeEach(() => {
    ended = 0;
    push = { block: () => null, mark: async () => null, subscribe: async () => null, unsubscribe: async () => void ended++ };
  });

  /** Lets pending promises finish, then draws. */
  async function tick() {
    await new Promise((resolve) => setTimeout(resolve));
    fixture.detectChanges();
  }

  /** Opens the choices; the skeleton shows for a short time first. */
  async function open(url: string, view: object, inputs: Record<string, unknown> = {}) {
    TestBed.configureTestingModule({ providers: [provideHttpClient(), provideHttpClientTesting(), { provide: BrowserPush, useValue: push }] });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(AlertChoices);
    for (const [name, value] of Object.entries(inputs)) {
      fixture.componentRef.setInput(name, value);
    }
    fixture.detectChanges();
    http.expectOne(url).flush(view);
    await new Promise((resolve) => setTimeout(resolve, 400));
    fixture.detectChanges();
  }

  afterEach(() => http.verify());

  it('lists the signed-in user\'s apps and recent alerts, and saves one switch', async () => {
    await open('/api/v1/me/alerts', VIEW);
    expect(boxes().map((b) => b.checked)).toEqual([false, true]);
    expect(text()).toContain('Alert me when these stop working');
    expect(text()).toContain('Immich cannot be reached from outside the home');

    boxes()[0].click();
    const req = http.expectOne('/api/v1/me/alerts');
    expect(req.request.method).toBe('PUT');
    expect(req.request.body).toEqual({ subject: 'immich', on: true });
    req.flush({ ...VIEW, choices: VIEW.choices.map((c) => ({ ...c, on: true })) });
    fixture.detectChanges();
    expect(boxes().map((b) => b.checked)).toEqual([true, true]);
  });

  it('puts the switch back and says why when saving fails', async () => {
    await open('/api/v1/me/alerts', VIEW);
    boxes()[0].click();
    http.expectOne('/api/v1/me/alerts').flush('no access to this app', { status: 403, statusText: 'Forbidden' });
    fixture.detectChanges();
    expect(boxes()[0].checked).toBe(false);
    expect(text()).toContain('The alerts for Immich were not changed. no access to this app');
  });

  it('uses the person\'s own route on the People page', async () => {
    await open('/api/v1/people/4/alerts', VIEW, { person: 4, name: 'Sam Lee' });
    expect(text()).toContain('Alert Sam Lee when these stop working');
    boxes()[1].click();
    const req = http.expectOne('/api/v1/people/4/alerts');
    expect(req.request.body).toEqual({ subject: 'memos', on: false });
    req.flush(VIEW);
  });

  it('says when monitoring is off', async () => {
    await open('/api/v1/me/alerts', { monitoring: false, choices: [], recent: [], devices: [], push_key: 'BA', email: VIEW.email, ntfy: VIEW.ntfy });
    expect(text()).toContain('Homestead is not checking the apps yet');
    expect(boxes()).toEqual([]);
  });

  it('turns alerts on in this browser, tests them and turns them off (S569)', async () => {
    let on = false;
    push.mark = async () => (on ? 'abc' : null);
    push.subscribe = async (key) => {
      expect(key).toBe('BAAB');
      on = true;
      return { name: 'Chrome on Android', endpoint: 'https://fcm.googleapis.com/x', p256dh: 'k', auth: 'a' };
    };
    await open('/api/v1/me/alerts', VIEW);
    expect(text()).toContain('This browser does not get your alerts yet.');
    button('Turn on alerts in this browser')!.click();
    await tick();
    const add = http.expectOne('/api/v1/me/alerts/devices');
    expect(add.request.body).toEqual({ name: 'Chrome on Android', endpoint: 'https://fcm.googleapis.com/x', p256dh: 'k', auth: 'a' });
    add.flush({ ...VIEW, devices: [PHONE] });
    await tick();
    expect(text()).toContain('This browser gets your alerts');
    expect(text()).toContain('Chrome on Android (this browser)');

    button('Send a test')!.click();
    http.expectOne('/api/v1/me/alerts/test').flush({ results: [{ name: 'Chrome on Android', error: 'the push service answered 500' }] });
    await tick();
    http.expectOne('/api/v1/me/alerts').flush({ ...VIEW, devices: [PHONE] });
    fixture.detectChanges();
    expect(text()).toContain('Chrome on Android: the push service answered 500.');

    button('Remove')!.click();
    http.expectOne('/api/v1/me/alerts/devices/3').flush(VIEW);
    await tick();
    expect(ended).toBe(1);
    expect(text()).toContain('This browser does not get your alerts yet.');
  });

  const EMAIL = { id: 5, kind: 'email', name: 'Email to me@home.example', mark: '', created_at: '2026-12-22T09:00:00Z', failed_at: null };

  it('lets the owner turn on email with an address, and off again (S571)', async () => {
    await open('/api/v1/me/alerts', { ...VIEW, email: { ready: true, address: '' } });
    el().querySelector<HTMLInputElement>('#alert-email')!.value = 'me@home.example';
    el().querySelector('form')!.dispatchEvent(new Event('submit'));
    const add = http.expectOne('/api/v1/me/alerts/email');
    expect(add.request.body).toEqual({ address: 'me@home.example' });
    add.flush({ ...VIEW, email: { ready: true, address: '' }, devices: [EMAIL] });
    await tick();
    expect(text()).toContain('Alerts by email are on');
    expect(text()).toContain('Email to me@home.example, added');
    expect(el().querySelector('#alert-email')).toBeNull();
    button('Remove')!.click();
    http.expectOne('/api/v1/me/alerts/devices/5').flush({ ...VIEW, email: { ready: true, address: '' } });
    await tick();
    expect(text()).toContain('Alerts by email are off.');
    expect(ended).toBe(0);
  });

  it('sends a person\'s email to the address of their account (S571)', async () => {
    const sessions = { isPerson: () => true };
    TestBed.overrideProvider(SessionService, { useValue: sessions });
    await open('/api/v1/me/alerts', { ...VIEW, email: { ready: true, address: 'sam@home.example' } });
    expect(el().querySelector('#alert-email')).toBeNull();
    button('Turn on alerts by email to sam@home.example')!.click();
    const add = http.expectOne('/api/v1/me/alerts/email');
    expect(add.request.body).toEqual({ address: '' });
    add.flush('email is not set up; the owner adds a mail server first', { status: 422, statusText: 'Unprocessable' });
    await tick();
    expect(text()).toContain('could not be turned on. Reason: email is not set up');
  });

  it('shows the ntfy login once and ends it with the account (S572)', async () => {
    const ready = { ...VIEW, ntfy: { ready: true, address: 'https://ntfy.local', public: false, iphone: false } };
    const PHONE_APP = { id: 6, kind: 'ntfy', name: 'ntfy app', mark: '', created_at: '2026-12-22T09:00:00Z', failed_at: null };
    await open('/api/v1/me/alerts', ready);
    button('Turn on alerts through ntfy')!.click();
    const login = { server: 'https://ntfy.local', username: 'homestead-owner', password: 'PW1', topic: 'alerts-x' };
    http.expectOne('/api/v1/me/alerts/ntfy').flush({ login, alerts: { ...ready, devices: [PHONE_APP] } });
    await tick();
    for (const value of [...Object.values(login), 'works only at home', 'On an iPhone, alerts can come late']) {
      expect(text()).toContain(value);
    }
    button('Remove')!.click();
    http.expectOne('/api/v1/me/alerts/devices/6').flush(ready);
    await tick();
    expect(text()).toContain('Alerts through ntfy are off.');
    expect(text()).not.toContain('PW1');
    button('Turn on alerts through ntfy')!.click();
    http.expectOne('/api/v1/me/alerts/ntfy').flush('ntfy did not answer; check that it is running', { status: 422, statusText: 'Unprocessable' });
    await tick();
    expect(text()).toContain('could not be turned on. Reason: ntfy did not answer');
  });

  it('offers a new ntfy password once it is on (S572)', async () => {
    await open('/api/v1/me/alerts', { ...VIEW, ntfy: { ready: true, address: 'https://n', public: true, iphone: true }, devices: [{ ...PHONE, kind: 'ntfy', name: 'ntfy app' }] });
    expect(button('Turn on alerts through ntfy')).toBeUndefined();
    expect(button('Make a new ntfy password')).toBeDefined();
  });

  it('says so when the user does not allow messages, or the browser cannot', async () => {
    await open('/api/v1/me/alerts', VIEW);
    button('Turn on alerts in this browser')!.click();
    await tick();
    expect(text()).toContain('it did not allow messages');
    TestBed.resetTestingModule();
    push.block = () => 'home-screen';
    await open('/api/v1/me/alerts', { ...VIEW, devices: [{ ...PHONE, failed_at: '2026-12-22T11:00:00Z' }] });
    expect(text()).toContain('add this page to the Home Screen');
    expect(button('Turn on alerts in this browser')).toBeUndefined();
    expect(text()).toContain('Alerts did not arrive since');
  });

  it('tells the owner where a person\'s alerts go, without controls', async () => {
    await open('/api/v1/people/4/alerts', { ...VIEW, devices: [PHONE] }, { person: 4, name: 'Sam Lee' });
    expect(text()).toContain('Alerts go to: Chrome on Android.');
    expect(button('Send a test')).toBeUndefined();
    expect(button('Remove')).toBeUndefined();
  });

  it('names browsers', () => {
    expect(browserName('Mozilla/5.0 (Linux; Android 15) AppleWebKit/537.36 Chrome/143.0 Mobile Safari/537.36')).toBe('Chrome on Android');
    expect(browserName('Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) Version/26.0 Mobile Safari/604.1')).toBe('Safari on iPhone');
    expect(browserName('Mozilla/5.0 (X11; Linux x86_64; rv:146.0) Gecko/20100101 Firefox/146.0')).toBe('Firefox on Linux');
    expect(browserName('odd')).toBe('Browser');
  });
});
