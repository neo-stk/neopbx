import { defineConfig, devices } from '@playwright/test';

/**
 * End-to-end tests against a running console. NEOPBX_URL is the console's
 * origin; the app is at its root, or under NEOPBX_UI_BASE for a build made
 * for another base. The e2e accounts share one password (see e2e/roles.ts):
 * E2E_PASSWORD_FILE names a file that holds it, or E2E_PASSWORD has it.
 *
 * NEOPBX_FIXTURES=1 runs against the fixture server instead
 * (e2e/fixture-server.ts): the build in build/ with the server's answers
 * taken from tests/fixtures. Build with NEOPBX_KIT=1 first to keep /kit.
 */
const fixtures = process.env.NEOPBX_FIXTURES === '1';
const fixturePort = Number(process.env.NEOPBX_FIXTURE_PORT ?? 4173);

export default defineConfig({
	testDir: 'e2e',
	// The browser call specs need Asterisk and run in their own harness (e2e/calls)
	testIgnore: ['calls/**'],
	timeout: 30_000,
	expect: { timeout: 5_000 },
	fullyParallel: true,
	workers: process.env.CI ? 2 : 3,
	// In CI .github/ci/again.py runs the file of a failed test once more, on
	// servers put back to their seed (docs/flaky-tests.md). A repeat here would
	// meet what the first try left on the server.
	retries: 0,
	reporter: [['list'], ['json', { outputFile: 'test-results/e2e.json' }], ['./e2e/chance-reporter.ts']],
	globalSetup: './e2e/global-setup.ts',
	webServer: fixtures
		? {
				command: `node e2e/fixture-server.ts ${fixturePort}`,
				url: `http://localhost:${fixturePort}/api/health`,
				reuseExistingServer: false
			}
		: undefined,
	use: {
		baseURL: fixtures
			? `http://localhost:${fixturePort}`
			: (process.env.NEOPBX_URL ?? 'http://localhost:3376'),
		// CI keeps no trace, as it holds the sign-ins, and recording one for every
		// test takes a sixth of the time
		trace: process.env.CI ? 'off' : 'retain-on-failure',
		screenshot: 'only-on-failure'
	},
	projects: [
		{ name: 'chromium', use: { ...devices['Desktop Chrome'], viewport: { width: 1440, height: 900 } } },
		{
			name: 'firefox',
			testMatch:
				/(shell\/(caller-shell|rate-limited)|webcaller\/app|people\/people(-stack)?|incoming\/incoming|officehours\/office-hours|supervisor\/(supervisor|live)|call-pages\/(live|calllog)|home\/home|settings\/unified|lines\/lines|livechat\/(caller-chat|visitor-files))\.spec\.ts$/,
			use: { ...devices['Desktop Firefox'], viewport: { width: 1440, height: 900 } }
		}
	]
});
