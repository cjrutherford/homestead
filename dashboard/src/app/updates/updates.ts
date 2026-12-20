import { Component, computed, inject, OnInit, signal } from '@angular/core';
import { HttpErrorResponse } from '@angular/common/http';
import { ApiService, PackageUpdate } from '../core/api.service';
import { StateMessage } from '../state/state-message';
import { CraftImagesPanel } from './craft-images';
import { PlatformUpdatesPanel } from './platform-updates';
import { Loading } from '../ui/loading';
import { OperationProgress } from '../ui/operation-progress';

/**
 * Update review page (S193): per-package drift plans against running
 * containers, explicit backup opt-in with a database password that
 * flows through once and is cleared after apply, and approved
 * application through the safe-update operation. Long executions link
 * out to operation detail for progress; this page never blocks.
 */
@Component({
  imports: [OperationProgress, Loading, StateMessage, PlatformUpdatesPanel, CraftImagesPanel],
  selector: 'app-updates',
  templateUrl: './updates.html',
})
export class Updates implements OnInit {
  private readonly api = inject(ApiService);

  protected readonly rows = signal<PackageUpdate[]>([]);
  protected readonly installedRows = computed(() => this.rows().filter((r) => r.installed));
  protected readonly notInstalledRows = computed(() => this.rows().filter((r) => !r.installed));
  protected readonly operationId = signal<number | null>(null);
  protected readonly notice = signal<string | null>(null);
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);

  protected readonly withBackup = signal<Record<string, boolean>>({});
  protected readonly dbPasswords = signal<Record<string, string>>({});
  /** Per-package craft inputs for updates that rebuild a craft image (S279). */
  protected readonly craftInputs = signal<
    Record<string, { manifest?: string; signature?: string; artifact?: string; allow_older?: boolean }>
  >({});

  ngOnInit(): void {
    this.refresh();
  }

  refresh(): void {
    this.busy.set(true);
    this.error.set(null);
    this.api.updates().subscribe({
      next: (rows) => {
        this.busy.set(false);
        this.rows.set(rows);
      },
      error: (failure: HttpErrorResponse) => {
        this.busy.set(false);
        this.error.set(failure.error ?? failure.message);
      },
    });
  }

  /**
   * Re-plans one package with (or without) the database-major opt-in so the
   * owner reviews the resulting plan, warnings and backup before applying
   * (S562). Only that package's row changes.
   */
  planDatabaseMajor(name: string, include: boolean): void {
    this.busy.set(true);
    this.error.set(null);
    this.api.updates(include ? name : undefined).subscribe({
      next: (rows) => {
        this.busy.set(false);
        const fresh = rows.find((r) => r.package === name);
        if (fresh) {
          this.rows.update((all) => all.map((r) => (r.package === name ? fresh : r)));
        }
      },
      error: (failure: HttpErrorResponse) => {
        this.busy.set(false);
        this.error.set(failure.error ?? failure.message);
      },
    });
  }

  setBackup(name: string, wanted: boolean): void {
    this.withBackup.update((flags) => ({ ...flags, [name]: wanted }));
  }

  setDbPassword(name: string, value: string): void {
    this.dbPasswords.update((passwords) => ({ ...passwords, [name]: value }));
  }

  setCraft(name: string, field: 'manifest' | 'signature' | 'artifact', value: string): void {
    this.craftInputs.update((all) => ({
      ...all,
      [name]: { ...all[name], [field]: value || undefined },
    }));
  }

  setCraftOlder(name: string, wanted: boolean): void {
    this.craftInputs.update((all) => ({
      ...all,
      [name]: { ...all[name], allow_older: wanted },
    }));
  }

  private reviewedTargets(name: string): Record<string, string> {
    const row = this.rows().find((r) => r.package === name);
    const targets: Record<string, string> = {};
    for (const move of row?.plan.Services ?? []) {
      targets[move.Service] = move.Target;
    }
    return targets;
  }

  apply(name: string): void {
    this.busy.set(true);
    this.error.set(null);
    this.notice.set(null);
    this.operationId.set(null);
    this.api
      .applyUpdate(name, {
        backup: this.withBackup()[name] ?? false,
        db_password: this.dbPasswords()[name] ?? '',
        // The apply must plan with the same opt-in the owner reviewed (S562).
        ...(this.rows().find((r) => r.package === name)?.plan.DatabaseMajor
          ? { database_major: true }
          : {}),
        // The digest-pinned images the owner reviewed; the daemon refuses
        // when the fresh plan differs (ADR-068).
        targets: this.reviewedTargets(name),
        ...(this.craftInputs()[name] ? { craft: this.craftInputs()[name] } : {}),
      })
      .subscribe({
        next: ({ id, detail }) => {
          this.busy.set(false);
          // A cleared password never lingers past the single call.
          this.dbPasswords.update((passwords) => ({ ...passwords, [name]: '' }));
          if (id === 0) {
            this.notice.set(detail ?? 'Already current.');
            this.refresh();
            return;
          }
          // A note rides with a started operation too (for example a
          // pre-update backup skipped for a stateless package, S249).
          if (detail) {
            this.notice.set(detail);
          }
          this.operationId.set(id);
        },
        error: (failure: HttpErrorResponse) => {
          this.busy.set(false);
          this.error.set(failure.error ?? failure.message);
        },
      });
  }
}
