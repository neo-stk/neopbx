/**
 * How a browser sends and receives in a meeting: the devices, the picture's
 * quality and what the browser does to the microphone's sound. Kept in the
 * browser for the next meeting. Framework-free; livekit.ts carries it out.
 */

import { readJsonPref, writeJsonPref } from '#lib/util/storage.ts';

export const QUALITIES = ['save', 'standard', 'full_hd'] as const;
export type Quality = (typeof QUALITIES)[number];

export interface MediaPrefs {
	/** save: a small picture both ways; standard: 720p; full_hd: 1080p */
	quality: Quality;
	/** Blurs what is behind the person before the picture leaves the browser (blur.ts) */
	blur: boolean;
	echoCancellation: boolean;
	noiseSuppression: boolean;
	autoGainControl: boolean;
	/** Device ids, '' for the browser's choice */
	mic: string;
	camera: string;
	speaker: string;
}

export const DEFAULT_MEDIA: MediaPrefs = {
	quality: 'standard',
	blur: false,
	echoCancellation: true,
	noiseSuppression: true,
	autoGainControl: true,
	mic: '',
	camera: '',
	speaker: ''
};

const PREF = 'neopbx_meeting_media';

/** This device was too slow for the blur since the page opened: it stays off then, and what was chosen is kept */
let slow = false;

export function blurIsTooSlow(): void {
	slow = true;
}

export function readMedia(): MediaPrefs {
	const kept = readJsonPref<Partial<MediaPrefs> | null>(PREF, null) ?? {};
	const out = { ...DEFAULT_MEDIA };
	for (const k of ['blur', 'echoCancellation', 'noiseSuppression', 'autoGainControl'] as const)
		if (typeof kept[k] === 'boolean') out[k] = kept[k];
	for (const k of ['mic', 'camera', 'speaker'] as const) if (typeof kept[k] === 'string') out[k] = kept[k];
	if (QUALITIES.includes(kept.quality as Quality)) out.quality = kept.quality as Quality;
	if (slow) out.blur = false;
	return out;
}

export function writeMedia(prefs: MediaPrefs): void {
	if (prefs.blur) slow = false;
	writeJsonPref(PREF, slow ? { ...prefs, blur: true } : prefs);
}

/** The picture a camera is asked for, and what it may take to send */
export const PICTURE: Record<
	Quality,
	{ width: number; height: number; frameRate: number; maxBitrate: number }
> = {
	save: { width: 640, height: 360, frameRate: 20, maxBitrate: 450_000 },
	standard: { width: 1280, height: 720, frameRate: 30, maxBitrate: 1_700_000 },
	full_hd: { width: 1920, height: 1080, frameRate: 30, maxBitrate: 3_000_000 }
};

/** What getUserMedia is asked for: the devices kept, as far as they are there */
export function constraints(p: MediaPrefs, mic: boolean, camera: boolean): MediaStreamConstraints {
	const { width, height, frameRate } = PICTURE[p.quality];
	const from = (id: string) => (id ? { deviceId: { ideal: id } } : {});
	return {
		audio: mic && {
			echoCancellation: p.echoCancellation,
			noiseSuppression: p.noiseSuppression,
			autoGainControl: p.autoGainControl,
			...from(p.mic)
		},
		video: camera && {
			width: { ideal: width },
			height: { ideal: height },
			frameRate: { ideal: frameRate },
			...from(p.camera)
		}
	};
}
