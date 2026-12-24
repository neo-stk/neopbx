import { defineConfig } from '@playwright/test';

// The unpacked test build (node build.ts --test) in Chromium against a
// seeded server of the test stack with the simulated Asterisk
// (docs/test-stack.md): E2E_LIVE_URL and E2E_LIVE_SECRETS_DIR.
export default defineConfig({
	testDir: 'e2e',
	timeout: 90_000,
	expect: { timeout: 15_000 },
	fullyParallel: false,
	workers: 1,
	retries: process.env.CI ? 1 : 0,
	reporter: process.env.CI
		? [['list'], ['html', { open: 'never' }], ['../../web-ui/e2e/chance-reporter.ts']]
		: 'list',
	use: { trace: 'retain-on-failure', screenshot: 'only-on-failure' }
});
