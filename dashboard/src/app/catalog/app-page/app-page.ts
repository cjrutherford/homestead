import { Component, computed, DestroyRef, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { HttpErrorResponse } from '@angular/common/http';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { forkJoin } from 'rxjs';
import {
  ApiService,
  AppSecret,
  CatalogManifest,
  PackageSummary,
  RevealedSecret,
  WorksWith,
} from '../../core/api.service';
import { registerPackageTitles } from '../../core/operation-labels';
import { StateMessage } from '../../state/state-message';
import { AppIcon } from '../../ui/app-icon';
import { Dialog } from '../../ui/dialog';
import { Loading } from '../../ui/loading';
import { OperationProgress } from '../../ui/operation-progress';
import { appRoutes } from '../app-routes';
import { AppMove } from '../app-move';
import { AppPublic } from '../app-public';
import { AppSetup } from '../app-setup';
import { AppSignIn } from '../app-sign-in';
import { categoryGroup } from '../categories';
import { InstallDrafts } from '../install-drafts';
import { ReadLinks } from '../read-links';
import { UninstallApp } from '../uninstall-app';
import { memory, size } from '../wizard-model';

interface ConfigRow {
  service: string;
  key: string;
  value: string;
}

export type AppTab = 'overview' | 'access' | 'settings' | 'secrets' | 'advanced';

export const APP_TABS: readonly { id: AppTab; label: string }[] = [
  { id: 'overview', label: 'Overview' },
  { id: 'access', label: 'Access' },
  { id: 'settings', label: 'Settings' },
  { id: 'secrets', label: 'Secrets' },
  { id: 'advanced', label: 'Advanced' },
];

/** The text shown first, and the rest behind a More disclosure. */
export function splitDescription(text: string): { lead: string; more: string } {
  const clean = text.trim().replace(/[ \t]*\n[ \t]*/g, '\n');
  if (clean === '') {
    return { lead: '', more: '' };
  }
  const paragraphs = clean.split(/\n{2,}/);
  if (paragraphs.length > 1) {
    return { lead: paragraphs[0].replace(/\n/g, ' '), more: paragraphs.slice(1).join('\n\n') };
  }
  const flat = clean.replace(/\n/g, ' ');
  const sentences = flat.match(/[^.!?]+[.!?]+(?:\s+|$)/g) ?? [flat];
  let lead = '';
  for (const sentence of sentences) {
    if (lead !== '' && (lead + sentence).length > 220) {
      break;
    }
    lead += sentence;
  }
  return { lead: lead.trim(), more: flat.slice(lead.length).trim() };
}

/**
 * One catalog app's page (S526): a hero with the primary action, a few facts,
 * the manifest description and, for an installed app, the management sections
 * the catalog's Manage panel used to hold, grouped into tabs. Works for any
 * app, installed or not.
 */
@Component({
  imports: [OperationProgress, Loading, StateMessage, RouterLink, UninstallApp, AppSignIn, AppPublic, ReadLinks, AppMove, AppSetup, Dialog, AppIcon],
  selector: 'app-app-page',
  templateUrl: './app-page.html',
})
export class AppPage {
  private readonly api = inject(ApiService);
  private readonly drafts = inject(InstallDrafts);
  protected readonly route = inject(ActivatedRoute);
  private readonly destroyRef = inject(DestroyRef);

  protected readonly tabs = APP_TABS;
  protected readonly name = signal('');
  protected readonly manifest = signal<CatalogManifest | null>(null);
  protected readonly summary = signal<PackageSummary | null>(null);
  protected readonly loading = signal(true);
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);
  protected readonly tab = signal<AppTab>('overview');
  /** Counts finished moves, so the Public address section reads the new route. */
  protected readonly moves = signal(0);
  protected readonly operationId = signal<number | null>(null);
  protected readonly localNames = signal<string[]>([]);

  protected readonly configRows = signal<ConfigRow[]>([]);
  protected readonly unsetRows = signal<ConfigRow[]>([]);
  protected readonly appSecrets = signal<AppSecret[]>([]);
  protected readonly secretValues = signal<Record<string, string>>({});
  protected readonly skipVerify = signal(false);
  protected readonly force = signal(false);
  protected readonly secretNotice = signal<string | null>(null);
  protected readonly confirmingReveal = signal<string | null>(null);
  protected readonly revealed = signal<RevealedSecret | null>(null);

  protected readonly installed = computed(() => this.summary()?.installed === true);
  /** S529: the last recorded update check found a newer version of this installed app. */
  protected readonly update = computed(() => (this.installed() ? (this.summary()?.update ?? null) : null));
  /** The owner started an install here and has not finished with its wizard. */
  protected readonly settingUp = computed(() => this.drafts.get(this.name())?.installOperation != null);
  protected readonly category = computed(() => categoryGroup(this.manifest()?.Category ?? '').label);
  protected readonly description = computed(() => splitDescription(this.manifest()?.Description ?? ''));
  /** The address Open goes to: the .local name when there is one (S524). */
  protected readonly openName = computed(() => {
    const names = this.localNames();
    return names.find((n) => n.split('/')[0].endsWith('.local')) ?? names[0] ?? null;
  });

  /** Only what the manifest and the appliance say; a fact with no source is left out. */
  protected readonly facts = computed(() => {
    const m = this.manifest();
    if (m === null) {
      return [];
    }
    const need: string[] = [];
    if (m.Requirements?.MemoryMB > 0) {
      need.push(`${memory(m.Requirements.MemoryMB)} memory`);
    }
    const bytes = (m.Requirements?.Storage ?? []).reduce((sum, s) => sum + s.MinBytes, 0);
    if (bytes > 1) {
      need.push(`${size(bytes)} storage`);
    }
    const sso = m.SSO;
    // Only a sign-in the manifest states: an adapter, or none at all.
    const signIn = sso?.oidc ? 'Authentik' : !sso?.Class || sso.Class === 'unsupported' ? 'The app’s own' : null;
    const recommended = m.Exposure?.Endpoints?.[0]?.Recommended;
    const access =
      this.installed() && this.openName()
        ? this.openName()!
        : recommended === 'overlay'
          ? 'Overlay network'
          : recommended === 'public'
            ? 'Public'
            : 'Your network';
    const facts = [{ label: 'Version', value: m.Version }];
    const ready = this.update();
    if (ready) {
      facts.push({ label: 'Update', value: ready.version ? `Update ready (${ready.version})` : 'Update ready' });
    }
    if (need.length > 0) {
      facts.push({ label: 'Needs', value: need.join(' · ') });
    }
    if (signIn !== null) {
      facts.push({ label: 'Sign-in', value: signIn });
    }
    facts.push({ label: this.installed() && this.openName() ? 'Reach it at' : 'Access', value: access });
    return facts;
  });

  constructor() {
    this.route.paramMap.pipe(takeUntilDestroyed(this.destroyRef)).subscribe((params) => {
      const name = params.get('name') ?? '';
      this.name.set(name);
      this.load(name);
    });
  }

  protected reload(): void {
    this.load(this.name());
  }

  private load(name: string): void {
    this.loading.set(true);
    this.error.set(null);
    this.manifest.set(null);
    this.summary.set(null);
    this.operationId.set(null);
    this.tab.set('overview');
    this.localNames.set([]);
    this.appSecrets.set([]);
    this.secretValues.set({});
    this.revealed.set(null);
    this.confirmingReveal.set(null);
    this.secretNotice.set(null);
    forkJoin([this.api.catalogPackage(name), this.api.catalogPackages()]).subscribe({
      next: ([manifest, packages]) => {
        this.loading.set(false);
        registerPackageTitles(packages);
        this.manifest.set(manifest);
        this.summary.set(packages.find((p) => p.name === name) ?? null);
        this.configRows.set([{ service: manifest.Services[0]?.Name ?? '', key: '', value: '' }]);
        this.unsetRows.set([]);
        if (this.installed()) {
          this.loadInstalled(manifest);
        }
      },
      error: (failure: HttpErrorResponse) => {
        this.loading.set(false);
        this.error.set(
          failure.status === 404
            ? 'This app is not in the catalog.'
            : failure.status === 0
              ? 'Cannot reach the appliance. Check that homestead-server is running, then reload.'
              : failure.message,
        );
      },
    });
  }

  private loadInstalled(manifest: CatalogManifest): void {
    // Names are a convenience here: a failed read leaves them out.
    forkJoin([this.api.edgeRoutes(), this.api.names()]).subscribe({
      next: ([table, names]) => {
        const hosts = new Set(appRoutes(manifest, table.routes ?? []).map((route) => route.Host));
        this.localNames.set(names.apps.filter((app) => hosts.has(app.host)).flatMap((app) => app.names));
      },
      error: () => this.localNames.set([]),
    });
    this.loadSecrets(manifest);
  }

  private loadSecrets(manifest: CatalogManifest): void {
    if ((manifest.Secrets ?? []).length > 0) {
      this.api.appSecrets(manifest.Name).subscribe({
        next: (secrets) => this.appSecrets.set(secrets),
        error: (failure: HttpErrorResponse) => this.error.set(failure.message),
      });
    }
  }

  /** WAI-ARIA tabs: arrows, Home and End move focus and selection. */
  protected onTabKey(event: KeyboardEvent): void {
    const index = this.tabs.findIndex((t) => t.id === this.tab());
    let next = index;
    switch (event.key) {
      case 'ArrowRight':
        next = (index + 1) % this.tabs.length;
        break;
      case 'ArrowLeft':
        next = (index - 1 + this.tabs.length) % this.tabs.length;
        break;
      case 'Home':
        next = 0;
        break;
      case 'End':
        next = this.tabs.length - 1;
        break;
      default:
        return;
    }
    event.preventDefault();
    this.selectTab(this.tabs[next].id, true);
  }

  protected selectTab(id: AppTab, focus = false): void {
    this.tab.set(id);
    if (focus) {
      setTimeout(() => document.getElementById(`tab-${id}`)?.focus());
    }
  }

  protected worksByLevel(works: WorksWith[] | undefined): { level: string; works: WorksWith[] }[] {
    const groups: { level: string; works: WorksWith[] }[] = [];
    for (const level of ['L1', 'L2', 'L3', 'L4']) {
      const members = (works ?? []).filter((work) => work.Level === level);
      if (members.length > 0) {
        groups.push({ level, works: members });
      }
    }
    return groups;
  }

  protected onMoved(): void {
    this.moves.update((n) => n + 1);
    this.reload();
  }

  /** S324: the setup this page follows stopped, finished or was skipped. */
  protected onSetupSettled(status: string): void {
    const setup = status === 'stopped' ? ('stopped' as const) : undefined;
    this.summary.update((s) => (s ? { ...s, setup } : s));
  }

  protected onUninstalled(): void {
    this.reload();
  }

  patchConfigRow(index: number, patch: Partial<ConfigRow>): void {
    this.configRows.update((rows) => rows.map((entry, position) => (position === index ? { ...entry, ...patch } : entry)));
  }

  patchUnsetRow(index: number, patch: Partial<ConfigRow>): void {
    this.unsetRows.update((rows) => rows.map((entry, position) => (position === index ? { ...entry, ...patch } : entry)));
  }

  addConfigRow(unset: boolean): void {
    const row = { service: this.manifest()?.Services[0]?.Name ?? '', key: '', value: '' };
    if (unset) {
      this.unsetRows.update((rows) => [...rows, row]);
    } else {
      this.configRows.update((rows) => [...rows, row]);
    }
  }

  applyConfig(): void {
    const manifest = this.manifest();
    if (manifest === null) {
      return;
    }
    const byService = new Map<string, { Set: Record<string, string>; Unset: string[] }>();
    for (const row of this.configRows()) {
      if (row.service.trim() === '' || row.key.trim() === '') {
        continue;
      }
      const entry = byService.get(row.service) ?? { Set: {}, Unset: [] };
      entry.Set[row.key.trim()] = row.value;
      byService.set(row.service, entry);
    }
    for (const row of this.unsetRows()) {
      if (row.service.trim() === '' || row.key.trim() === '') {
        continue;
      }
      const entry = byService.get(row.service) ?? { Set: {}, Unset: [] };
      entry.Unset.push(row.key.trim());
      byService.set(row.service, entry);
    }
    const changes = [...byService.entries()].map(([Service, entry]) => ({ Service, ...entry }));
    this.start(this.api.configurePackage(manifest.Name, changes));
  }

  private start(call: ReturnType<ApiService['configurePackage']>): void {
    this.busy.set(true);
    this.error.set(null);
    call.subscribe({
      next: ({ id }) => {
        this.busy.set(false);
        this.operationId.set(id);
      },
      error: (failure: HttpErrorResponse) => {
        this.busy.set(false);
        this.error.set(failure.error ?? failure.message);
      },
    });
  }

  patchSecretValue(name: string, value: string): void {
    this.secretValues.update((values) => ({ ...values, [name]: value }));
  }

  /** Registers the owner-supplied existing value (installs that predate S266). */
  registerSecret(secret: string): void {
    const manifest = this.manifest();
    const value = this.secretValues()[secret] ?? '';
    if (manifest === null || value === '') {
      return;
    }
    this.busy.set(true);
    this.error.set(null);
    this.api.registerAppSecret(manifest.Name, secret, value, this.skipVerify(), this.force()).subscribe({
      next: () => {
        this.busy.set(false);
        this.secretValues.update((values) => ({ ...values, [secret]: '' }));
        this.secretNotice.set(`Registered ${secret}.`);
        this.api.appSecrets(manifest.Name).subscribe((secrets) => this.appSecrets.set(secrets));
      },
      error: (failure: HttpErrorResponse) => {
        this.busy.set(false);
        this.error.set(failure.error ?? failure.message);
      },
    });
  }

  /** Asks before showing a credential meant for the owner (S312). */
  askReveal(secret: string): void {
    this.revealed.set(null);
    this.confirmingReveal.set(secret);
  }

  cancelReveal(): void {
    this.confirmingReveal.set(null);
  }

  confirmReveal(): void {
    const manifest = this.manifest();
    const secret = this.confirmingReveal();
    if (manifest === null || secret === null) {
      return;
    }
    this.busy.set(true);
    this.error.set(null);
    this.api.revealAppSecret(manifest.Name, secret).subscribe({
      next: (shown) => {
        this.busy.set(false);
        this.confirmingReveal.set(null);
        this.revealed.set(shown);
      },
      error: (failure: HttpErrorResponse) => {
        this.busy.set(false);
        this.confirmingReveal.set(null);
        this.error.set(failure.error ?? failure.message);
      },
    });
  }

  hideRevealed(): void {
    this.revealed.set(null);
  }

  rotateSecret(secret: string): void {
    const manifest = this.manifest();
    if (manifest !== null) {
      this.start(this.api.configurePackage(manifest.Name, [], [secret]));
    }
  }

  /** True when an installed stack predates S266 and has no secret wiring. */
  protected canAdopt(): boolean {
    const secrets = this.appSecrets();
    return secrets.length > 0 && secrets[0].installed && !secrets[0].wired;
  }

  adoptSecrets(): void {
    const manifest = this.manifest();
    if (manifest !== null) {
      this.start(this.api.adoptSecrets(manifest.Name));
    }
  }
}
