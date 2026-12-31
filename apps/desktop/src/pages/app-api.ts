/** What the app's own pages get from pages-preload.ts and preload.ts (offline). */

import type { CallPageTrigger, HotkeySettings } from '../config.ts';
import type { HotkeyAction, HotkeyError } from '../hotkey.ts';
import type { FaxPrinterStatus } from '../fax/fax-view.ts';
import { applyDesktopTheme, type DesktopTheme } from '../theme.ts';
import type { TrayStatus } from '../tray-model.ts';

export interface Texts {
	lang: string;
	dir: 'ltr' | 'rtl';
	texts: Record<string, string>;
	theme?: DesktopTheme | null;
}

export type CheckResult =
	| { ok: true; origin: string; version: string }
	| { ok: false; error: 'address' | 'unreachable' | 'not_neopbx' };

export interface SystemEntryView {
	id: string;
	name: string;
	origin: string;
	active: boolean;
	status: TrayStatus;
	offline: boolean;
}

export interface AppSettings {
	systems: SystemEntryView[];
	activeSystemId: string;
	defaultLinkSystemId: string;
	launchAtLogin: boolean;
	protocols: boolean;
	confirmLinks: boolean;
	hotkeys: HotkeySettings;
	hotkeyConflicts: Partial<Record<HotkeyAction, HotkeyError>>;
	callPage: string;
	callPageTrigger: CallPageTrigger;
	/** The dial shortcut reads the selection (Linux), not the clipboard */
	selection: boolean;
	version: string;
	faxPrinter: boolean;
	faxBackground?: boolean;
	faxPrinterStatus: FaxPrinterStatus;
}

export interface SaveSettingsPayload {
	launchAtLogin?: boolean;
	protocols?: boolean;
	confirmLinks?: boolean;
	defaultLinkSystemId?: string;
	hotkeys?: HotkeySettings;
	callPage?: string;
	callPageTrigger?: CallPageTrigger;
	faxPrinter?: boolean;
	faxBackground?: boolean;
}

export interface SaveSettingsResult {
	ok: boolean;
	error?: string;
	hotkeys?: HotkeySettings;
	hotkeyConflicts?: Partial<Record<HotkeyAction, HotkeyError>>;
	callPage?: string;
	callPageTrigger?: CallPageTrigger;
	faxPrinterStatus?: FaxPrinterStatus;
}

export interface IncomingAlertItem {
	system_id: string;
	system_name: string;
	call_id: string;
	number: string;
	name: string;
	multi_system: boolean;
	other_call_active: boolean;
	/** The caller's profile picture as a data address, when it has loaded */
	picture?: string;
	/** The picture is still loading (main process only) */
	picture_pending?: string;
	/** Active package theme of the phone system the call originates from */
	theme?: DesktopTheme | null;
}

export interface LinkPromptPayload {
	promptId: string;
	number: string;
	formatted: string;
	scheme: 'tel' | 'callto' | 'sip';
	emergency: boolean;
	targetSystemId: string;
	systems: Array<{ id: string; name: string }>;
}

export interface HidDeviceView {
	deviceId: string;
	name: string;
	vendorId: number;
	productId: number;
}

export interface HidPickerPayload {
	systemName: string;
	devices: HidDeviceView[];
}

export interface ScreenSourceView {
	id: string;
	name: string;
	kind: 'screen' | 'window';
	thumbnailUrl: string;
}

export interface ScreenPickerPayload {
	systemName: string;
	audioSupported: boolean;
	sources: ScreenSourceView[];
}

export interface OfflineInfoPayload {
	systemId: string;
	systemName: string;
	host: string;
	certError: boolean;
	checking: boolean;
	nextRetryAt: number;
}

export interface AppApi {
	texts(): Promise<Texts>;
	check(address: string): Promise<CheckResult>;
	connect(origin: string, name?: string): Promise<{ ok: boolean; error?: string }>;
	settings(): Promise<AppSettings>;
	saveSettings(v: SaveSettingsPayload): Promise<SaveSettingsResult>;
	switchSystem(id: string): Promise<{ ok: boolean }>;
	renameSystem(id: string, name: string): Promise<{ ok: boolean; error?: string }>;
	moveSystem(id: string, delta: -1 | 1): Promise<{ ok: boolean }>;
	removeSystem(id: string): Promise<{ ok: boolean }>;
	saveDiagnostics(): Promise<{ ok: boolean; canceled?: boolean }>;
	faxPrinterSetup(): Promise<FaxPrinterStatus>;
	onRinging(listener: (calls: IncomingAlertItem[]) => void): void;
	callAction(a: { action: 'answer' | 'decline'; call_id: string; system_id: string }): void;
	onLinkPrompt(listener: (payload: LinkPromptPayload) => void): void;
	linkDecision(d: {
		promptId: string;
		action: 'call' | 'prefill' | 'cancel';
		systemId?: string;
		rememberDefault?: boolean;
	}): void;
	onHidDevices(listener: (payload: HidPickerPayload) => void): void;
	pickHidDevice(deviceId: string | null): void;
	onScreenSources(listener: (payload: ScreenPickerPayload) => void): void;
	pickScreenSource(choice: { sourceId: string; shareAudio: boolean } | null): void;
}

export interface OfflineApi {
	texts(): Promise<Texts>;
	info(): Promise<OfflineInfoPayload>;
	onInfo(listener: (info: OfflineInfoPayload) => void): () => void;
	retryNow(): Promise<{ ok: boolean }>;
	openSettings(): void;
}

export const appApi = (window as unknown as { neopbxApp: AppApi }).neopbxApp;
export const offlineApi = (window as unknown as { neopbxOffline: OfflineApi }).neopbxOffline;

/** Loads the texts, sets lang/dir and fills data-t elements. */
export async function setUpTexts(
	getTexts: () => Promise<Texts> = () => appApi.texts()
): Promise<(key: string, vars?: Record<string, string | number>) => string> {
	const { lang, dir, texts, theme } = await getTexts();
	document.documentElement.lang = lang;
	document.documentElement.dir = dir;
	applyDesktopTheme(document, theme ?? null);
	const t = (key: string, vars?: Record<string, string | number>) => {
		let s = texts[key] ?? key;
		for (const [k, v] of Object.entries(vars ?? {})) s = s.split(`{${k}}`).join(String(v));
		return s;
	};
	for (const el of document.querySelectorAll<HTMLElement>('[data-t]')) el.textContent = t(el.dataset.t!);
	return t;
}
