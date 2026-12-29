/**
 * The app's settings, in one file in the app's data folder. Each configured
 * phone system's origin is sealed with the system's key store through
 * Electron's safeStorage (Keychain, Windows DPAPI, Secret Service or KWallet).
 * Where the system has none, the file marks sealed as false. The app keeps no
 * password and no token: each system's session lives in its own cookie jar.
 *
 * Version 2 holds any number of phone systems, three configurable global
 * hotkeys, link confirmation rules, call-page trigger mode and per-display
 * window bounds. Version 1 files migrate automatically on load, keeping the
 * original partition so existing sessions stay signed in.
 */

import fs from 'node:fs';
import path from 'node:path';
import { readBounds, type WindowBounds } from './bounds.ts';
import { canonicalHotkey } from './hotkey.ts';
import { readPoint, type Point } from './mini.ts';
import { serverOrigin } from './server.ts';
import {
	defaultSystemName,
	LEGACY_PARTITION,
	LEGACY_SYSTEM_ID,
	partitionForSystem,
	SYSTEM_ID_RE,
	validateSystemName,
	type PhoneSystem
} from './systems.ts';

export type CallPageTrigger = 'ringing' | 'answered';

export interface HotkeySettings {
	/** Calls the selected or copied number; "" for none */
	dial: string;
	/** Answers the newest ringing call across systems; "" for none */
	answer: string;
	/** Hangs up the current call (or declines when ringing); "" for none */
	hangup: string;
}

export const DEFAULT_HOTKEYS: HotkeySettings = {
	dial: 'CommandOrControl+Shift+D',
	answer: 'CommandOrControl+Shift+A',
	hangup: 'CommandOrControl+Shift+H'
};

export interface Settings {
	/** Configured NeoPBX phone systems in display order */
	systems: PhoneSystem[];
	/** The phone system currently in front; "" when none */
	activeSystemId: string;
	/** Default system for tel:/callto:/sip: links when >1 system; "" asks each time */
	defaultLinkSystemId: string;
	launchAtLogin: boolean;
	/** Register as handler for tel:, callto: and sip: links */
	protocols: boolean;
	/** Ask before placing a call from a phone link (emergency numbers always ask) */
	confirmLinks: boolean;
	hotkeys: HotkeySettings;
	/** A web address with {number} the app opens on incoming or answered calls; "" for none */
	callPage: string;
	/** Whether callPage opens when a call rings or once it is answered (#528) */
	callPageTrigger: CallPageTrigger;
	/** Last window position and size keyed by display work area */
	windowBounds: Record<string, WindowBounds>;
	/** Where the mini window was last moved to, null for the screen's corner */
	mini: Point | null;
	/** The printer "NeoPBX Fax" (docs/desktop-fax.md): on unless the person turned it off */
	faxPrinter: boolean;
	/** "Open NeoPBX when something is printed": the printer runs from the account's sign-in (P94) */
	faxBackground: boolean;
	/** Something was printed to it, or the person switched it on: only then does Windows start it at sign-in (#3060) */
	faxUsed: boolean;
}

export const DEFAULTS: Settings = {
	systems: [],
	activeSystemId: '',
	defaultLinkSystemId: '',
	launchAtLogin: false,
	protocols: true,
	confirmLinks: true,
	hotkeys: { ...DEFAULT_HOTKEYS },
	callPage: '',
	callPageTrigger: 'ringing',
	windowBounds: {},
	mini: null,
	faxPrinter: true,
	faxBackground: true,
	faxUsed: false
};

/** The part of safeStorage the settings use. */
export interface Sealer {
	isEncryptionAvailable(): boolean;
	encryptString(text: string): Buffer;
	decryptString(data: Buffer): string;
}

interface StoredSystem {
	id: string;
	name: string;
	/** base64 of the sealed origin, or the origin itself when plain */
	origin: string;
	partition: string;
}

interface FileShapeV1 {
	version?: 1;
	server?: string;
	sealed?: boolean;
	launchAtLogin?: boolean;
	protocols?: boolean;
	hotkey?: string;
	callPage?: string;
	mini?: Point | null;
}

interface FileShapeV2 {
	version: 2;
	sealed: boolean;
	systems: StoredSystem[];
	activeSystemId: string;
	defaultLinkSystemId: string;
	launchAtLogin: boolean;
	protocols: boolean;
	confirmLinks: boolean;
	hotkeys: HotkeySettings;
	callPage: string;
	callPageTrigger: CallPageTrigger;
	windowBounds: Record<string, WindowBounds>;
	mini?: Point | null;
	faxPrinter?: boolean;
	faxBackground?: boolean;
	faxUsed?: boolean;
}

