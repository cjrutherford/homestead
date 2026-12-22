import { Component, OnInit, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { ApiService, NtfyStatus } from '../core/api.service';
import { StateMessage } from '../state/state-message';

/**
 * Where phones reach ntfy, and the owner's switch for the iPhone signal
 * (S572, ADR-071 section 5).
 */
@Component({
  selector: 'app-ntfy-settings',
  imports: [RouterLink, StateMessage],
  templateUrl: './ntfy-settings.html',
})
export class NtfySettings implements OnInit {
  private readonly api = inject(ApiService);

  protected readonly status = signal<NtfyStatus | null>(null);
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);

  ngOnInit(): void {
    this.api.ntfy().subscribe({
      next: (status) => this.status.set(status),
      error: () => this.error.set('Homestead could not load the ntfy settings.'),
    });
  }

  protected setIphone(box: HTMLInputElement): void {
    this.busy.set(true);
    this.error.set(null);
    this.api.setNtfyIphone(box.checked).subscribe({
      next: (status) => {
        this.status.set(status);
        this.busy.set(false);
      },
      error: () => {
        box.checked = !box.checked; // the stored choice did not change
        this.error.set('The iPhone setting was not changed.');
        this.busy.set(false);
      },
    });
  }
}
