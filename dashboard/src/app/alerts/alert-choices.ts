import { DatePipe } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import { Component, OnInit, inject, input, signal } from '@angular/core';
import { AlertChoice, AlertEvent, AlertsView, ApiService } from '../core/api.service';
import { StateMessage } from '../state/state-message';
import { Loading } from '../ui/loading';

const STATES: Record<AlertEvent['state'], string> = {
  up: 'is back up',
  down: 'is down',
  unreachable: 'cannot be reached from outside the home',
};

/**
 * Alert choices (S568, ADR-071 section 4): one switch per app, for the
 * signed-in user or, on the People page, for one person. Each switch saves
 * at once. The server lists only what that person may open.
 */
@Component({
  selector: 'app-alert-choices',
  imports: [DatePipe, StateMessage, Loading],
  templateUrl: './alert-choices.html',
})
export class AlertChoices implements OnInit {
  private readonly api = inject(ApiService);

  /** The person whose choices these are; 0 is the signed-in user. */
  readonly person = input(0);
  /** How the text names that person. */
  readonly name = input('');

  protected readonly view = signal<AlertsView | null>(null);
  protected readonly problem = signal<string | null>(null);
  protected readonly busy = signal(false);

  ngOnInit(): void {
    this.load();
  }

  protected load(): void {
    this.problem.set(null);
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
}
