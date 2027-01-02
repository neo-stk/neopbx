import { defineConfig } from '@playwright/test';

/**
 * The browser call specs: the web caller in Chromium against a real
 * Asterisk. They run inside the sandbox of the Go harness
 * (neopbx-server/calls/browsercalls), which starts everything and sets:
 *
 *   CALLS_URL       the console in the sandbox, https://<address>:<port> with
 *                   the harness's own certificate
 *   CALLS_CONTROL   the harness's control API (phones, sockets, the engine)
 *   CALLS_USER, CALLS_PASSWORD   the account whose web device the browser uses
 *   CALLS_TONE_HZ   the tone Chromium's fake microphone plays
 *   CALLS_WAV       the WAV file with that tone
 *   CALLS_SITE      a website with live chat widgets (visitor.spec.ts)
 *
 * The projects: chromium runs the specs on the network Asterisk is on;
 * autoplay runs autoplay.spec.ts there with Chromium's own autoplay
 * policy, which the other specs turn off; firefox runs connection.spec.ts
 * and the camera specs in Firefox; relay runs relay.spec.ts on a
 * network of its own, where only the TURN relay reaches Asterisk. The
 * harness runs chromium, autoplay and firefox first, then relay.
 *
 * docs/web-caller.md says how to run them.
 */
const url = process.env.CALLS_URL ?? 'https://localhost:3376';
const wav = process.env.CALLS_WAV ?? '/tmp/calls/tone.wav';

const ownPolicyArgs = [
	// The microphone is a file with one tone; nobody is asked
	'--use-fake-ui-for-media-stream',
	'--use-fake-device-for-media-stream',
	`--use-file-for-fake-audio-capture=${wav}`,
	// Asterisk must see Chromium's address in its ICE candidates,
	// not an mDNS name it cannot resolve
	'--disable-features=WebRtcHideLocalIpsWithMdns'
];
// Audio plays without a click in the window, so a spec need not click
// before every tone it listens for
const args = [...ownPolicyArgs, '--autoplay-policy=no-user-gesture-required'];

export default defineConfig({
	testDir: '.',
	outputDir: '/tmp/calls-results',
	timeout: 120_000,
	expect: { timeout: 20_000 },
	workers: 1,
	fullyParallel: false,
	// As in web-ui/playwright.config.ts; .github/ci/again.py reads the tests
	// that passed on the second try from the list below
	retries: process.env.CI ? 1 : 0,
	reporter: [['list']],
	use: {
		baseURL: url,
		viewport: { width: 1280, height: 900 },
		permissions: ['microphone'],
		ignoreHTTPSErrors: true,
		launchOptions: { args }
	},
	projects: [
		{ name: 'chromium', testIgnore: /(relay|autoplay)\.spec\.ts/, use: { browserName: 'chromium' } },
		{
			name: 'autoplay',
			testMatch: /autoplay\.spec\.ts/,
			use: { browserName: 'chromium', launchOptions: { args: ownPolicyArgs } }
		},
		// How soon a call has sound, and the camera, in the other browser too. Its microphone
		// plays the same tone; it knows no permission of that name
		{
			name: 'firefox',
			testMatch: /(connection|video)\.spec\.ts/,
			use: {
				browserName: 'firefox',
				permissions: [],
				launchOptions: {
					firefoxUserPrefs: {
						'media.navigator.streams.fake': true,
						'media.navigator.permission.disabled': true,
						'media.navigator.audio.fake_frequency': Number(process.env.CALLS_TONE_HZ ?? 2700),
						'media.peerconnection.ice.obfuscate_host_addresses': false,
						'media.autoplay.default': 0
					}
				}
			}
		},
		{ name: 'relay', testMatch: /relay\.spec\.ts/, use: { browserName: 'chromium' } }
	]
});
