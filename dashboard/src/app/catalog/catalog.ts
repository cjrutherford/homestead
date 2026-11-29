import { Component, computed, inject, OnInit, signal } from '@angular/core';
import { HttpErrorResponse } from '@angular/common/http';
import { RouterLink } from '@angular/router';
import {
  ApiService,
  BundleReport,
  PackageSummary,
} from '../core/api.service';
import { categoryChips, categoryGroup } from './categories';
import { size } from './wizard-model';
import { registerPackageTitles } from '../core/operation-labels';
import { StateMessage } from '../state/state-message';
import { AppIcon } from '../ui/app-icon';
import { Loading } from '../ui/loading';
import { AppSetup } from './app-setup';
import { InstallDrafts } from './install-drafts';

/**
 * The catalog (S167, S285, S525): browse first-party packages like an app
 * store, with search, an Installed filter, category chips, collections and cards. A package that is
 * not installed starts the install wizard; one that is installed can be
 * managed on its own page (`app-page/`, S526). Installing itself lives in
 * the wizard (`install-wizard.ts`), not on this page.
 */
@Component({
  imports: [Loading, StateMessage, RouterLink, AppSetup, AppIcon],
  selector: 'app-catalog',
  templateUrl: './catalog.html',
})
export class Catalog implements OnInit {
  private readonly api = inject(ApiService);
  private readonly drafts = inject(InstallDrafts);

  /** The owner started an install here and has not finished with its wizard: the wizard picks it back up. */
  protected settingUp(name: string): boolean {
    return this.drafts.get(name)?.installOperation != null;
  }

  protected readonly packages = signal<PackageSummary[]>([]);
  protected readonly bundles = signal<BundleReport[]>([]);
  /** Browse state (S525): search text, installed-only filter, one category chip, one collection. */
  protected readonly query = signal('');
  protected readonly view = signal<'all' | 'installed' | 'updates'>('all');
  protected readonly category = signal('all');
  protected readonly collection = signal<string | null>(null);

  /** The masthead sentence: how many apps are installed, from the list the page reads. */
  protected readonly fact = computed(() => {
    const all = this.packages().length;
    return all ? `${this.installedCount()} of ${all} apps installed.` : 'Apps you can install on this appliance.';
  });
  protected readonly installedCount = computed(() => this.packages().filter((p) => p.installed).length);
  /** S529: installed apps whose last recorded update check found a newer version. */
  protected readonly updateCount = computed(() => this.packages().filter((p) => p.installed && p.update).length);
  protected readonly chips = computed(() => categoryChips(this.packages()));
  protected readonly collections = computed(() =>
    this.bundles().map((bundle) => {
      const members = (bundle.Members ?? []).filter((m) => m.Available);
      const storage = (bundle.Storage ?? []).reduce((sum, s) => sum + s.Needed, 0);
      const parts = [
        `${members.length} ${members.length === 1 ? 'app' : 'apps'}`,
        bundle.Passed ? 'fits this appliance' : 'needs more room',
      ];
      if (storage > 0) {
        parts.push(size(storage));
      }
      return {
        id: bundle.Bundle,
        title: bundle.Title,
        detail: bundle.Detail,
        fact: parts.join(' · '),
        names: members.map((m) => m.Name),
        icons: members
          .map((m) => this.packages().find((p) => p.name === m.Name))
          .filter((p): p is PackageSummary => p !== undefined)
          .slice(0, 4),
      };
    }),
  );
  protected readonly activeCollection = computed(() => this.collections().find((c) => c.id === this.collection()) ?? null);
  /** The collections shelf only shows on the unfiltered front page. */
  protected readonly showShelf = computed(
    () => this.collections().length > 0 && this.view() === 'all' && this.category() === 'all' && this.query().trim() === '',
  );
  protected readonly visible = computed(() => {
    const q = this.query().trim().toLowerCase();
    const members = this.activeCollection()?.names;
    return this.packages().filter(
      (p) =>
        (this.view() === 'all' || (this.view() === 'installed' ? p.installed : p.installed && !!p.update)) &&
        (this.category() === 'all' || categoryGroup(p.category).id === this.category()) &&
        (!members || members.includes(p.name)) &&
        (q === '' || `${p.title} ${p.blurb}`.toLowerCase().includes(q)),
    );
  });
  protected readonly resultsText = computed(() => {
    const n = this.visible().length;
    return `${n} ${n === 1 ? 'app' : 'apps'} shown`;
  });
  protected readonly filtered = computed(
    () => this.view() !== 'all' || this.category() !== 'all' || this.collection() !== null || this.query().trim() !== '',
  );

  protected categoryLabel(category: string): string {
    return categoryGroup(category).label;
  }

  protected pickCollection(id: string): void {
    this.collection.set(this.collection() === id ? null : id);
  }

  protected clearFilters(): void {
    this.query.set('');
    this.view.set('all');
    this.category.set('all');
    this.collection.set(null);
  }

  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);

  ngOnInit(): void {
    this.reload();
  }

  protected reload(): void {
    this.busy.set(true);
    this.api.catalogPackages().subscribe({
      next: (packages) => {
        this.busy.set(false);
        registerPackageTitles(packages);
        this.packages.set(packages);
      },
      error: (failure: HttpErrorResponse) => {
        this.busy.set(false);
        this.error.set(
          failure.status === 0
            ? 'Cannot reach the appliance. Check that homestead-server is running, then reload.'
            : failure.message,
        );
      },
    });
    // Bundle capacity is advisory: a grading failure must not block the
    // catalog list, so it stays silent here and the section stays empty.
    this.api.catalogBundles().subscribe({
      next: (bundles) => this.bundles.set(bundles),
      error: () => this.bundles.set([]),
    });
  }

  /** S324: the setup the card follows stopped, finished or was skipped; a finished one leaves the card. */
  protected onSetupSettled(name: string, status: string): void {
    const setup = status === 'stopped' ? ('stopped' as const) : undefined;
    this.packages.update((all) => all.map((p) => (p.name === name ? { ...p, setup } : p)));
  }
}
