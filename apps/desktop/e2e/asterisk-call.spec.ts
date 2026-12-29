/**
 * Real call inside two Electron desktop app instances through a real Asterisk
 * and seeded NeoPBX server (issue #527, docs/test-stack.md).
 *
 * Instance A signs in as e2e_owner (extension 200, 2700 Hz fake mic) and
 * Instance B signs in as e2e_receptionist (extension 202, 1700 Hz fake mic).
 * A dials 202 while B is hidden in the tray; B's incoming call window answers
 * through the desktop bridge, bringing B forward; both verify two-way audio
 * by frequency (Goertzel filter on 20 ms blocks), mute/silence and hangup.
 *
 * Runs against a server started with a real Asterisk:
 *   node build.ts
 *   DESKTOP_CALL_URL=http://127.0.0.1:<port> DESKTOP_CALL_SECRETS_DIR=<dir> \
 *     xvfb-run -a npx playwright test e2e/asterisk-call.spec.ts
 */
import { _electron as electron, expect, test, type ElectronApplication, type Page } from '@playwright/test';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const appDir = path.resolve(here, '..');
const server = process.env.DESKTOP_CALL_URL ?? '';
const secrets = process.env.DESKTOP_CALL_SECRETS_DIR ?? '';

test.skip(!server || !secrets, 'needs DESKTOP_CALL_URL and DESKTOP_CALL_SECRETS_DIR (a server with a real Asterisk)');
test.describe.configure({ mode: 'serial' });

const TONES = [1550, 1700, 1900, 2000, 2200, 2500, 2700, 2800];
const CALLER_TONE = 2700;
const CALLEE_TONE = 1700;

interface Block {
	db: number;
	share: Record<string, number>;
}

/** Writes a 48 kHz 16-bit mono PCM sine-wave WAV for Chromium's fake microphone. */
function writeToneWav(filePath: string, hz: number, seconds = 2): void {
	const rate = 48_000;
	const n = Math.round(rate * seconds);
	const buf = Buffer.alloc(44 + 2 * n);
	buf.write('RIFF', 0, 'ascii');
	buf.writeUInt32LE(36 + 2 * n, 4);
	buf.write('WAVEfmt ', 8, 'ascii');
	buf.writeUInt32LE(16, 16);
	buf.writeUInt16LE(1, 20);
	buf.writeUInt16LE(1, 22);
	buf.writeUInt32LE(rate, 24);
	buf.writeUInt32LE(rate * 2, 28);
	buf.writeUInt16LE(2, 32);
	buf.writeUInt16LE(16, 34);
	buf.write('data', 36, 'ascii');
	buf.writeUInt32LE(2 * n, 40);
	const amp = 0.25 * 32767;
	for (let i = 0; i < n; i++) {
		const v = Math.round(amp * Math.sin((2 * Math.PI * hz * i) / rate));
		buf.writeInt16LE(v, 44 + 2 * i);
	}
	fs.writeFileSync(filePath, buf);
}

function cleanElectronEnv(): Record<string, string> {
	const env: Record<string, string> = {};
	for (const [k, v] of Object.entries(process.env)) {
		if (v !== undefined && k !== 'ELECTRON_RUN_AS_NODE') env[k] = v;
	}
	env.LANG = 'en_US.UTF-8';
	env.LANGUAGE = 'en';
	return env;
}

function createProfile(dir: string, origin: string, id: string, name: string): void {
	fs.writeFileSync(
		path.join(dir, 'settings.json'),
		JSON.stringify({
			version: 2,
			sealed: false,
			systems: [{ id, name, origin, partition: `persist:sys-${id}` }],
			activeSystemId: id,
			defaultLinkSystemId: '',
			launchAtLogin: false,
			protocols: false,
			confirmLinks: true,
			hotkeys: { dial: '', answer: '', hangup: '' },
			callPage: '',
			callPageTrigger: 'answered',
			windowBounds: {}
		})
	);
}

async function launchDesktop(profileDir: string, wavPath: string): Promise<ElectronApplication> {
	return electron.launch({
		args: [
			appDir,
			`--profile=${profileDir}`,
			'--use-fake-device-for-media-stream',
			`--use-file-for-fake-audio-capture=${wavPath}`,
			'--autoplay-policy=no-user-gesture-required',
			'--disable-features=WebRtcHideLocalIpsWithMdns',
			'--lang=en-US'
		],
		env: cleanElectronEnv()
	});
}