/**
 * The page to open for calls, as people type it: a web address (https, or
 * http for this computer) that holds {number} once. "" is none; null when invalid.
 */
export function readCallPage(input: string): string | null {
	const t = input.trim();
	if (!t) return '';
	if (t.length > 500 || t.split('{number}').length !== 2) return null;
	if (/[\u0000-\u001f\u007f]/.test(t)) return null;
	let u: URL;
	try {
		u = new URL(t.replace('{number}', '0'));
	} catch {
		return null;
	}
	const loopback =
		u.hostname === 'localhost' || /^127(?:\.\d{1,3}){3}$/.test(u.hostname) || u.hostname === '[::1]';
	if (u.username || u.password || !(u.protocol === 'https:' || (u.protocol === 'http:' && loopback)))
		return null;
	return t;
}

/** The page for a number: {number} replaced by the number, encoded for an address. */
export function callPageUrl(template: string, number: string): string {
	return template.replace('{number}', encodeURIComponent(number));
}

/**
 * Builds the call page URL and verifies it keeps the template's validated
 * scheme and origin before handing it to shell.openExternal.
 */
export function safeCallPageUrl(template: string, number: string): string | null {
	const checked = readCallPage(template);
	if (!checked) return null;
	const clean = number.trim();
	if (!clean || /[\u0000-\u001f\u007f]/.test(clean)) return null;
	const built = callPageUrl(checked, clean);
	try {
		const base = new URL(checked.replace('{number}', '0'));
		const result = new URL(built);
		if (result.origin !== base.origin || result.protocol !== base.protocol) return null;
		return built;
	} catch {
		return null;
	}
}

function unsealOrigin(raw: string, sealed: boolean, sealer: Sealer): string | null {
	if (!raw) return null;
	let plain: string;
	try {
		plain = sealed ? sealer.decryptString(Buffer.from(raw, 'base64')) : raw;
	} catch {
		return null;
	}
	return serverOrigin(plain);
}

function cloneDefaults(): Settings {
	return {
		...DEFAULTS,
		systems: [],
		hotkeys: { ...DEFAULT_HOTKEYS },
		windowBounds: {}
	};
}

function migrateV1(raw: FileShapeV1, sealer: Sealer): Settings {
	const out = cloneDefaults();
	if (typeof raw.launchAtLogin === 'boolean') out.launchAtLogin = raw.launchAtLogin;
	if (typeof raw.protocols === 'boolean') out.protocols = raw.protocols;
	if (typeof raw.callPage === 'string' && readCallPage(raw.callPage) !== null) out.callPage = raw.callPage;
	out.mini = readPoint(raw.mini);
	if (typeof raw.hotkey === 'string') {
		if (raw.hotkey === '') {
			out.hotkeys = { dial: '', answer: '', hangup: '' };
		} else {
			const dialCanon = canonicalHotkey(raw.hotkey);
			out.hotkeys = {
				dial: raw.hotkey,
				answer:
					dialCanon && dialCanon === canonicalHotkey(DEFAULT_HOTKEYS.answer)
						? ''
						: DEFAULT_HOTKEYS.answer,
				hangup:
					dialCanon && dialCanon === canonicalHotkey(DEFAULT_HOTKEYS.hangup)
						? ''
						: DEFAULT_HOTKEYS.hangup
			};
		}
	}
	if (typeof raw.server === 'string' && raw.server) {
		const origin = unsealOrigin(raw.server, raw.sealed === true, sealer);
		if (origin) {
			out.systems = [
				{
					id: LEGACY_SYSTEM_ID,
					name: defaultSystemName(origin),
					origin,
					partition: LEGACY_PARTITION
				}
			];
			out.activeSystemId = LEGACY_SYSTEM_ID;
		}
	}
	return out;
}

