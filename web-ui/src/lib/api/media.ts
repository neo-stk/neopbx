/**
 * The media settings and music on hold (docs/media.md). Shapes as in
 * openapi.json (MediaSettings, MediaProfile, MediaOverride, ICEServers,
 * MusicClass, MusicClassWithFiles, MusicFile, MusicDepartment).
 *
 *   GET   /api/media/settings                   the settings, warnings, held devices
 *   PATCH /api/media/settings                   change them (step-up in the browser)
 *   GET   /api/media/overrides                  devices and trunks with settings of their own
 *   PUT   /api/media/devices/{id}, DELETE       a device's own settings
 *   PUT   /api/media/trunks/{id}, DELETE        a trunk's own settings
 *   GET   /api/media/ice-servers                STUN and TURN for the web caller
 *   GET   /api/music/classes, POST              music on hold classes
 *   GET   /api/music/classes/{name}, PATCH, DELETE
 *   POST  /api/music/classes/{name}/files        upload (multipart, field file)
 *   PUT   /api/music/classes/{name}/order        the files in order
 *   DELETE /api/music/classes/{name}/files/{id}
 *   GET   /api/music/classes/{name}/files/{id}/audio   16 kHz WAV
 *   GET   /api/music/departments, PUT /api/music/departments/{id}
 */

import * as v from 'valibot';
import { Ok, api, wrapped } from './client.ts';
import { pageOf } from './users.ts';

export const TARGETS = ['desk_phone', 'web', 'app', 'adapter', 'sip', 'trunk'] as const;
export type Target = (typeof TARGETS)[number];
export const MODES = ['off', 'optional', 'required'] as const;
export const NAT_MODES = ['auto', 'off', 'ice'] as const;
export const DTMF_MODES = ['rfc4733', 'inband', 'info', 'auto', 'auto_info'] as const;

const Mode = v.picklist(['', ...MODES]);

export const MediaProfile = v.object({
	codecs: v.array(v.string()),
	srtp: Mode,
	tls: Mode,
	dtmf: v.picklist(['', ...DTMF_MODES]),
	nat: v.picklist(['', ...NAT_MODES])
});
export type MediaProfile = v.InferOutput<typeof MediaProfile>;

const Kinds = v.object({
	desk_phone: MediaProfile,
	web: MediaProfile,
	app: MediaProfile,
	adapter: MediaProfile,
	sip: MediaProfile,
	trunk: MediaProfile
});

export const MediaCodec = v.object({
	name: v.string(),
	transcoded: v.boolean(),
	browsers: v.boolean(),
	wideband: v.boolean()
});
export type MediaCodec = v.InferOutput<typeof MediaCodec>;

export const ICEHostCandidate = v.object({ local: v.string(), public: v.string(), keep_local: v.boolean() });
export type ICEHostCandidate = v.InferOutput<typeof ICEHostCandidate>;

export const ToneZone = v.object({
	zone: v.string(),
	description: v.string(),
	dial: v.string(),
	ring: v.string(),
	busy: v.string()
});
export type ToneZone = v.InferOutput<typeof ToneZone>;

export const MediaWarning = v.object({ target: v.string(), code: v.string(), message: v.string() });
export type MediaWarning = v.InferOutput<typeof MediaWarning>;

export const MediaHeld = v.object({
	target: v.picklist(['device', 'trunk']),
	id: v.string(),
	name: v.string(),
	reason: v.picklist(['tls_required', 'tls_off', 'srtp_needs_tls', 'no_common_codec']),
	message: v.string()
});
export type MediaHeld = v.InferOutput<typeof MediaHeld>;

export const MediaSettings = v.object({
	kinds: Kinds,
	defaults: Kinds,
	codecs: v.array(MediaCodec),
	dtmf_modes: v.array(v.string()),
	stun_server: v.string(),
	turn_server: v.string(),
	turn_username: v.string(),
	has_turn_password: v.boolean(),
	has_turn_secret: v.boolean(),
	turn_transports: v.array(v.picklist(['udp', 'tcp', 'tls'])),
	turn_tls_server: v.string(),
	ice_host_candidates: v.array(ICEHostCandidate),
	tone_zone: v.string(),
	tone_zone_in_use: v.string(),
	tone_zones: v.array(ToneZone),
	warnings: v.array(MediaWarning),
	held: v.array(MediaHeld)
});
export type MediaSettings = v.InferOutput<typeof MediaSettings>;