async function signInAndRegister(page: Page, username: string, password: string, label: string): Promise<void> {
	page.on('console', (m) => {
		if (m.type() === 'error') console.warn(`${label} console.error: ${m.text()}`);
	});
	page.on('pageerror', (e) => console.warn(`${label} pageerror: ${e.message}`));
	await page.waitForURL(/\/login/);
	// Without echo cancellation (Settings, Sound). Both apps send a steady tone at
	// once and have no loudspeaker the other could echo from: the canceller then
	// often takes the far tone for an echo and turns the microphone down, for the
	// whole call or its first seconds (#785). Speech loses little of that and only
	// while both talk; a test tone is lost, and this test is about the way it goes.
	await page.evaluate(() => localStorage.setItem('neopbx_echo_cancellation', 'off'));
	await page.getByLabel('Username').fill(username);
	await page.getByLabel('Password', { exact: false }).first().fill(password);
	await page.getByRole('button', { name: 'Sign in', exact: true }).click();
	await page.waitForURL(/\/phone/);
	await expect(page.getByRole('heading', { level: 1, name: 'Test your audio' })).toBeVisible();
	await page.getByRole('button', { name: 'Start' }).click();
	await expect(page.getByRole('combobox', { name: 'Name or number' })).toBeVisible();
	await expect
		.poll(
			() =>
				page.evaluate(() => {
					const w = window as unknown as {
						neopbxWebCaller?: { snapshot: { registration: string; error: string | null } };
					};
					const snap = w.neopbxWebCaller?.snapshot;
					if (!snap) return 'no-kit';
					return snap.error && snap.registration !== 'registered'
						? `${snap.registration} (${snap.error})`
						: snap.registration;
				}),
			{ timeout: 30_000, message: `${label} registers with Asterisk` }
		)
		.toBe('registered');
}

async function newestCallId(page: Page): Promise<string> {
	let id = '';
	await expect
		.poll(
			async () =>
				(id = await page.evaluate(() => {
					const w = window as unknown as { neopbxWebCaller: { snapshot: { calls: { id: string }[] } } };
					const list = w.neopbxWebCaller.snapshot.calls;
					return list[list.length - 1]?.id ?? '';
				})),
			{ timeout: 25_000, message: 'a call appears in the web caller' }
		)
		.not.toBe('');
	return id;
}

async function expectCallState(page: Page, callId: string, state: string): Promise<void> {
	await expect
		.poll(
			() =>
				page.evaluate((cid) => {
					const w = window as unknown as {
						neopbxWebCaller: { snapshot: { calls: { id: string; state: string }[] } };
					};
					return w.neopbxWebCaller.snapshot.calls.find((c) => c.id === cid)?.state ?? 'gone';
				}, callId),
			{ timeout: 25_000, message: `call ${callId} reaches ${state}` }
		)
		.toBe(state);
}

/** Taps received call audio into 20 ms Goertzel blocks, matching web-ui/e2e/calls/harness.ts. */
async function tapAudio(page: Page, callId: string): Promise<void> {
	await page.evaluate(
		([cid, tones]) => {
			const w = window as unknown as {
				neopbxWebCaller: { phone: { connection(id: string): RTCPeerConnection | null } };
				__desktopTaps?: Record<string, { blocks: Array<{ db: number; share: Record<string, number> }> }>;
			};
			w.__desktopTaps ??= {};
			if (w.__desktopTaps[cid]) return;
			const pc = w.neopbxWebCaller.phone.connection(cid);
			if (!pc) throw new Error('no RTCPeerConnection for ' + cid);
			const tracks = pc
				.getReceivers()
				.map((r) => r.track)
				.filter((tr) => tr.kind === 'audio');
			const ctx = new AudioContext();
			const src = ctx.createMediaStreamSource(new MediaStream(tracks));
			const proc = ctx.createScriptProcessor(1024, 1, 1);
			const rate = ctx.sampleRate;
			const n = Math.round(rate / 50);
			const pending: number[] = [];
			const tap = { blocks: [] as Array<{ db: number; share: Record<string, number> }> };
			w.__desktopTaps[cid] = tap;
			const power = (x: number[], hz: number) => {
				const k = 2 * Math.cos((2 * Math.PI * hz) / rate);
				let s1 = 0;
				let s2 = 0;
				for (const v of x) {
					const s0 = v + k * s1 - s2;
					s2 = s1;
					s1 = s0;
				}
				return s1 * s1 + s2 * s2 - k * s1 * s2;
			};
			proc.onaudioprocess = (ev) => {
				const d = ev.inputBuffer.getChannelData(0);
				for (const v of d) pending.push(v);
				while (pending.length >= n) {
					const x = pending.splice(0, n);
					let sq = 0;
					for (const v of x) sq += v * v;
					const db = sq > 0 ? 10 * Math.log10((sq / n) * 2) : -200;
					const share: Record<string, number> = {};
					for (const hz of tones as number[]) share[hz] = sq > 0 ? (2 * power(x, hz)) / (n * sq) : 0;
					tap.blocks.push({ db, share });
					if (tap.blocks.length > 50) tap.blocks.shift();
				}
			};
			src.connect(proc);
			proc.connect(ctx.destination);
			void ctx.resume();
		},
		[callId, TONES] as const
	);
}

