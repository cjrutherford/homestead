import { expect, test as base, type Page } from '@playwright/test';
import { OWNER } from './global-setup';

// Every spec fails on an uncaught page error or a console error.
export const test = base.extend<{ page: Page }>({
  page: async ({ page }, use) => {
    const problems: string[] = [];
    page.on('pageerror', (e) => problems.push(`pageerror: ${e.message}`));
    page.on('console', (m) => {
      // A fresh appliance has no SSO: the login page asks and gets a 404.
      if (m.location().url.endsWith('/api/v1/sso/options')) return;
      if (m.type() === 'error') problems.push(`console.error: ${m.text()} (${m.location().url})`);
    });
    await use(page);
    expect(problems, 'uncaught page errors / console errors').toEqual([]);
  },
});

export { expect };

export async function signInAsOwner(page: Page): Promise<void> {
  await page.goto('/login');
  await page.getByLabel('Username').fill(OWNER.username);
  await page.getByLabel('Password').fill(OWNER.password);
  await page.getByRole('button', { name: 'Log in' }).click();
  // Login always goes to the apps page at /; the owner's has the
  // Administration link (a person's does not).
  await expect(page).toHaveURL(/\/$/);
  await expect(page.getByRole('button', { name: 'Sign out' })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Administration' })).toBeVisible();
}
