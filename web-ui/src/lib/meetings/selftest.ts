/**
 * The self test before joining (MEET-20): what the camera and the
 * microphone give goes to the server's SFU into a room of its own and comes
 * back over a second connection, on the path a meeting takes. The figures of
 * what came back say how a meeting would be. LiveKit loads with it.
 */

import type { Check } from '#lib/api/meetings.ts';
import { PICTURE, type MediaPrefs } from './media.ts';
import { figures, rate, reading, type Figures, type Rating } from './stats.ts';

/** Long enough for the browser to find the rate the line takes */
const MEASURE_MS = 8000;
/** The first seconds only find the way */
const SETTLE_MS = 3000;
const CONNECT_MS = 15000;

export interface TestResult {
	rating: Rating;
	audio: Figures | null;
	video: Figures | null;
}

const wait = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

/** Sends clones of the tracks, so the preview goes on; null when nothing came back */
export async function runCheck(
	check: Check,
	tracks: readonly MediaStreamTrack[],
	prefs: MediaPrefs,
	signal: AbortSignal
): Promise<TestResult | null> {
	const lk = await import('livekit-client');
	const send = new lk.Room();
	const receive = new lk.Room();
	const clones = tracks.map((x) => x.clone());
	const stop = () => {
		clones.forEach((x) => x.stop());
		void send.disconnect().catch(() => undefined);
		void receive.disconnect().catch(() => undefined);
	};
	signal.addEventListener('abort', stop, { once: true });
	const { maxBitrate, frameRate } = PICTURE[prefs.quality];
	try {
		const arrived = new Promise<void>((resolve) => {
			const got = new Set<string>();
			receive.on(lk.RoomEvent.TrackSubscribed, (track) => {
				// A browser decodes only what plays somewhere
				const el = track.attach();
				el.muted = true;
				got.add(track.kind);
				if (got.size === clones.length) resolve();
			});
		});
		const options = { websocketTimeout: CONNECT_MS, peerConnectionTimeout: CONNECT_MS };
		await Promise.all([
			receive.connect(check.receive.url, check.receive.token, options),
			send.connect(check.send.url, check.send.token, options)
		]);
		for (const x of clones)
			await send.localParticipant.publishTrack(x, {
				source: x.kind === 'audio' ? lk.Track.Source.Microphone : lk.Track.Source.Camera,
				simulcast: false,
				videoEncoding: { maxBitrate, maxFramerate: frameRate }
			});
		await Promise.race([arrived, wait(CONNECT_MS)]);
		if (signal.aborted) return null;
		const read = async () => {
			const list = [send.localParticipant, ...receive.remoteParticipants.values()].flatMap((p) =>
				[...p.trackPublications.values()].flatMap((pub) => (pub.track ? [pub.track] : []))
			);
			const all = await Promise.all(list.map((x) => x.getRTCStatsReport().catch(() => undefined)));
			return reading(all.filter((x) => x !== undefined));
		};
		await wait(SETTLE_MS);
		const before = await read();
		await wait(MEASURE_MS);
		if (signal.aborted) return null;
		const now = await read();
		// What came back says how it sounds and looks, what was sent how long the way is
		const both = (kind: 'audio' | 'video'): Figures | null => {
			const back = figures(before[`received_${kind}`], now[`received_${kind}`]);
			const out = figures(before[`sent_${kind}`], now[`sent_${kind}`]);
			return back && { ...back, roundTrip: out?.roundTrip ?? null };
		};
		const audio = both('audio');
		const video = both('video');
		if (clones.some((x) => !(x.kind === 'audio' ? audio : video))) return null;
		return { rating: rate([audio, video]), audio, video };
	} finally {
		signal.removeEventListener('abort', stop);
		stop();
	}
}