/**
 * The call's connection and what WebRTC counted for it: packets in and the
 * share of received audio the jitter buffer had to make up (concealed), and
 * what this side's microphone gave and sent. A failed audio check names both
 * sides, so it says whether the sender's microphone, the network or the
 * receiver lost the tone.
 */
async function describeConnection(page: Page, callId: string): Promise<string> {
	return page.evaluate(async (cid) => {
		const w = window as unknown as {
			neopbxWebCaller: { phone: { connection(id: string): RTCPeerConnection | null } };
		};
		const pc = w.neopbxWebCaller.phone.connection(cid);
		if (!pc) return 'no connection';
		let inbound = 'no inbound audio';
		let outbound = 'no outbound audio';
		let mic = 'no microphone';
		(await pc.getStats()).forEach((s: Record<string, unknown> & { type: string; kind?: string }) => {
			const n = (k: string) => Number(s[k] ?? 0);
			if (s.type === 'inbound-rtp' && s.kind === 'audio') {
				const total = n('totalSamplesReceived');
				const concealed = total > 0 ? Math.round((100 * n('concealedSamples')) / total) : 0;
				inbound = `in ${n('packetsReceived')} packets, ${n('packetsLost')} lost, ${concealed}% concealed, level ${n('audioLevel').toFixed(3)}`;
			}
			if (s.type === 'outbound-rtp' && s.kind === 'audio') outbound = `out ${n('packetsSent')} packets`;
			if (s.type === 'media-source' && s.kind === 'audio')
				mic = `microphone level ${n('audioLevel').toFixed(3)}`;
		});
		return `connection=${pc.connectionState}, ice=${pc.iceConnectionState}, ${inbound}, ${outbound}, ${mic}`;
	}, callId);
}

/** The other side of a call, described when a check on this side fails */
type FarSide = { page: Page; callId: string; label: string };

async function waitAudioCondition(
	page: Page,
	callId: string,
	label: string,
	check: (blocks: Block[]) => boolean,
	far?: FarSide,
	windowBlocks = 10
): Promise<void> {
	const deadline = Date.now() + 25_000;
	for (;;) {
		await tapAudio(page, callId);
		const blocks = (await page.evaluate(
			([cid, count]) => {
				const w = window as unknown as { __desktopTaps: Record<string, { blocks: unknown[] }> };
				return w.__desktopTaps[cid as string]!.blocks.slice(-(count as number));
			},
			[callId, windowBlocks] as const
		)) as Block[];
		if (blocks.length >= windowBlocks && check(blocks)) return;
		if (Date.now() > deadline) {
			const last = blocks[blocks.length - 1];
			const summary = last
				? `${last.db.toFixed(0)} dBFS, tones=${JSON.stringify(last.share)}`
				: 'no audio blocks';
			const farSide = far ? `; ${far.label}: ${await describeConnection(far.page, far.callId)}` : '';
			throw new Error(`${label} failed (${summary}; ${await describeConnection(page, callId)}${farSide})`);
		}
		await page.waitForTimeout(100);
	}
}

async function hearsOnlyTone(
	page: Page,
	callId: string,
	hz: number,
	label: string,
	far?: FarSide
): Promise<void> {
	await waitAudioCondition(
		page,
		callId,
		`${label} hears ${hz} Hz`,
		(bs) =>
			bs.every((b) => (b.share[hz] ?? 0) >= 0.8 && TONES.every((o) => o === hz || (b.share[o] ?? 0) <= 0.05)),
		far
	);
}

async function hearsSilence(page: Page, callId: string, label: string): Promise<void> {
	await waitAudioCondition(page, callId, `${label} hears silence`, (bs) => bs.every((b) => b.db < -47));
}

let workDir = '';
let callerApp: ElectronApplication;
let calleeApp: ElectronApplication;
let callerPage: Page;
let calleePage: Page;

