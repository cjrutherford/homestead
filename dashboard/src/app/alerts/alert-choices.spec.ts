import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { AlertChoices } from './alert-choices';

const VIEW = {
  monitoring: true,
  choices: [
    { subject: 'immich', title: 'Immich', on: false },
    { subject: 'memos', title: 'Memos', on: true },
  ],
  recent: [{ subject: 'immich', title: 'Immich', state: 'unreachable', at: '2026-12-22T10:00:00Z' }],
};

describe('AlertChoices (S568)', () => {
  let fixture: ComponentFixture<AlertChoices>;
  let http: HttpTestingController;

  const el = () => fixture.nativeElement as HTMLElement;
  const text = () => (el().textContent ?? '').replace(/\s+/g, ' ');
  const boxes = () => Array.from(el().querySelectorAll<HTMLInputElement>('input[type="checkbox"]'));

  /** Opens the choices; the skeleton shows for a short time first. */
  async function open(url: string, view: object, inputs: Record<string, unknown> = {}) {
    TestBed.configureTestingModule({ providers: [provideHttpClient(), provideHttpClientTesting()] });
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
    await open('/api/v1/me/alerts', { monitoring: false, choices: [], recent: [] });
    expect(text()).toContain('Homestead is not checking the apps yet');
    expect(boxes()).toEqual([]);
  });
});