export interface MediaSettingsIn {
	kinds?: Partial<Record<Target, MediaProfile>>;
	stun_server?: string;
	turn_server?: string;
	turn_username?: string;
	turn_password?: string;
	turn_secret?: string;
	turn_transports?: ('udp' | 'tcp' | 'tls')[];
	turn_tls_server?: string;
	ice_host_candidates?: ICEHostCandidate[];
	tone_zone?: string;
}

export const MediaOverride = v.object({
	target: v.picklist(['device', 'trunk']),
	id: v.string(),
	name: v.string(),
	kind: v.string(),
	codecs: v.array(v.string()),
	srtp: Mode,
	tls: Mode,
	dtmf: v.picklist(['', ...DTMF_MODES]),
	nat: v.picklist(['', ...NAT_MODES]),
	updated_at: v.string()
});
export type MediaOverride = v.InferOutput<typeof MediaOverride>;
export const MediaOverridePage = pageOf(MediaOverride);
export type MediaOverridePage = v.InferOutput<typeof MediaOverridePage>;

export const ICEServers = v.object({
	ice_servers: v.array(
		v.object({
			urls: v.array(v.string()),
			username: v.optional(v.string()),
			credential: v.optional(v.string())
		})
	),
	/** When the TURN credentials end; null without TURN */
	expires_at: v.nullable(v.string())
});
export type ICEServers = v.InferOutput<typeof ICEServers>;

export function getMediaSettings(signal?: AbortSignal): Promise<MediaSettings> {
	return api(wrapped(MediaSettings), '/api/media/settings', { signal });
}

export function saveMediaSettings(body: MediaSettingsIn): Promise<MediaSettings> {
	return api(wrapped(MediaSettings), '/api/media/settings', { method: 'PATCH', body });
}

export function listMediaOverrides(signal?: AbortSignal): Promise<MediaOverridePage> {
	return api(wrapped(MediaOverridePage), '/api/media/overrides', { query: { limit: 1000 }, signal });
}

export function setMediaOverride(
	target: 'device' | 'trunk',
	id: string,
	profile: MediaProfile
): Promise<MediaOverride> {
	return api(
		wrapped(MediaOverride),
		`/api/media/${target === 'device' ? 'devices' : 'trunks'}/${encodeURIComponent(id)}`,
		{
			method: 'PUT',
			body: profile
		}
	);
}

export async function removeMediaOverride(target: 'device' | 'trunk', id: string): Promise<void> {
	await api(Ok, `/api/media/${target === 'device' ? 'devices' : 'trunks'}/${encodeURIComponent(id)}`, {
		method: 'DELETE'
	});
}

export function getICEServers(): Promise<ICEServers> {
	return api(wrapped(ICEServers), '/api/media/ice-servers');
}

// Music on hold.

export const MusicClass = v.object({
	name: v.string(),
	source: v.picklist(['pack', 'upload']),
	sort: v.picklist(['random', 'alpha']),
	files: v.number(),
	duration_ms: v.number(),
	pack: v.string(),
	in_use: v.array(v.string()),
	created_at: v.nullable(v.string()),
	updated_at: v.nullable(v.string())
});
export type MusicClass = v.InferOutput<typeof MusicClass>;
export const MusicClassPage = pageOf(MusicClass);

export const MusicFile = v.object({
	id: v.string(),
	position: v.number(),
	title: v.string(),
	duration_ms: v.number(),
	size_bytes: v.number(),
	created_at: v.string()
});
export type MusicFile = v.InferOutput<typeof MusicFile>;

export const MusicClassWithFiles = v.object({ ...MusicClass.entries, file_list: v.array(MusicFile) });
export type MusicClassWithFiles = v.InferOutput<typeof MusicClassWithFiles>;

export const MusicDepartment = v.object({ department_id: v.string(), name: v.string(), class: v.string() });
export type MusicDepartment = v.InferOutput<typeof MusicDepartment>;
export const MusicDepartmentPage = pageOf(MusicDepartment);

const classPath = (name: string) => `/api/music/classes/${encodeURIComponent(name)}`;

export async function listMusicClasses(signal?: AbortSignal): Promise<MusicClass[]> {
	return (await api(wrapped(MusicClassPage), '/api/music/classes', { query: { limit: 1000 }, signal })).items;
}