test.beforeAll(async () => {
	expect(fs.existsSync(path.join(appDir, 'dist/main.cjs')), 'run node build.ts first').toBe(true);
	workDir = fs.mkdtempSync(path.join(os.tmpdir(), 'neopbx-asterisk-desktop-'));
	const profileA = path.join(workDir, 'profile-caller');
	const profileB = path.join(workDir, 'profile-callee');
	fs.mkdirSync(profileA, { recursive: true });
	fs.mkdirSync(profileB, { recursive: true });
	createProfile(profileA, server, 'caller-sys', 'Fernhill IT');
	createProfile(profileB, server, 'callee-sys', 'Fernhill IT');

	const wavA = path.join(workDir, 'caller.wav');
	const wavB = path.join(workDir, 'callee.wav');
	writeToneWav(wavA, CALLER_TONE);
	writeToneWav(wavB, CALLEE_TONE);

	callerApp = await launchDesktop(profileA, wavA);
	calleeApp = await launchDesktop(profileB, wavB);
	callerPage = await callerApp.firstWindow();
	calleePage = await calleeApp.firstWindow();
});

test.afterAll(async () => {
	await callerApp?.close().catch(() => undefined);
	await calleeApp?.close().catch(() => undefined);
	if (workDir) fs.rmSync(workDir, { recursive: true, force: true });
});

test('places a real call through Asterisk between two desktop apps with two-way audio, mute and hangup', async () => {
	const password = fs.readFileSync(path.join(secrets, 'e2e_password'), 'utf8').trim();
	await Promise.all([
		signInAndRegister(callerPage, 'e2e_owner', password, 'caller-200'),
		signInAndRegister(calleePage, 'e2e_receptionist', password, 'callee-202')
	]);

	// Wait until Asterisk's qualify sees both web devices as online before dialling
	await expect
		.poll(
			async () => {
				const data = await callerPage.evaluate(async () => {
					const res = await fetch('/api/devices/registrations');
					const body = (await res.json()) as {
						data?: { asterisk?: string; items?: Array<{ state: string }> };
					};
					return body.data ?? null;
				});
				if (!data || data.asterisk !== 'connected') return `asterisk=${data?.asterisk ?? 'none'}`;
				const onlineCount = (data.items ?? []).filter((i) => i.state === 'online').length;
				return onlineCount >= 2 ? 'ready' : `online=${onlineCount}`;
			},
			{ timeout: 30_000, message: 'both web devices are online in Asterisk' }
		)
		.toBe('ready');

	// Hide callee's window into the tray so the incoming call window opens on ring
	await calleeApp.evaluate(({ BrowserWindow }) => {
		for (const w of BrowserWindow.getAllWindows()) {
			if (w.webContents.getURL().startsWith('http')) w.hide();
		}
	});

	// Caller (200) dials extension 202
	const incomingWindowPromise = calleeApp.waitForEvent('window');
	await callerPage.getByRole('combobox', { name: 'Name or number' }).fill('202');
	await callerPage.locator('.np-call-button').click();
	const callerCallId = await newestCallId(callerPage);

	// Callee's desktop incoming call window appears and answers through the bridge
	const incomingWin = await incomingWindowPromise;
	await expect(incomingWin.getByRole('button', { name: 'Answer' })).toBeVisible();
	await incomingWin.getByRole('button', { name: 'Answer' }).click();

	// Callee's main window comes back to the front and both legs become active
	await expect
		.poll(() =>
			calleeApp.evaluate(({ BrowserWindow }) =>
				BrowserWindow.getAllWindows().some((w) => w.webContents.getURL().startsWith('http') && w.isVisible())
			)
		)
		.toBe(true);

	const calleeCallId = await newestCallId(calleePage);
	await Promise.all([
		expectCallState(callerPage, callerCallId, 'active'),
		expectCallState(calleePage, calleeCallId, 'active')
	]);

	// Two-way real audio through Asterisk: 200 hears 1700 Hz and 202 hears 2700 Hz
	await Promise.all([
		hearsOnlyTone(callerPage, callerCallId, CALLEE_TONE, 'caller-200', {
			page: calleePage,
			callId: calleeCallId,
			label: 'callee-202'
		}),
		hearsOnlyTone(calleePage, calleeCallId, CALLER_TONE, 'callee-202', {
			page: callerPage,
			callId: callerCallId,
			label: 'caller-200'
		})
	]);

	// Mute on 200 silences audio on 202, unmute restores 2700 Hz
	const mute = callerPage.getByRole('button', { name: 'Mute' });
	await mute.click();
	await expect(mute).toHaveAttribute('aria-pressed', 'true');
	await hearsSilence(calleePage, calleeCallId, 'callee-202 muted');
	await mute.click();
	await hearsOnlyTone(calleePage, calleeCallId, CALLER_TONE, 'callee-202 unmuted', {
		page: callerPage,
		callId: callerCallId,
		label: 'caller-200'
	});

	// Hang up from 200 ends both legs cleanly
	await callerPage.getByRole('button', { name: 'Hang up' }).click();
	await expect(callerPage.locator('.np-call-button')).toBeVisible();
	await expect(calleePage.locator('.np-call-button')).toBeVisible();
});
