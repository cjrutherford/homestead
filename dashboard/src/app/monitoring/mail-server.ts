import { HttpErrorResponse } from '@angular/common/http';
import { Component, OnInit, inject, signal } from '@angular/core';
import { ApiService, MailServer } from '../core/api.service';
import { StateMessage } from '../state/state-message';

/**
 * The owner's mail server for alerts (S571, ADR-071 section 5). The password
 * stays in its field until it is sent and is never shown again.
 */
@Component({
  selector: 'app-mail-server',
  imports: [StateMessage],
  templateUrl: './mail-server.html',
})
export class MailServerForm implements OnInit {
  private readonly api = inject(ApiService);

  protected readonly server = signal<MailServer | null>(null);
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);
  protected readonly notice = signal<string | null>(null);
  /** True while the owner is asked to confirm the removal. */
  protected readonly removing = signal(false);

  ngOnInit(): void {
    this.api.mailServer().subscribe({
      next: (server) => this.server.set(server),
      error: () => this.error.set('Homestead could not load the mail server.'),
    });
  }

  protected save(host: string, port: string, security: string, username: string, from: string, password: HTMLInputElement): void {
    this.start();
    const server = { host: host.trim(), port: Number(port), security: security as MailServer['security'], username: username.trim(), from: from.trim() };
    this.api.setMailServer(server, password.value).subscribe({
      next: (saved) => {
        password.value = '';
        this.done(saved, 'Homestead signed in to the mail server and saved it. Turn on email under Alerts on the apps page, then send a test.');
      },
      error: (err: HttpErrorResponse) => this.failed('The mail server was not saved.', err),
    });
  }

  protected remove(): void {
    this.start();
    this.api.removeMailServer().subscribe({
      next: (none) => this.done(none, 'The mail server was removed. Nobody gets alerts by email now.'),
      error: (err: HttpErrorResponse) => this.failed('The mail server was not removed.', err),
    });
  }

  private start(): void {
    this.busy.set(true);
    this.error.set(null);
    this.notice.set(null);
  }

  private done(server: MailServer, notice: string): void {
    this.server.set(server);
    this.removing.set(false);
    this.notice.set(notice);
    this.busy.set(false);
  }

  private failed(what: string, err: HttpErrorResponse): void {
    const why = typeof err.error === 'string' && err.status > 0 && err.status < 500 ? ` Reason: ${err.error.trim()}.` : '';
    this.error.set(what + why);
    this.busy.set(false);
  }
}
