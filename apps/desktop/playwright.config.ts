import { defineConfig } from '@playwright/test';

// The app from dist/ (node build.ts) in Electron against a seeded server of
// the test stack (docs/test-stack.md): NEOPBX_URL and E2E_SECRETS_DIR. On
// Linux without a display, run it under xvfb-run.
export default defineConfig({
	testDir: 'e2e',
	timeout: 120_000,
	expect: { timeout: 15_000 },
	workers: 1,
	retries: process.env.CI ? 1 : 0,
	reporter: process.env.CI
		? [['list'], ['html', { open: 'never' }], ['../../web-ui/e2e/chance-reporter.ts']]
		: 'list',
	use: { trace: 'retain-on-failure', screenshot: 'only-on-failure' }
});
