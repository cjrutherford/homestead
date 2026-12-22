import { Component, inject, OnInit, signal } from '@angular/core';
import { HttpErrorResponse } from '@angular/common/http';
import { RouterLink } from '@angular/router';
import { ApiService, MonitorAction, MonitoringPlan, MonitoringStatus, MonitorState } from '../core/api.service';
import { WhenPipe } from '../core/format-time';
import { StateMessage } from '../state/state-message';
import { Loading } from '../ui/loading';
import { SessionService } from '../auth/session.service';
import { ApprovedPlan, approvedPlan, Permit } from '../ui/permit';
import { MailServerForm } from './mail-server';
import { NtfySettings } from './ntfy-settings';

const STATUS_WORDS: Record<MonitorState['status'], string> = {
  up: 'Up',
  down: 'Down',
  checking: 'Failed once, checking again',
  paused: 'Paused',
  maintenance: 'Maintenance',
  unknown: 'No check yet',
};

const ACTION_WORDS: Record<MonitorAction['op'], string> = { add: 'Add', update: 'Update', remove: 'Remove' };

/**
 * Monitoring page (S567, ADR-071): the state of every Uptime Kuma monitor,
 * and the switch for the ones Homestead keeps, changed only through a plan
 * the owner approves.
 */
@Component({
  imports: [Loading, StateMessage, RouterLink, Permit, WhenPipe, MailServerForm, NtfySettings],
  selector: 'app-monitoring',
  templateUrl: './monitoring.html',
})
export class Monitoring implements OnInit {
  private readonly api = inject(ApiService);
  private readonly sessions = inject(SessionService);

  protected readonly status = signal<MonitoringStatus | null>(null);
  protected readonly plan = signal<MonitoringPlan | null>(null);
  /** The plan approved here, kept as its stamped permit (S309). */
  protected readonly approved = signal<ApprovedPlan | null>(null);
  /** Why the appliance would not approve the plan on screen. */
  protected readonly refused = signal<string | null>(null);
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);

  protected statusWord(m: MonitorState): string {
    return STATUS_WORDS[m.status];
  }

  protected actionWord(a: MonitorAction): string {
    return ACTION_WORDS[a.op];
  }

  protected target(plan: MonitoringPlan, key: string): string {
    const monitor = plan.monitors.find((m) => m.key === key);
    return monitor?.type === 'push' ? 'Measured by Homestead' : (monitor?.url ?? '');
  }

  ngOnInit(): void {
    this.refresh();
  }

  refresh(): void {
    this.busy.set(true);
    this.error.set(null);
    this.api.monitoring().subscribe({
      next: (status) => {
        this.busy.set(false);
        this.status.set(status);
      },
      error: (failure: HttpErrorResponse) => this.fail(failure),
    });
  }

  /** Asks what turning the monitors on or off changes. Nothing changes yet. */
  review(enabled: boolean): void {
    this.busy.set(true);
    this.error.set(null);
    this.approved.set(null);
    this.refused.set(null);
    this.api.monitoringPlan(enabled).subscribe({
      next: (plan) => {
        this.busy.set(false);
        this.plan.set(plan);
      },
      error: (failure: HttpErrorResponse) => this.fail(failure),
    });
  }

  discardPlan(): void {
    this.plan.set(null);
    this.refused.set(null);
  }

  /** Approves exactly the reviewed plan. */
  approve(): void {
    const plan = this.plan();
    if (!plan) return;
    this.busy.set(true);
    this.error.set(null);
    this.refused.set(null);
    this.api.monitoringApply(plan.enabled, plan.digest).subscribe({
      next: (status) => {
        this.busy.set(false);
        this.plan.set(null);
        this.approved.set(
          approvedPlan(
            plan.enabled ? 'Turn on automatic monitors' : 'Turn off automatic monitors',
            plan.digest,
            plan.changes.join(' '),
            this.sessions.username(),
          ),
        );
        this.status.set(status);
      },
      error: (failure: HttpErrorResponse) => {
        if (failure.status === 409) {
          this.busy.set(false);
          this.plan.set(null);
          this.error.set('Something changed since you reviewed the plan. Review it again.');
          return;
        }
        this.busy.set(false);
        this.refused.set(failure.error ?? failure.message);
      },
    });
  }

  private fail(failure: HttpErrorResponse): void {
    this.busy.set(false);
    this.error.set(failure.error ?? failure.message);
  }
}
