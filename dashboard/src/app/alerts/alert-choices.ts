import { DatePipe } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import { Component, OnInit, computed, inject, input, signal } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import { AlertChoice, AlertDevice, AlertEvent, AlertsView, ApiService, NtfyLogin } from '../core/api.service';
import { SessionService } from '../auth/session.service';
import { BrowserPush, PushBlock } from './browser-push';
import { StateMessage } from '../state/state-message';
import { Loading } from '../ui/loading';

const STATES: Record<AlertEvent['state'], string> = {
  up: 'is back up',
  down: 'is down',
  unreachable: 'cannot be reached from outside the home',
  attention: 'needs attention',
  fine: 'is fine again',
};

const BLOCKS: Record<Exclude<PushBlock, null>, string> = {
  untrusted: 'This browser does not trust this address, so it cannot get alerts here. Open Homestead at its public address, or install its certificate on this device.',
  'home-screen': 'To get alerts on an iPhone or iPad, add this page to the Home Screen and open it from there.',
  unsupported: 'This browser cannot get alerts. Try Chrome, Edge, Firefox or Safari.',
  denied: 'This browser blocks messages from Homestead. Allow notifications for this page in the browser settings, then open this again.',
};

/**
 * Alert choices (S568, ADR-071 section 4): one switch per app, for the
 * signed-in user or, on the People page, for one person. Each switch saves
 * at once. The server lists only what that person may open. The signed-in
 * user also turns alerts on for this browser (S569), by email (S571) or
 * through the ntfy app (S572) here.
 */
@Component({
  selector: 'app-alert-choices',
  imports: [DatePipe, StateMessage, Loading],
  templateUrl: './alert-choices.html',
})
export class AlertChoices implements OnInit {
  private readonly api = inject(ApiService);
  private readonly push = inject(BrowserPush);
  private readonly sessions = inject(SessionService);

  /** The person whose choices these are; 0 is the signed-in user. */
  readonly person = input(0);
  /** How the text names that person. */
  readonly name = input('');

  protected readonly view = signal<AlertsView | null>(null);
  protected readonly problem = signal<string | null>(null);
  protected readonly busy = signal(false);
  /** This browser's entry in the list, once known. */
  private readonly mark = signal<string | null>(null);
  protected readonly here = computed(() => this.view()?.devices.find((d) => d.mark === this.mark()) ?? null);
  /** The owner has no address on file, so only they enter one. */
  protected readonly owner = computed(() => !this.sessions.isPerson());
  protected readonly byEmail = computed(() => this.view()?.devices.some((d) => d.kind === 'email') ?? false);
  protected readonly byNtfy = computed(() => this.view()?.devices.some((d) => d.kind === 'ntfy') ?? false);
  /** The ntfy login, shown until the dialog closes; the server gives it once. */
  protected readonly login = signal<NtfyLogin | null>(null);
  protected readonly notice = signal<string | null>(null);
  private readonly block = signal(this.push.block());
  protected readonly blocked = computed(() => {
    const why = this.block();
    return why === null ? null : BLOCKS[why];
  });

  ngOnInit(): void {
    this.load();
    if (this.person() === 0) {
      void this.findSelf();
    }
  }

  protected load(keepProblem = false): void {
    if (!keepProblem) {
      this.problem.set(null);
    }
    this.api.alerts(this.person()).subscribe({
      next: (view) => this.view.set(view),
      error: () => this.problem.set('Homestead could not load the alerts.'),
    });
  }

  protected set(choice: AlertChoice, box: HTMLInputElement): void {
    this.busy.set(true);
    this.problem.set(null);
    this.api.setAlert(this.person(), choice.subject, box.checked).subscribe({
      next: (view) => {
        this.view.set(view);
        this.busy.set(false);
      },
      error: (err: HttpErrorResponse) => {
        box.checked = choice.on; // the stored choice did not change
        const why = typeof err.error === 'string' && err.status < 500 ? ` ${err.error.trim()}` : '';
        this.problem.set(`The alerts for ${choice.title} were not changed.${why}`);
        this.busy.set(false);
      },
    });
  }

