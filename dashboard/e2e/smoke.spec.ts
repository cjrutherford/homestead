import { expect, signInAsOwner, test } from './fixtures';

test('owner signs in and lands on the dashboard', async ({ page }) => {
  await signInAsOwner(page);
  await expect(page).not.toHaveURL(/\/login/);
  await expect(page.getByRole('heading', { level: 1 }).first()).toBeVisible();
});

test('apps page renders for the owner', async ({ page }) => {
  await signInAsOwner(page);
  await page.goto('/');
  await expect(page.getByRole('heading', { level: 1 })).toContainText(/Your apps|Hello/);
});

test('catalog lists apps and an app page opens', async ({ page }) => {
  await signInAsOwner(page);
  await page.goto('/admin/catalog');
  await expect(page.getByRole('heading', { level: 1, name: 'Catalog' })).toBeVisible();
  const link = page.locator('a[href*="/admin/catalog/"]').first();
  await expect(link).toBeVisible();
  await link.click();
  await expect(page).toHaveURL(/\/admin\/catalog\/[^/]+$/);
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
});

test('people page renders and says sign-in is not set up yet', async ({ page }) => {
  await signInAsOwner(page);
  await page.goto('/admin/people');
  await expect(page.getByRole('heading', { level: 1, name: 'People' })).toBeVisible();
  // No Authentik on a throwaway appliance: the page says so (the owner is
  // only listed once sign-in is set up, which needs Docker).
  await expect(page.getByRole('heading', { name: 'Sign-in with Authentik is not set up' })).toBeVisible();
});