export function getMusicClass(name: string, signal?: AbortSignal): Promise<MusicClassWithFiles> {
	return api(wrapped(MusicClassWithFiles), classPath(name), { signal });
}

export function createMusicClass(name: string, sort: 'random' | 'alpha'): Promise<MusicClassWithFiles> {
	return api(wrapped(MusicClassWithFiles), '/api/music/classes', { method: 'POST', body: { name, sort } });
}

export function setMusicSort(name: string, sort: 'random' | 'alpha'): Promise<MusicClassWithFiles> {
	return api(wrapped(MusicClassWithFiles), classPath(name), { method: 'PATCH', body: { sort } });
}

export async function deleteMusicClass(name: string): Promise<void> {
	await api(Ok, classPath(name), { method: 'DELETE' });
}

export function uploadMusicFile(name: string, file: File): Promise<MusicFile> {
	const form = new FormData();
	form.append('file', file, file.name);
	return api(wrapped(MusicFile), classPath(name) + '/files', { method: 'POST', body: form });
}

export function orderMusicFiles(name: string, fileIDs: string[]): Promise<MusicClassWithFiles> {
	return api(wrapped(MusicClassWithFiles), classPath(name) + '/order', {
		method: 'PUT',
		body: { file_ids: fileIDs }
	});
}

export async function deleteMusicFile(name: string, id: string): Promise<void> {
	await api(Ok, `${classPath(name)}/files/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

/** The address of a file's sound, for an audio element. */
export function musicFileAudioURL(name: string, id: string): string {
	return `${classPath(name)}/files/${encodeURIComponent(id)}/audio`;
}

export async function listMusicDepartments(signal?: AbortSignal): Promise<MusicDepartment[]> {
	return (
		await api(wrapped(MusicDepartmentPage), '/api/music/departments', { query: { limit: 1000 }, signal })
	).items;
}

export function setMusicDepartment(id: string, cls: string): Promise<MusicDepartment> {
	return api(wrapped(MusicDepartment), `/api/music/departments/${encodeURIComponent(id)}`, {
		method: 'PUT',
		body: { class: cls }
	});
}

// The server's default class is the call handling setting.

export const CallHandling = v.object({
	music_on_hold_class: v.string(),
	transfer_ring_seconds: v.number(),
	transfer_ring_back: v.boolean(),
	dial_by_name_per_day: v.number(),
	transfer_code: v.string()
});
export type CallHandling = v.InferOutput<typeof CallHandling>;

export function getCallHandling(signal?: AbortSignal): Promise<CallHandling> {
	return api(wrapped(CallHandling), '/api/calling/call-handling', { signal });
}

export function saveCallHandling(change: Partial<CallHandling>): Promise<CallHandling> {
	return api(wrapped(CallHandling), '/api/calling/call-handling', { method: 'PATCH', body: change });
}

export function setDefaultMusicClass(cls: string): Promise<CallHandling> {
	return saveCallHandling({ music_on_hold_class: cls });
}

// The devices and trunks an override can be for, as far as the sheet reads them.

export const DeviceBrief = v.object({
	id: v.string(),
	name: v.string(),
	kind: v.string(),
	transport: v.string()
});
export type DeviceBrief = v.InferOutput<typeof DeviceBrief>;
export const TrunkBrief = v.object({ id: v.string(), name: v.string(), transport: v.string() });
export type TrunkBrief = v.InferOutput<typeof TrunkBrief>;

/** Every item of a list, page by page (the server caps a page at 500) */
async function everyItem<T extends v.GenericSchema>(
	schema: T,
	path: string,
	signal?: AbortSignal
): Promise<v.InferOutput<T>[]> {
	const out: v.InferOutput<T>[] = [];
	for (let offset = 0; ; offset += 500) {
		const page = await api(wrapped(pageOf(schema)), path, { query: { limit: 500, offset }, signal });
		out.push(...page.items);
		if (!page.items.length || out.length >= page.total) return out;
	}
}

export function listDevicesBrief(signal?: AbortSignal): Promise<DeviceBrief[]> {
	return everyItem(DeviceBrief, '/api/devices', signal);
}

export function listTrunksBrief(signal?: AbortSignal): Promise<TrunkBrief[]> {
	return everyItem(TrunkBrief, '/api/trunks', signal);
}