  protected words(event: AlertEvent): string {
    return STATES[event.state];
  }

  protected names(devices: AlertDevice[]): string {
    return devices.map((d) => d.name).join(', ');
  }

  /** Turns alerts on in this browser. */
  protected async turnOn(key: string): Promise<void> {
    this.start();
    try {
      const device = await this.push.subscribe(key);
      this.block.set(this.push.block());
      if (device === null) {
        this.notice.set('Alerts stay off in this browser, because it did not allow messages.');
        return;
      }
      this.view.set(await firstValueFrom(this.api.addAlertDevice(device)));
      await this.findSelf();
      this.notice.set('Alerts are on in this browser. Send a test to check.');
    } catch (err) {
      const why = err instanceof HttpErrorResponse && err.status < 500 && typeof err.error === 'string' ? ` ${err.error.trim()}` : '';
      this.problem.set(`Alerts could not be turned on in this browser.${why || ' It may not trust this address, or its push service may be blocked.'}`);
    } finally {
      this.busy.set(false);
    }
  }

  /** Turns email on; a person's address comes from their account. */
  protected async turnOnEmail(address: string): Promise<void> {
    this.start();
    try {
      this.view.set(await firstValueFrom(this.api.addAlertEmail(address)));
      this.notice.set('Alerts by email are on. Send a test to check.');
    } catch (err) {
      const why = err instanceof HttpErrorResponse && err.status < 500 && typeof err.error === 'string' ? ` Reason: ${err.error.trim()}.` : '';
      this.problem.set(`Alerts by email could not be turned on.${why}`);
    } finally {
      this.busy.set(false);
    }
  }

  /** Turns ntfy on, or makes a new password for it. */
  protected async turnOnNtfy(): Promise<void> {
    this.start();
    try {
      const { login, alerts } = await firstValueFrom(this.api.addAlertNtfy());
      this.login.set(login);
      this.view.set(alerts);
      this.notice.set('Alerts through ntfy are on. Enter the login in the ntfy app, then send a test.');
    } catch (err) {
      const why = err instanceof HttpErrorResponse && err.status < 500 && typeof err.error === 'string' ? ` Reason: ${err.error.trim()}.` : '';
      this.problem.set(`Alerts through ntfy could not be turned on.${why}`);
    } finally {
      this.busy.set(false);
    }
  }

  protected async remove(device: AlertDevice): Promise<void> {
    this.start();
    try {
      const self = device.id === this.here()?.id;
      this.view.set(await firstValueFrom(this.api.removeAlertDevice(device.id)));
      if (device.kind === 'ntfy') {
        this.login.set(null);
      }
      this.notice.set({ email: 'Alerts by email are off.', ntfy: 'Alerts through ntfy are off.', push: `Alerts are off in ${device.name}.` }[device.kind]);
      if (self) {
        await this.push.unsubscribe();
        this.mark.set(null);
      }
    } catch {
      this.problem.set(`${device.name} was not removed.`);
    } finally {
      this.busy.set(false);
    }
  }

  protected async test(): Promise<void> {
    this.start();
    try {
      const { results } = await firstValueFrom(this.api.testAlerts());
      const failed = results.filter((r) => r.error);
      if (failed.length) {
        this.problem.set(failed.map((r) => `${r.name}: ${r.error}.`).join(' '));
      } else {
        this.notice.set(this.byEmail() ? 'The test was sent. An email can take a minute, and may be in the spam folder.' : 'The test was sent. It should show in a few seconds.');
      }
      this.load(true);
    } catch {
      this.problem.set('The test could not be sent.');
    } finally {
      this.busy.set(false);
    }
  }

  private start(): void {
    this.busy.set(true);
    this.problem.set(null);
    this.notice.set(null);
  }

  private async findSelf(): Promise<void> {
    // Without an answer this browser counts as off, which turning on repairs.
    this.mark.set(await this.push.mark().catch(() => null));
  }
}