function loadV2(raw: Partial<FileShapeV2>, sealer: Sealer): Settings {
	const out = cloneDefaults();
	if (typeof raw.launchAtLogin === 'boolean') out.launchAtLogin = raw.launchAtLogin;
	if (typeof raw.protocols === 'boolean') out.protocols = raw.protocols;
	if (typeof raw.confirmLinks === 'boolean') out.confirmLinks = raw.confirmLinks;
	if (typeof raw.callPage === 'string' && readCallPage(raw.callPage) !== null) out.callPage = raw.callPage;
	if (raw.callPageTrigger === 'ringing' || raw.callPageTrigger === 'answered')
		out.callPageTrigger = raw.callPageTrigger;
	if (typeof raw.faxPrinter === 'boolean') out.faxPrinter = raw.faxPrinter;
	if (typeof raw.faxBackground === 'boolean') out.faxBackground = raw.faxBackground;
	if (typeof raw.faxUsed === 'boolean') out.faxUsed = raw.faxUsed;

	if (raw.hotkeys && typeof raw.hotkeys === 'object' && !Array.isArray(raw.hotkeys)) {
		const h = raw.hotkeys as Partial<HotkeySettings>;
		if (typeof h.dial === 'string') out.hotkeys.dial = h.dial;
		if (typeof h.answer === 'string') out.hotkeys.answer = h.answer;
		if (typeof h.hangup === 'string') out.hotkeys.hangup = h.hangup;
	}

	if (raw.windowBounds && typeof raw.windowBounds === 'object' && !Array.isArray(raw.windowBounds)) {
		const entries = Object.entries(raw.windowBounds).slice(0, 16);
		for (const [k, v] of entries) {
			const b = readBounds(v);
			if (b && k.length > 0 && k.length <= 64) out.windowBounds[k] = b;
		}
	}
	out.mini = readPoint(raw.mini);

	const sealed = raw.sealed === true;
	const seenIds = new Set<string>();
	const seenOrigins = new Set<string>();
	if (Array.isArray(raw.systems)) {
		for (const item of raw.systems) {
			if (typeof item !== 'object' || item === null) continue;
			const s = item as Partial<StoredSystem>;
			if (typeof s.id !== 'string' || !SYSTEM_ID_RE.test(s.id) || seenIds.has(s.id)) continue;
			if (typeof s.origin !== 'string' || !s.origin) continue;
			const origin = unsealOrigin(s.origin, sealed, sealer);
			if (!origin || seenOrigins.has(origin)) continue;
			const name =
				typeof s.name === 'string' && validateSystemName(s.name)
					? validateSystemName(s.name)!
					: defaultSystemName(origin);
			const expectedPartition =
				s.partition === LEGACY_PARTITION && s.id === LEGACY_SYSTEM_ID
					? LEGACY_PARTITION
					: partitionForSystem(s.id);
			seenIds.add(s.id);
			seenOrigins.add(origin);
			out.systems.push({ id: s.id, name, origin, partition: expectedPartition });
		}
	}

	if (typeof raw.activeSystemId === 'string' && out.systems.some((s) => s.id === raw.activeSystemId))
		out.activeSystemId = raw.activeSystemId;
	else out.activeSystemId = out.systems[0]?.id ?? '';

	if (
		typeof raw.defaultLinkSystemId === 'string' &&
		out.systems.some((s) => s.id === raw.defaultLinkSystemId)
	)
		out.defaultLinkSystemId = raw.defaultLinkSystemId;
	else out.defaultLinkSystemId = '';

	return out;
}

export class Config {
	private readonly file: string;

	constructor(
		dir: string,
		private readonly sealer: Sealer
	) {
		this.file = path.join(dir, 'settings.json');
	}

	load(): Settings {
		let parsed: unknown;
		try {
			parsed = JSON.parse(fs.readFileSync(this.file, 'utf8'));
		} catch {
			return cloneDefaults();
		}
		if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) return cloneDefaults();
		const version = (parsed as { version?: unknown }).version;
		if (version === 2) return loadV2(parsed as Partial<FileShapeV2>, this.sealer);
		return migrateV1(parsed as FileShapeV1, this.sealer);
	}

	save(s: Settings): void {
		const sealed = s.systems.length > 0 && this.sealer.isEncryptionAvailable();
		const shape: FileShapeV2 = {
			version: 2,
			sealed,
			systems: s.systems.map((sys) => ({
				id: sys.id,
				name: sys.name,
				origin: sealed ? this.sealer.encryptString(sys.origin).toString('base64') : sys.origin,
				partition: sys.partition
			})),
			activeSystemId: s.activeSystemId,
			defaultLinkSystemId: s.defaultLinkSystemId,
			launchAtLogin: s.launchAtLogin,
			protocols: s.protocols,
			confirmLinks: s.confirmLinks,
			hotkeys: { ...s.hotkeys },
			callPage: s.callPage,
			callPageTrigger: s.callPageTrigger,
			windowBounds: { ...s.windowBounds },
			mini: s.mini,
			faxPrinter: s.faxPrinter,
			faxBackground: s.faxBackground,
			faxUsed: s.faxUsed
		};
		fs.mkdirSync(path.dirname(this.file), { recursive: true, mode: 0o700 });
		const tmp = `${this.file}.tmp`;
		fs.writeFileSync(tmp, JSON.stringify(shape, null, 2), { mode: 0o600 });
		fs.renameSync(tmp, this.file);
	}
}
