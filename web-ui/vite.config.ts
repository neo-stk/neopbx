import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { Agent } from 'node:http';
import { defineConfig } from 'vitest/config';
import { ensureKit } from './vite-plugins/kit.ts';
import { licenses } from './vite-plugins/licenses.ts';
import { mediapipe } from './vite-plugins/mediapipe.ts';
import { withRoutesList } from './vite-plugins/routes.ts';
import { buildVersion } from './vite-plugins/version.ts';

// The shared UI kit (web-ui/kit) is there, at the pinned commit, before anything reads an import
ensureKit();

// Where the console is served from: the root, or the path in NEOPBX_UI_BASE
const base = (process.env.NEOPBX_UI_BASE ?? '') as '' | `/${string}`;
// The Go server (neopbx-server, port 3376) that answers the API, sockets
// and its own addresses in dev
const backend = process.env.NEOPBX_BACKEND ?? 'http://localhost:3376';
// What the server answers at the root: the API, sockets, its own addresses
// (branding, uploaded files) and the boot script. The app's own
// fonts and images come from static/.
const serverPaths = '^/(?:api|ws|css|branding|uploads|console-boot[.]js)(?=[/?]|$)';
// The proxy keeps its connections to the server open and reuses them.
// Without an agent it opens a new connection for every request, and from a
// container through host.docker.internal some of those connects stall for
// 10 to 60 s under load. Idle connections close after 4 s, before a server
// that closes idle connections at 5 s does, so a request never goes out on
// a connection that is being closed.
const backendAgent = new Agent({ keepAlive: true, timeout: 4000 });

export default defineConfig({
	// NEOPBX_KIT=1 keeps the component kit (/kit) in a build, for screenshots and its browser tests
	define: { __NEOPBX_KIT__: JSON.stringify(process.env.NEOPBX_KIT === '1') },
	plugins: [
		// licenses.txt next to the code; fails the build on a license the console may not ship
		licenses(),
		// The files of the meetings' blur are the ones pinned, and report nothing to Google
		mediapipe(import.meta.dirname),
		sveltekit({
			// routes.json beside index.html: the server answers addresses no page has with 404
			adapter: withRoutesList(
				adapter({
					pages: 'build',
					assets: 'build',
					fallback: 'index.html',
					precompress: true,
					strict: true
				}),
				'build'
			),
			paths: { base, relative: false },
			appDir: '_ui',
			csp: {
				mode: 'hash',
				directives: {
					'default-src': ['self'],
					'script-src': ['self'],
					// Scripts are hash-only. Styles may be inline: SvelteKit's route
					// announcer and computed geometry (style:width) use style attributes.
					// All outside data renders as text, so nothing can inject markup to
					// abuse this.
					'style-src': ['self', 'unsafe-inline'],
					'img-src': ['self', 'data:', 'blob:'],
					'font-src': ['self'],
					'connect-src': ['self'],
					'media-src': ['self', 'blob:'],
					'worker-src': ['self', 'blob:'],
					'frame-src': ['none'],
					'object-src': ['none'],
					'base-uri': ['self'],
					'form-action': ['self']
				}
			},
			// The same sources give the same build (vite-plugins/version.ts)
			version: {
				name: buildVersion(import.meta.dirname, [base, process.env.NEOPBX_KIT ?? '']),
				pollInterval: 0
			},
			// The web caller registers its service worker itself (lib/webcaller/install.svelte.ts)
			serviceWorker: { register: false },
			compilerOptions: { runes: true }
		})
	],
	worker: { format: 'es', plugins: () => [mediapipe(import.meta.dirname)] },
	// Prepared for dev, it would miss the plugin above
	optimizeDeps: { exclude: ['@mediapipe/tasks-vision'] },
	server: {
		port: 5173,
		strictPort: true,
		proxy: {
			// Under another base, everything outside it goes to the server
			[base === '' ? serverPaths : `^/(?!${base.slice(1)}(/|$))`]: {
				target: backend,
				changeOrigin: false,
				ws: true,
				agent: backendAgent
			}
		}
	},
	build: {
		target: 'es2022',
		cssMinify: true,
		reportCompressedSize: true,
		rolldownOptions: {
			output: {
				// Fewer files on first load: over HTTP/1.1 a browser fetches six at a
				// time. "runtime" is Svelte and valibot, "core" the shell, components,
				// state and API client every page uses. Parts that load on demand stay
				// out (chart, QR), and so does each page's own code.
				// A group also takes in what its modules import, which here includes
				// SvelteKit's runtime. "boot" keeps the two modules SvelteKit's start
				// and app entries need (Vite's preload helper and SvelteKit's payload)
				// in a chunk of their own: if they sat in "core", the entries would
				// load core, and with it `version = payload.version` in $app/env,
				// before SvelteKit has set the payload. The version would never match
				// and every not-found page would reload forever.
				codeSplitting: {
					groups: [
						{
							name: 'boot',
							test: /(\0vite\/preload-helper\.js|@sveltejs[\\/]kit[\\/]src[\\/]runtime[\\/]client[\\/]payload\.js)$/,
							priority: 4
						},
						{
							name: 'runtime',
							test: /node_modules[\\/](svelte|esm-env|devalue|clsx|valibot)[\\/]/,
							priority: 3
						},
						{
							name: 'core',
							test: (id) =>
								/src[\\/]lib[\\/]((ui|state|shell|i18n|util)[\\/]|nav\.ts|api[\\/](client|console)\.ts)/.test(
									id
								) && !/[\\/](Chart\.svelte|QR\.svelte)/.test(id),
							priority: 2
						}
					]
				}
			}
		}
	},
	test: {
		include: ['tests/unit/**/*.test.ts', 'src/**/*.test.ts'],
		environment: 'jsdom',
		globals: true,
		setupFiles: ['tests/unit/setup.ts'],
		restoreMocks: true,
		// The settings pages render 40-odd parts: 2 s alone, three times that
		// on a loaded machine. A test that hangs still ends, just later.
		testTimeout: 20_000,
		hookTimeout: 30_000,
		// In CI a failed test runs once more, at once; when it passes then, it goes
		// on the list "Tests that fail by chance" (docs/flaky-tests.md)
		retry: process.env.CI ? 1 : 0,
		reporters: process.env.CI ? ['default', 'github-actions', './tests/chance-reporter.ts'] : ['default']
	},
	resolve: {
		// One Svelte for the console and the kit, also if the kit got a node_modules of its own
		dedupe: ['svelte', '@sveltejs/kit'],
		...(process.env.VITEST ? { conditions: ['browser'] } : {})
	}
});
