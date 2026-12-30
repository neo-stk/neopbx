/**
 * What the browser measures of its own meeting (MEET-20): the counters of
 * its WebRTC connections, read twice, give loss, delay and rate. The same
 * figures rate the self test before joining. Framework-free.
 */

/** Counters of one direction of one kind, as the browser adds them up */
export interface Counters {
	at: number;
	bytes: number;
	packets: number;
	lost: number;
	/** Seconds */
	jitter: number | null;
	/** Seconds */
	roundTrip: number | null;
	width: number | null;
	height: number | null;
	fps: number | null;
}

export type Kind = 'audio' | 'video';
export type Reading = Record<`${'sent' | 'received'}_${Kind}`, Counters | null>;

export interface Figures {
	/** Bits a second */
	rate: number;
	/** 0 to 1 */
	loss: number;
	/** Milliseconds */
	jitter: number | null;
	roundTrip: number | null;
	picture: { width: number; height: number; fps: number | null } | null;
}

type Row = Record<string, unknown> & { type: string; kind?: string; timestamp: number };
const num = (v: unknown): number | null => (typeof v === 'number' && Number.isFinite(v) ? v : null);

const most = (a: number | null, b: number | null) => (a === null ? b : b === null ? a : Math.max(a, b));

/** The counters of WebRTC reports: streams of one direction and kind together */
export function reading(reports: readonly RTCStatsReport[]): Reading {
	const out: Reading = { sent_audio: null, sent_video: null, received_audio: null, received_video: null };
	for (const report of reports) {
		const rows = [...(report.values() as Iterable<Row>)];
		// How the other end got what this one sends
		const remote = new Map(rows.filter((r) => r.type === 'remote-inbound-rtp').map((r) => [r['localId'], r]));
		for (const r of rows) {
			const sent = r.type === 'outbound-rtp';
			if ((!sent && r.type !== 'inbound-rtp') || (r.kind !== 'audio' && r.kind !== 'video')) continue;
			const far = sent ? remote.get(r['id']) : undefined;
			const key = `${sent ? 'sent' : 'received'}_${r.kind}` as const;
			const had = out[key];
			// Of several sizes of one picture the largest that flows counts
			const larger = (num(r['frameHeight']) ?? 0) > (had?.height ?? 0) && r['active'] !== false;
			out[key] = {
				at: Math.max(had?.at ?? 0, r.timestamp),
				bytes: (had?.bytes ?? 0) + (num(sent ? r['bytesSent'] : r['bytesReceived']) ?? 0),
				packets: (had?.packets ?? 0) + (num(sent ? r['packetsSent'] : r['packetsReceived']) ?? 0),
				lost: (had?.lost ?? 0) + Math.max(0, num((far ?? r)['packetsLost']) ?? 0),
				jitter: most(had?.jitter ?? null, num((far ?? r)['jitter'])),
				roundTrip: most(had?.roundTrip ?? null, num(far?.['roundTripTime'])),
				width: larger ? num(r['frameWidth']) : (had?.width ?? null),
				height: larger ? num(r['frameHeight']) : (had?.height ?? null),
				fps: larger ? num(r['framesPerSecond']) : (had?.fps ?? null)
			};
		}
	}
	return out;
}

/** What went between two readings; null when nothing did */
export function figures(before: Counters | null, now: Counters | null): Figures | null {
	if (!now) return null;
	// A track that was replaced counts from nought again
	const from = before && before.packets <= now.packets && before.bytes <= now.bytes ? before : null;
	const packets = now.packets - (from?.packets ?? 0);
	if (packets <= 0) return null;
	const seconds = from ? (now.at - from.at) / 1000 : 0;
	const lost = Math.max(0, now.lost - (from?.lost ?? 0));
	return {
		rate: seconds > 0 ? ((now.bytes - (from?.bytes ?? 0)) * 8) / seconds : 0,
		loss: lost / (packets + lost),
		jitter: now.jitter === null ? null : now.jitter * 1000,
		roundTrip: now.roundTrip === null ? null : now.roundTrip * 1000,
		picture: now.width && now.height ? { width: now.width, height: now.height, fps: now.fps } : null
	};
}

export type Rating = 'good' | 'fair' | 'poor';

/**
 * Good: nobody notices. Fair: words go missing now and then, or people
 * talk over each other. Poor: hard to follow. ITU-T G.114 takes up to
 * 150 ms one way as unnoticed and 400 ms as the most.
 */
export function rate(list: readonly (Figures | null)[]): Rating {
	const loss = Math.max(0, ...list.map((f) => f?.loss ?? 0));
	const trip = Math.max(0, ...list.map((f) => f?.roundTrip ?? 0));
	// A picture comes in bursts of packets, which counts as jitter on a good line too
	const jitter = Math.max(0, ...list.map((f) => (f?.picture ? 0 : (f?.jitter ?? 0))));
	if (loss > 0.08 || trip > 800 || jitter > 100) return 'poor';
	if (loss > 0.02 || trip > 300 || jitter > 40) return 'fair';
	return 'good';
}
