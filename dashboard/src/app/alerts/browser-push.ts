import { Injectable } from '@angular/core';
import { PushRegistration } from '../core/api.service';

/** Why this browser cannot turn alerts on, or null when it can. */
export type PushBlock = 'untrusted' | 'home-screen' | 'unsupported' | 'denied' | null;

const WORKER = '/alerts-sw.js';

/** This browser's side of push messages (S569, ADR-071 section 5). */
@Injectable({ providedIn: 'root' })
export class BrowserPush {
  block(): PushBlock {
    if (!window.isSecureContext) {
      return 'untrusted';
    }
    if (!('serviceWorker' in navigator) || !('PushManager' in window) || !('Notification' in window)) {
      // Safari on a phone or tablet has push only for pages on the Home Screen.
      const apple = /iPhone|iPad/.test(navigator.userAgent) || (navigator.userAgent.includes('Macintosh') && navigator.maxTouchPoints > 1);
      return apple ? 'home-screen' : 'unsupported';
    }
    return Notification.permission === 'denied' ? 'denied' : null;
  }

  /** The mark of this browser's push address, or null when it has none. */
  async mark(): Promise<string | null> {
    const sub = await this.current();
    if (!sub) {
      return null;
    }
    const sum = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(sub.endpoint));
    return Array.from(new Uint8Array(sum), (b) => b.toString(16).padStart(2, '0')).join('');
  }

  /** Asks for permission and subscribes. Null when the user said no. */
  async subscribe(key: string): Promise<PushRegistration | null> {
    // First, because browsers show the question only right after a click.
    if ((await Notification.requestPermission()) !== 'granted') {
      return null;
    }
    await navigator.serviceWorker.register(WORKER);
    const worker = await navigator.serviceWorker.ready;
    // An old subscription can belong to another key or another person.
    await (await worker.pushManager.getSubscription())?.unsubscribe();
    const sub = await worker.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: bytes(key) });
    const keys = sub.toJSON().keys ?? {};
    return { name: browserName(navigator.userAgent), endpoint: sub.endpoint, p256dh: keys['p256dh'] ?? '', auth: keys['auth'] ?? '' };
  }

  async unsubscribe(): Promise<void> {
    await (await this.current())?.unsubscribe();
  }

  private async current(): Promise<PushSubscription | null> {
    if (this.block() !== null) {
      return null;
    }
    const worker = await navigator.serviceWorker.getRegistration('/');
    return (await worker?.pushManager.getSubscription()) ?? null;
  }
}

function bytes(key: string): Uint8Array<ArrayBuffer> {
  const raw = atob(key.replace(/-/g, '+').replace(/_/g, '/'));
  return Uint8Array.from(raw, (c) => c.charCodeAt(0));
}

/** A name such as "Firefox on Android", so the list is easy to read. */
export function browserName(agent: string): string {
  const pick = (names: [RegExp, string][], other: string) => names.find(([r]) => r.test(agent))?.[1] ?? other;
  const browser = pick([[/Edg/, 'Edge'], [/Firefox|FxiOS/, 'Firefox'], [/SamsungBrowser/, 'Samsung Internet'], [/Chrome|CriOS/, 'Chrome'], [/Safari|iPhone|iPad/, 'Safari']], 'Browser');
  const system = pick([[/Android/, 'Android'], [/iPhone/, 'iPhone'], [/iPad/, 'iPad'], [/Windows/, 'Windows'], [/Macintosh/, 'Mac'], [/Linux|CrOS/, 'Linux']], '');
  return system ? `${browser} on ${system}` : browser;
}
