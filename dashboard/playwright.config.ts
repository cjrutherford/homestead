import { defineConfig, devices } from '@playwright/test';

// S536: browser smoke test of the real embedded dashboard against a real,
// throwaway homestead-server. e2e/global-setup.ts starts the prebuilt binary
// (HOMESTEAD_E2E_SERVER) with temp dirs on a loopback port; `make
// dashboard-e2e` builds it first.
const port = process.env['HOMESTEAD_E2E_PORT'] ?? '18480';

export default defineConfig({
  testDir: './e2e',
  outputDir: './test-results',
  reporter: [['list'], ['html', { open: 'never', outputFolder: 'playwright-report' }]],
  fullyParallel: false,
  workers: 1,
  retries: 0,
  timeout: 30_000,
  expect: { timeout: 10_000 },
  globalSetup: './e2e/global-setup.ts',
  use: {
    baseURL: `http://127.0.0.1:${port}`,
    trace: 'retain-on-failure',
    launchOptions: process.env['PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH']
      ? { executablePath: process.env['PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH'] }
      : {},
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
});
