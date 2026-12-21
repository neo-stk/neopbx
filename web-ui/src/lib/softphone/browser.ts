/**
 * The softphone's dependencies in a real browser: the server's credentials
 * route, JsSIP, the browser's media, the tab lock, the console's origin
 * and the network events.
 */

import { ApiError } from '#lib/api/client.ts';
import { issueWebCallerCredentials, reportCallQuality } from '#lib/api/webcaller.ts';
import { getICEServers } from '#lib/api/media.ts';
import { clientIdentity } from './client.ts';
import { createJsSIPUA, hasRelay, setICEServers } from './jssip.ts';
import { checkEmergency } from './emergency.ts';
import type { CallSnapshot, QualitySummary } from './types.ts';
import { browserMedia } from './media.ts';
import { tabOwner } from './owner.ts';
import type { CredentialsFailure, SoftphoneDeps } from './softphone.ts';

/** Whether this browser can run the web caller. */
export function webCallerSupported(): boolean {
	return (
		typeof RTCPeerConnection !== 'undefined' &&
		typeof WebSocket !== 'undefined' &&
		typeof navigator !== 'undefined' &&
		!!navigator.mediaDevices?.getUserMedia
	);
}

/** A timer that fires this much later than asked means the machine slept. */
const WAKE_GAP_MS = 15_000;
const WAKE_TICK_MS = 5_000;

/**
 * Calls fn when the browser comes online again, changes its connection
 * (Wi-Fi to cable, a VPN), or wakes from sleep (a timer that fired far too
 * late).
 */
export function onNetworkChange(fn: () => void): () => void {
	const conn = (navigator as { connection?: EventTarget }).connection;
	window.addEventListener('online', fn);
	conn?.addEventListener('change', fn);
	let last = Date.now();
	const tick = setInterval(() => {
		const now = Date.now();
		if (now - last > WAKE_TICK_MS + WAKE_GAP_MS) fn();
		last = now;
	}, WAKE_TICK_MS);
	return () => {
		window.removeEventListener('online', fn);
		conn?.removeEventListener('change', fn);
		clearInterval(tick);
	};
}

/** How often and how far apart a summary is sent again while the server has no record of the call yet. */
const REPORT_TRIES = 4;
const REPORT_PAUSE_MS = 2000;

/**
 * Sends a call's quality summary. The server finds the call by the
 * device and the time it was answered; the call journal may write the
 * call a moment after it ended, so a 404 is tried again a few times.
 */
export async function sendQualitySummary(
	call: CallSnapshot,
	summary: QualitySummary,
	deviceId: string,
	leaving = false
) {
	const report = { device_id: deviceId, direction: call.direction, ...summary };
	// The page goes away with the call (#651): one request that outlives
	// the page, while the call is still open on the server
	if (leaving) {
		await reportCallQuality(report, true).catch(() => undefined);
		return;
	}
	for (let i = 0; i < REPORT_TRIES; i++) {
		try {
			await reportCallQuality(report);
			return;
		} catch (err) {
			if (!(err instanceof ApiError) || err.status !== 404) return;
			await new Promise((r) => setTimeout(r, REPORT_PAUSE_MS));
		}
	}
}

/**
 * The softphone's diagnostics in the browser's console, as warnings: each
 * is a call that recovers or a connection in trouble. Changes of the
 * connection's state are logged only when ICE or the connection fails or
 * drops; the rest would only be noise.
 */
function log(event: string, detail: Record<string, unknown>) {
	if (
		event === 'connection_state' &&
		!['disconnected', 'failed'].includes(String(detail.ice)) &&
		detail.connection !== 'failed'
	)
		return;
	console.warn(`[web caller] ${event} ${JSON.stringify(detail)}`);
}

export function browserSoftphoneDeps(): SoftphoneDeps {
	return {
		async credentials() {
			try {
				const credentials = await issueWebCallerCredentials(clientIdentity());
				// The relay is a help, not a need: without it calls go on as
				// before.
				await getICEServers().then(
					(r) => setICEServers(r.ice_servers),
					() => undefined
				);
				return credentials;
			} catch (err) {
				const failure: CredentialsFailure =
					err instanceof ApiError ? { status: err.status, code: err.code } : { status: 0, code: null };
				throw failure;
			}
		},
		createUA: createJsSIPUA,
		media: browserMedia(),
		owner: tabOwner(),
		socketBase: (location.protocol === 'https:' ? 'wss://' : 'ws://') + location.host,
		onNetworkChange,
		supported: webCallerSupported,
		relayAvailable: hasRelay,
		log,
		reportQuality: (call, summary, deviceId, leaving) =>
			void sendQualitySummary(call, summary, deviceId, leaving),
		onPageHide: (fn) => {
			window.addEventListener('pagehide', fn);
			return () => window.removeEventListener('pagehide', fn);
		},
		checkEmergency
	};
}
