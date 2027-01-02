/**
 * The NeoPBX desktop app's main process (docs/apps.md).
 *
 * Hosts any number of NeoPBX phone systems simultaneously, each in its own
 * isolated Electron session partition and BrowserWindow so every system stays
 * signed in, registered and ready to ring. One system is shown at a time;
 * switching copies the window bounds and swaps visibility without reloading or
 * dropping calls on background systems.
 *
 * Security follows Electron's checklist: sandboxed renderers with context
 * isolation and no Node.js, strict CSP on geopaged neopbx-app:// pages,
 * per-system origin pinning for navigation and permissions, explicit choosers
 * for WebHID and desktopCapturer, certificate errors never clicked through,
 * validated IPC on both sides and redacted diagnostics logs.
 */

import {
	app,
	BrowserWindow,
	clipboard,
	desktopCapturer,
	dialog,
	globalShortcut,
	ipcMain,
	Menu,
	nativeImage,
	net,
	Notification,
	powerMonitor,
	powerSaveBlocker,
	protocol,
	safeStorage,
	screen,
	session,
	shell,
	Tray,
	type DesktopCapturerSource,
	type HIDDevice,
	type IpcMainEvent,
	type IpcMainInvokeEvent,
	type MenuItemConstructorOptions,
	type Session,
	type WebContents
} from 'electron';
import crypto from 'node:crypto';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import table from 'neopbx:strings';
import { autostartEntry, autostartFile, FAX_ENTRY, faxSignInItem } from './autostart.ts';
import { retryDelayMs } from './backoff.ts';
import { renderOverlayBadgeBitmap, renderTrayIconBitmap } from './badge.ts';
import {
	CHANNEL,
	deviceNameHint,
	readCallAction,
	readCallId,
	readIncomingAction,
	readState,
	readSystemId,
	USER_STATUSES,
	waitsForAnother,
	type BesideQuestion,
	type CallAction,
	type DesktopState,
	type DialRequest,
	type RecentNumber,
	type StatusNames,
	type SystemLifecycleEvent,
	type UserStatus
} from './bridge.ts';
import { CallPageTracker } from './call-page.ts';
import { EmergencyQuestion, type Turn } from './emergency-question.ts';
import { isMiniRequest, MINI_FRAME, miniBounds } from './mini.ts';
import {
	clampToArea,
	MIN_WINDOW_HEIGHT,
	MIN_WINDOW_WIDTH,
	recordBounds,
	restoreBounds,
	type DisplayArea
} from './bounds.ts';
import { Config, readCallPage, type CallPageTrigger, type HotkeySettings, type Settings } from './config.ts';
import { DiagnosticsLog, formatDiagnosticsReport } from './diagnostics.ts';
import { detectSystemDoNotDisturb, shouldShowIncomingCall } from './dnd.ts';
import { registerHotkeys, validateHotkeys, type HotkeyAction, type HotkeyError } from './hotkey.ts';
import { checkEmergency, EmergencyLists, fetchEmergencyList } from './emergency-lists.ts';
import { decideLinkAction, inArrivalOrder } from './links.ts';
import { hasExternalNetwork, networkFingerprint } from './network.ts';
import { actionFromNotificationIndex, buildIncomingNotification, RingingOrder } from './notifications.ts';
import { formatDisplayNumber, linkInArgs, NO_LIST, numberInText, numberOfLink } from './numbers.ts';
import { fetchPicture, PICTURE_WAIT_MS, pictureDataUrl } from './pictures.ts';
import type {
	HidPickerPayload,
	IncomingAlertItem,
	LinkPromptPayload,
	OfflineInfoPayload,
	ScreenPickerPayload
} from './pages/app-api.ts';
import {
	allowDevicePermission,
	allowDisplayCapture,
	allowPermission,
	APP_SCHEME,
	canSwitchSystemFromRenderer,
	canUseBridgeFrame,
	checkPermission,
	decideNavigation,
	externalUrl,
	hidDeviceKey,
	isAppPage,
	isLoopbackOrigin,
	parseOrigin,
	SSO_WINDOW_MS,
	startsSignIn
} from './policy.ts';
import { checkServer, serverOrigin } from './server.ts';
import { pickLanguage, RTL, translator, type T } from './strings.ts';
import {
	activeSystem,
	addSystem,
	buildSystemsSnapshot,
	moveSystem,
	removeSystem,
	renameSystem,
	windowTitle,
	type PhoneSystem,
	type SystemRuntimeInfo
} from './systems.ts';
import {
	aggregateTrayState,
	badgeTotal,
	formatBadgeLabel,
	mergeRecentNumbers,
	TRAY_STATUS_KEY,
	trayStatus
} from './tray-model.ts';
import { NoUpdater, type Updater } from './updater.ts';
import { registerFaxBridge } from './fax/fax-bridge.ts';
import { FaxService } from './fax/fax-service.ts';
import { faxSecretStore } from './fax/fax-secret.ts';
import { QuitQuestion } from './fax/fax-quit.ts';
import { onSessionEnd, watchSessionEnd } from './session-end.ts';
import { programPath } from './fax/fax-printer-link.ts';
import { policyPath, readPolicy, type ManagedPolicy } from './managed-policy.ts';
import { callerWebPreferences } from './webprefs.ts';
import { LoadWatch } from './load-watch.ts';

const argv = process.argv;
const arg = (name: string) => argv.find((a) => a.startsWith(`--${name}=`))?.slice(name.length + 3);

// --profile=DIR keeps the app's data in DIR (several profiles, tests)
const profile = arg('profile');
const faxBackgroundAvailable = app.isPackaged && !profile;
if (profile) app.setPath('userData', path.resolve(profile));

protocol.registerSchemesAsPrivileged([{ scheme: APP_SCHEME, privileges: { standard: true, secure: true } }]);
app.enableSandbox();
// In a call Chromium answers for made-up names of the computer (mDNS), which hide its address from
// web pages until they may use the microphone. That makes Windows Firewall ask during the first call,
// and the only pages with calls here are the person's own phone systems.
if (process.platform === 'win32')
	app.commandLine.appendSwitch('disable-features', 'WebRtcHideLocalIpsWithMdns');

const PAGES = path.join(__dirname, 'pages');
const CSP =
	"default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'";
const TYPES: Record<string, string> = {
	html: 'text/html; charset=utf-8',
	js: 'text/javascript',
	css: 'text/css',
	png: 'image/png',
	woff2: 'font/woff2'
};

interface SystemHost {
	system: PhoneSystem;
	window: BrowserWindow;
	session: Session;
	loaded: boolean;
	offline: boolean;
	certError: boolean;
	checking: boolean;
	retryAttempt: number;
	nextRetryAt: number;
	retryTimer: NodeJS.Timeout | null;
	ssoUntil: number;
	state: DesktopState | null;
	/** When the page's process last ended by itself (0: never): it is loaded again once a minute at most */
	pageGoneAt: number;
	pendingDial: DialRequest[];
	grantedHidKeys: Set<string>;
	localRecents: RecentNumber[];
	extensionId: string;
	fetchedStatus: UserStatus | null;
	fetchedStatusNames: StatusNames | null;
	/** The system's pages the app loads into the window, started again when one never arrives */
	loads: LoadWatch;
}

interface PendingLink {
	promptId: string;
	number: string;
	scheme: 'tel' | 'callto' | 'sip';
	emergency: boolean;
	targetSystemId: string;
}

interface PendingHid {
	host: SystemHost;
	devices: HIDDevice[];
	resolve: (deviceId: string) => void;
	cleanup: () => void;
}

interface PendingScreen {
	host: SystemHost;
	sources: DesktopCapturerSource[];
	audioSupported: boolean;
	resolve: (streams: Electron.Streams | null) => void;
}

let config: Config;
let settings: Settings;
let faxService: FaxService | null = null;
let policy: ManagedPolicy = {};
let faxRefreshTimer: NodeJS.Timeout | null = null;
let diagnostics: DiagnosticsLog;
/** Each phone system's emergency numbers, kept for when it cannot be reached (#1258) */
let emergencyLists: EmergencyLists | null = null;
let tr: T = translator(table, 'en');
let lang = 'en';

const hosts = new Map<string, SystemHost>();
const hostByContents = new Map<number, SystemHost>();
const appPageContents = new Set<number>();
const guardedPartitions = new Map<string, SystemHost>();
const initializedPartitions = new Set<string>();
const thumbnailCache = new Map<string, Buffer>();
const activeNotifications = new Map<string, Notification>();
const callPageTracker = new CallPageTracker();

let setupWin: BrowserWindow | null = null;
let incomingWin: BrowserWindow | null = null;
const ringingOrder = new RingingOrder();
let linkConfirmWin: BrowserWindow | null = null;
let hidPickerWin: BrowserWindow | null = null;
let screenPickerWin: BrowserWindow | null = null;
let pendingLink: PendingLink | null = null;
let pendingHid: PendingHid | null = null;
let pendingScreen: PendingScreen | null = null;
let pendingStartupLink: string | null = null;

let tray: Tray | null = null;
let baseTrayIcon: { bgra: Buffer; width: number; height: number } | null = null;
let lastChecked = '';
let appReady = false;
let quitting = false;
/** Printouts the fax printer holds: named in the tray, asked about on quit */
let printoutsHeld = 0;
/** Asked at quit while printouts wait: they live only in the printer program */
const quitQuestion = new QuitQuestion(
	() => tr,
	async (o) => (await dialog.showMessageBox({ type: 'question', ...o })).response,
	() => app.quit()
);
/** The question a page shows beside its emergency call now */
let besideAsked: {
	systemId: string;
	question: BesideQuestion;
	shown: () => void;
	answer: (take: boolean) => void;
} | null = null;
let besideCount = 0;
/** Asked before a page takes a call beside an emergency call on another phone system */
const emergencyQuestion = new EmergencyQuestion(
	() => [...hosts.values()].map((h) => [h.system.id, h.offline ? null : h.state] as const),
	(systemId, shown, over) =>
		new Promise((answer, fail) => {
			const window = hosts.get(systemId)?.window;
			if (!window || window.isDestroyed()) return fail(new Error('no page to ask on'));
			const tell = (question: BesideQuestion | null) => {
				if (!window.isDestroyed()) window.webContents.send(CHANNEL.besideChange, question);
			};
			const asked = (besideAsked = {
				systemId,
				question: { id: ++besideCount },
				shown: () => {
					shown();
					// Only now: a page that shows nothing must not cover the person's own
					switchToSystem(systemId, { show: true, focus: true });
				},
				answer
			});
			over.addEventListener('abort', () => {
				if (besideAsked === asked) besideAsked = null;
				tell(null);
				answer(false);
			});
			tell(asked.question);
		})
);
let hotkeyConflicts: Partial<Record<HotkeyAction, HotkeyError>> = {};
let dndActive = false;
let networkOnline = true;
let lastNetworkFingerprint = '';
let powerBlockerId: number | null = null;
let boundsTimer: NodeJS.Timeout | null = null;
let networkTimer: NodeJS.Timeout | null = null;
let dndTimer: NodeJS.Timeout | null = null;

// Updates wait for signed releases (updater.ts, decision P60)
const updater: Updater = new NoUpdater();
void updater;

/** The repository's version written by build.ts; packaged version otherwise. */
function version(): string {
	try {
		const v = (
			JSON.parse(fs.readFileSync(path.join(__dirname, 'version.json'), 'utf8')) as { version?: unknown }
		).version;
		if (typeof v === 'string' && v) return v;
	} catch {
		/* no build file */
	}
	return app.getVersion();
}

const appUrl = (page: string, query = '') => `${APP_SCHEME}://pages/${page}.html${query}`;
const icon = (size: 16 | 32 | 64) => nativeImage.createFromPath(path.join(PAGES, `app-icon-${size}.png`));

function getActiveHost(): SystemHost | null {
	const active = activeSystem(settings.systems, settings.activeSystemId);
	return active ? (hosts.get(active.id) ?? null) : null;
}

function runtimeMap(): Map<string, SystemRuntimeInfo> {
	const map = new Map<string, SystemRuntimeInfo>();
	for (const sys of settings.systems) {
		const host = hosts.get(sys.id);
		const st = host?.state ?? null;
		map.set(sys.id, {
			status: host?.offline ? 'offline' : trayStatus(st),
			inCall: st?.in_call ?? false,
			ringingCount: st?.ringing.length ?? 0,
			unreadCount: host?.offline ? 0 : badgeTotal([st])
		});
	}
	return map;
}

function stateMap(): Map<string, DesktopState | null> {
	const map = new Map<string, DesktopState | null>();
	for (const sys of settings.systems) {
		const host = hosts.get(sys.id);
		map.set(sys.id, host?.offline ? null : (host?.state ?? null));
	}
	return map;
}

function displayAreas(): { displays: DisplayArea[]; primary: DisplayArea } {
	const all = screen.getAllDisplays().map((d) => d.workArea);
	const primary = screen.getPrimaryDisplay().workArea;
	return { displays: all.length ? all : [primary], primary };
}

const OFFLINE_ASSETS = new Set(['offline.html', 'offline.js', 'page.css', 'app-icon-64.png']);

function handleAppSchemeRequest(req: Request, offlineOnly: boolean): Response | Promise<Response> {
	const u = new URL(req.url);
	if (u.host !== 'pages') return new Response('Not found', { status: 404 });
	const name = u.pathname.replace(/^\/+/, '');
	const thumb = /^thumbnails\/([a-f0-9]{16,32})\.png$/.exec(name);
	if (thumb) {
		if (offlineOnly) return new Response('Not found', { status: 404 });
		const buf = thumbnailCache.get(thumb[1]!);
		if (!buf) return new Response('Not found', { status: 404 });
		return new Response(new Uint8Array(buf), {
			headers: { 'Content-Type': 'image/png', 'Content-Security-Policy': CSP, 'Cache-Control': 'no-store' }
		});
	}
	const isFont = /^fonts\/IBMPlexSans-[a-z-]+\.woff2$/.test(name);
	const isAsset = offlineOnly ? OFFLINE_ASSETS.has(name) : /^[a-z0-9-]+\.(html|js|css|png)$/.test(name);
	if (!isFont && !isAsset) return new Response('Not found', { status: 404 });
	const ext = name.split('.').pop() ?? '';
	const fullPath = path.resolve(PAGES, name);
	if (!fullPath.startsWith(PAGES + path.sep)) return new Response('Not found', { status: 404 });
	try {
		const body = fs.readFileSync(fullPath);
		return new Response(body, { headers: { 'Content-Type': TYPES[ext]!, 'Content-Security-Policy': CSP } });
	} catch {
		return new Response('Not found', { status: 404 });
	}
}

/** Serves neopbx-app://pages/* and transient neopbx-app://pages/thumbnails/* under strict CSP. */
function serveAppPages(): void {
	protocol.handle(APP_SCHEME, (req) => handleAppSchemeRequest(req, false));
}

/** Hardens every newly created WebContents based on its role (server vs app-page). */
function hardenContents(contents: WebContents): void {
	contents.on('will-attach-webview', (e) => e.preventDefault());
	contents.setWindowOpenHandler(({ url, frameName }) => {
		if (appPageContents.has(contents.id)) return { action: 'deny' };
		// The web caller's mini window: a blank window of the page's own origin it draws the call into
		const host = hostByContents.get(contents.id);
		const mainUrl = host && !host.window.isDestroyed() ? host.window.webContents.mainFrame.url : '';
		if (host && parseOrigin(mainUrl) === host.system.origin && isMiniRequest(url, frameName, true)) {
			const b = miniBounds(
				settings.mini,
				screen.getAllDisplays().map((d) => d.workArea),
				screen.getPrimaryDisplay().workArea,
				RTL.has(lang)
			);
			return {
				action: 'allow',
				overrideBrowserWindowOptions: {
					...b,
					title: 'NeoPBX',
					icon: icon(64),
					alwaysOnTop: true,
					resizable: false,
					minimizable: false,
					maximizable: false,
					fullscreenable: false,
					skipTaskbar: true,
					autoHideMenuBar: true,
					webPreferences: {
						sandbox: true,
						contextIsolation: true,
						nodeIntegration: false,
						webSecurity: true,
						allowRunningInsecureContent: false,
						experimentalFeatures: false,
						webviewTag: false,
						navigateOnDragDrop: false,
						backgroundThrottling: false
					}
				}
			};
		}
		if (externalUrl(url)) void shell.openExternal(url);
		return { action: 'deny' };
	});
	const guard = (details: { preventDefault(): void; url: string; isMainFrame: boolean }) => {
		const { url, isMainFrame } = details;
		const isAppWin = appPageContents.has(contents.id);
		if (isAppWin) {
			if (!isMainFrame || decideNavigation(url, null, 0, Date.now(), 'app-page') !== 'allow')
				details.preventDefault();
			return;
		}
		const host = hostByContents.get(contents.id);
		const server = host?.system.origin ?? null;
		const now = Date.now();
		if (isMainFrame && host && startsSignIn(url, server)) host.ssoUntil = now + SSO_WINDOW_MS;
		const d = decideNavigation(url, server, host?.ssoUntil ?? 0, now, 'server');
		if (d === 'allow') {
			if (isMainFrame && host && server && parseOrigin(url) === server && !startsSignIn(url, server)) {
				host.ssoUntil = 0;
			}
			return;
		}
		details.preventDefault();
		if (isMainFrame && d === 'external') void shell.openExternal(url);
	};
	contents.on('will-frame-navigate', guard);
	contents.on('will-redirect', guard);
}

/** Configures strict default session (app pages) and per-system session permissions. */
function guardDefaultSession(): void {
	session.defaultSession.setPermissionRequestHandler((_wc, _p, callback) => callback(false));
	session.defaultSession.setPermissionCheckHandler(() => false);
	session.defaultSession.setDevicePermissionHandler(() => false);
	session.defaultSession.setDisplayMediaRequestHandler((_req, callback) => callback(null));
	session.defaultSession.on('select-usb-device', (event, _details, callback) => {
		event.preventDefault();
		callback();
	});
	session.defaultSession.on('select-serial-port', (event, _ports, _wc, callback) => {
		event.preventDefault();
		callback('');
	});
}

function guardSystemSession(host: SystemHost): void {
	const part = host.system.partition;
	guardedPartitions.set(part, host);
	if (initializedPartitions.has(part)) return;
	initializedPartitions.add(part);

	const ses = host.session;
	const current = () => guardedPartitions.get(part) ?? null;

	if (!ses.protocol.isProtocolHandled(APP_SCHEME)) {
		ses.protocol.handle(APP_SCHEME, (req) => handleAppSchemeRequest(req, true));
	}

	ses.setPermissionRequestHandler((wc, permission, callback, details) => {
		const h = current();
		if (!h) return callback(false);
		const media = 'mediaTypes' in details ? (details.mediaTypes ?? []) : [];
		const securityOrigin =
			'securityOrigin' in details && typeof details.securityOrigin === 'string'
				? details.securityOrigin
				: undefined;
		const mainFrameUrl = wc?.mainFrame?.url || undefined;
		const ok = allowPermission(permission, details.requestingUrl, h.system.origin, media, {
			securityOrigin,
			mainFrameUrl
		});
		if (!ok) diagnostics.warn('permission.denied', `permission=${permission}`);
		callback(ok);
	});

	ses.setPermissionCheckHandler((wc, permission, origin, details) => {
		const h = current();
		if (!h) return false;
		return checkPermission(permission, origin, h.system.origin, {
			mediaType: details.mediaType,
			embeddingOrigin: details.embeddingOrigin,
			securityOrigin: details.securityOrigin,
			requestingUrl: details.requestingUrl,
			mainFrameUrl: wc?.mainFrame?.url || undefined
		});
	});

	ses.setDevicePermissionHandler((details) => {
		const h = current();
		if (!h) return false;
		const key = details.deviceType === 'hid' ? hidDeviceKey(details.device as HIDDevice) : null;
		return allowDevicePermission(details.deviceType, details.origin, h.system.origin, h.grantedHidKeys, key);
	});

	ses.on('hid-device-revoked', (_e, details) => {
		const h = current();
		if (!h) return;
		const key = hidDeviceKey(details.device);
		if (key) h.grantedHidKeys.delete(key);
	});

	ses.on('select-hid-device', (event, details, callback) => {
		event.preventDefault();
		const h = current();
		const mainUrl = h && !h.window.isDestroyed() ? h.window.webContents.mainFrame.url : '';
		if (
			!h ||
			!details.frame ||
			parseOrigin(details.frame.url) !== h.system.origin ||
			parseOrigin(mainUrl) !== h.system.origin
		) {
			diagnostics.warn('hid.denied', 'origin_mismatch');
			callback('');
			return;
		}
		openHidPicker(h, details.deviceList, (deviceId) => callback(deviceId));
	});

	ses.on('select-usb-device', (event, _details, callback) => {
		event.preventDefault();
		callback();
	});

	ses.on('select-serial-port', (event, _ports, _wc, callback) => {
		event.preventDefault();
		callback('');
	});

	ses.setDisplayMediaRequestHandler(async (request, callback) => {
		const h = current();
		const mainFrameUrl = h && !h.window.isDestroyed() ? h.window.webContents.mainFrame.url : undefined;
		if (
			!h ||
			!allowDisplayCapture(request.securityOrigin, request.frame?.url, h.system.origin, mainFrameUrl)
		) {
			diagnostics.warn('screen.denied', 'origin_mismatch');
			callback(null);
			return;
		}
		try {
			const sources = await desktopCapturer.getSources({
				types: ['screen', 'window'],
				thumbnailSize: { width: 320, height: 180 }
			});
			openScreenPicker(h, sources, request.audioRequested && process.platform === 'win32', callback);
		} catch {
			diagnostics.warn('screen.error', 'capture_sources_failed');
			callback(null);
		}
	});
}

function pageWindow(opts: Electron.BrowserWindowConstructorOptions): BrowserWindow {
	const win = new BrowserWindow({
		icon: icon(64),
		autoHideMenuBar: true,
		...opts,
		webPreferences: {
			preload: path.join(__dirname, 'pages-preload.cjs'),
			contextIsolation: true,
			sandbox: true,
			nodeIntegration: false,
			webSecurity: true,
			allowRunningInsecureContent: false,
			experimentalFeatures: false,
			webviewTag: false,
			navigateOnDragDrop: false,
			spellcheck: false
		}
	});
	const id = win.webContents.id;
	appPageContents.add(id);
	win.on('closed', () => appPageContents.delete(id));
	return win;
}

function offlinePayload(host: SystemHost): OfflineInfoPayload {
	let hostName = '';
	try {
		hostName = new URL(host.system.origin).host;
	} catch {
		hostName = host.system.name;
	}
	return {
		systemId: host.system.id,
		systemName: host.system.name,
		host: hostName,
		certError: host.certError,
		checking: host.checking,
		nextRetryAt: host.nextRetryAt
	};
}

function pushOfflineInfo(host: SystemHost): void {
	if (host.offline && !host.window.isDestroyed()) {
		host.window.webContents.send(CHANNEL.offlineInfo, offlinePayload(host));
	}
}

function clearRetryTimer(host: SystemHost): void {
	if (host.retryTimer) {
		clearTimeout(host.retryTimer);
		host.retryTimer = null;
	}
}

function scheduleRetry(host: SystemHost): void {
	clearRetryTimer(host);
	if (!host.offline || quitting || host.window.isDestroyed()) return;
	const delay = retryDelayMs(host.retryAttempt);
	host.nextRetryAt = Date.now() + delay;
	pushOfflineInfo(host);
	host.retryTimer = setTimeout(() => {
		host.retryTimer = null;
		void attemptReconnect(host);
	}, delay);
}

async function attemptReconnect(host: SystemHost): Promise<boolean> {
	if (quitting || host.window.isDestroyed() || !hosts.has(host.system.id)) return false;
	clearRetryTimer(host);
	host.checking = true;
	host.nextRetryAt = 0;
	pushOfflineInfo(host);
	const check = await checkServer(
		host.system.origin,
		(u, init) => host.session.fetch(String(u), init),
		8_000
	);
	host.checking = false;
	if (quitting || host.window.isDestroyed() || !hosts.has(host.system.id)) return false;
	if (check.ok) {
		host.certError = false;
		host.retryAttempt = 0;
		host.offline = false;
		diagnostics.info('system.reconnecting', `id=${host.system.id}`);
		host.loads.load(`${host.system.origin}/phone`);
		return true;
	}
	host.retryAttempt += 1;
	scheduleRetry(host);
	return false;
}

function enterOffline(host: SystemHost, certError: boolean): void {
	if (quitting || host.window.isDestroyed()) return;
	const wasOffline = host.offline;
	host.offline = true;
	host.loaded = false;
	host.certError = host.certError || certError;
	host.state = null;
	updateAllUi();
	host.loads.settled();
	if (!wasOffline) {
		diagnostics.warn('system.offline', `id=${host.system.id} cert=${host.certError}`);
		void host.window.loadURL(appUrl('offline'));
	}
	scheduleRetry(host);
}

function saveWindowBoundsDebounced(win: BrowserWindow): void {
	if (boundsTimer) clearTimeout(boundsTimer);
	boundsTimer = setTimeout(() => {
		boundsTimer = null;
		if (quitting || win.isDestroyed() || win.isMinimized() || !win.isVisible()) return;
		const rect = win.isMaximized() ? win.getNormalBounds() : win.getBounds();
		const display = screen.getDisplayMatching(rect);
		settings = {
			...settings,
			windowBounds: recordBounds(settings.windowBounds, display.workArea, {
				x: rect.x,
				y: rect.y,
				width: rect.width,
				height: rect.height,
				maximized: win.isMaximized()
			})
		};
		config.save(settings);
	}, 400);
}

/** Creates and loads a BrowserWindow for one phone system in its own partition. */
function createSystemHost(system: PhoneSystem, show: boolean): SystemHost {
	const existing = hosts.get(system.id);
	if (existing) return existing;

	const { displays, primary } = displayAreas();
	const bounds = restoreBounds(settings.windowBounds, displays, primary);
	const ses = session.fromPartition(system.partition);

	const win = new BrowserWindow({
		x: bounds.x,
		y: bounds.y,
		width: bounds.width,
		height: bounds.height,
		minWidth: MIN_WINDOW_WIDTH,
		minHeight: MIN_WINDOW_HEIGHT,
		title: `${system.name} - NeoPBX`,
		icon: icon(64),
		show: false,
		autoHideMenuBar: false,
		// The computer's name names the app's device on each server
		// ("Desktop app on clara-laptop", docs/own-devices.md).
		webPreferences: callerWebPreferences(system.partition, path.join(__dirname, 'preload.cjs'), [
			`--neopbx-server=${system.origin}`,
			`--neopbx-system-id=${system.id}`,
			`--neopbx-device-name=${deviceNameHint(os.hostname())}`
		])
	});
	win.webContents.setBackgroundThrottling(false);

	const host: SystemHost = {
		system,
		window: win,
		session: ses,
		loaded: false,
		offline: false,
		certError: false,
		checking: false,
		retryAttempt: 0,
		nextRetryAt: 0,
		retryTimer: null,
		ssoUntil: 0,
		state: null,
		pageGoneAt: 0,
		pendingDial: [],
		grantedHidKeys: new Set(),
		localRecents: [],
		extensionId: '',
		fetchedStatus: null,
		fetchedStatusNames: null,
		loads: new LoadWatch({
			load: (url) => {
				// A load that does not arrive is said by did-fail-load, or by the watch
				if (!win.isDestroyed()) win.loadURL(url).catch(() => undefined);
			},
			pending: () => !win.isDestroyed() && win.webContents.isLoadingMainFrame(),
			stuck: (url, attempt) =>
				diagnostics.warn(
					'system.load_stuck',
					`id=${system.id} path=${new URL(url).pathname} attempt=${attempt}`
				),
			giveUp: () => enterOffline(host, false),
			later: (run, ms) => {
				const t = setTimeout(run, ms);
				return { cancel: () => clearTimeout(t) };
			}
		})
	};

	const wcId = win.webContents.id;
	hosts.set(system.id, host);
	hostByContents.set(wcId, host);
	guardSystemSession(host);

	if (show) {
		if (bounds.maximized) win.maximize();
		win.show();
	}

	win.on('close', (e) => {
		if (!quitting) {
			e.preventDefault();
			win.hide();
		}
	});
	win.webContents.on('did-create-window', (miniWin, details) => {
		if (details.frameName !== MINI_FRAME) return;
		miniWin.setAlwaysOnTop(true, 'floating');
		miniWin.setVisibleOnAllWorkspaces(true);
		// Remember where the person moved it, once the move is over
		let timer: ReturnType<typeof setTimeout> | undefined;
		miniWin.on('move', () => {
			clearTimeout(timer);
			timer = setTimeout(() => {
				if (miniWin.isDestroyed()) return;
				const [x, y] = miniWin.getPosition();
				if (x === undefined || y === undefined) return;
				settings = { ...settings, mini: { x, y } };
				config.save(settings);
			}, 300);
		});
	});
	win.on('move', () => {
		if (settings.activeSystemId === host.system.id) saveWindowBoundsDebounced(win);
	});
	win.on('resize', () => {
		if (settings.activeSystemId === host.system.id) saveWindowBoundsDebounced(win);
	});
	win.on('maximize', () => {
		if (settings.activeSystemId === host.system.id) saveWindowBoundsDebounced(win);
	});
	win.on('unmaximize', () => {
		if (settings.activeSystemId === host.system.id) saveWindowBoundsDebounced(win);
	});
	win.on('focus', updateIncomingWindow);
	win.on('blur', updateIncomingWindow);
	win.on('hide', updateIncomingWindow);
	win.on('closed', () => {
		host.loads.settled();
		clearRetryTimer(host);
		hostByContents.delete(wcId);
		hosts.delete(system.id);
	});

	win.webContents.on('did-finish-load', () => {
		const currentUrl = win.webContents.getURL();
		if (isAppPage(currentUrl, 'offline.html')) {
			pushOfflineInfo(host);
			return;
		}
		// Never let the error-page did-finish-load that follows did-fail-load clear offline mode
		if (!host.offline && parseOrigin(currentUrl) === host.system.origin) {
			host.loaded = true;
			host.certError = false;
			host.retryAttempt = 0;
			clearRetryTimer(host);
			for (const r of host.pendingDial.splice(0)) win.webContents.send(CHANNEL.dial, r);
			win.webContents.send(
				CHANNEL.systemsChange,
				buildSystemsSnapshot(settings.systems, settings.activeSystemId, runtimeMap())
			);
			win.webContents.send(CHANNEL.systemEvent, { type: 'dnd', quiet: dndActive });
			void refreshSystemStatusFromServer(host);
			void refreshEmergencyList(host);
			updateAllUi();
			scheduleFaxRefresh();
		}
	});
	// Signing in and out moves the web app within its own page
	win.webContents.on('did-navigate-in-page', (_e, _url, isMainFrame) => {
		if (isMainFrame) scheduleFaxRefresh();
	});

	win.webContents.on('did-fail-load', (_e, code, _desc, validatedURL, isMainFrame) => {
		// -3 is ERR_ABORTED (navigation replaced or stopped intentionally)
		if (!isMainFrame || code === -3) return;
		host.loads.settled();
		if (isAppPage(validatedURL)) return;
		const isCertErr = code <= -200 && code >= -299;
		enterOffline(host, isCertErr);
	});

	// What a page reported ends with it: its calls are gone, an emergency call too
	const pageGone = () => {
		host.state = null;
		updateAllUi();
	};
	win.webContents.on('render-process-gone', (_e, details) => {
		diagnostics.warn('system.page_gone', `id=${system.id} reason=${details.reason}`);
		pageGone();
		if (quitting || host.offline || Date.now() - host.pageGoneAt < PAGE_GONE_AGAIN_MS) return;
		host.pageGoneAt = Date.now();
		host.loads.load(`${system.origin}/phone`);
	});
	// A page arrived in the window: what the app loaded, where the person went, or a move inside the page
	win.webContents.on('did-navigate', () => {
		pageGone();
		host.loads.settled();
	});
	win.webContents.on('did-navigate-in-page', (_e, _url, isMainFrame) => {
		if (isMainFrame) host.loads.settled();
	});

	host.loads.load(`${system.origin}/phone`);
	return host;
}

const EXTENSION_ID_RE = /^[A-Za-z0-9_-]{1,64}$/;
const validStatusLabel = (v: unknown): v is string =>
	typeof v === 'string' && [...v].length <= 40 && !/[\u0000-\u001f\u007f]/.test(v);

/** Reads the phone system's emergency numbers, which decide whether a link to a number says it may be one. */
async function refreshEmergencyList(host: SystemHost, timeoutMs?: number): Promise<void> {
	if (host.offline || host.window.isDestroyed()) return;
	const list = await fetchEmergencyList(
		host.system.origin,
		(u, init) => host.session.fetch(u, init),
		timeoutMs
	);
	// A list that counts as none drops the kept one, as in the phone app (#1444)
	if (list === NO_LIST) emergencyLists?.remove(host.system.id);
	else if (list) emergencyLists?.set(host.system.id, list);
}

/**
 * How long a link waits for the phone systems' current emergency lists
 * before the kept ones decide: the country may have changed since a page
 * loaded (#1362).
 */
const LINK_LIST_WAIT_MS = 1_500;
const PAGE_GONE_AGAIN_MS = 60_000;

/** Reads the signed-in user's status from the server so the tray menu reflects it even before caller-ui reports it. */
async function refreshSystemStatusFromServer(host: SystemHost): Promise<void> {
	if (host.offline || host.window.isDestroyed()) return;
	try {
		const res = await host.session.fetch(`${host.system.origin}/api/me/status`, {
			redirect: 'error',
			signal: AbortSignal.timeout(5_000)
		});
		if (!res.ok) return;
		const body = (await res.json()) as {
			data?: {
				extension_id?: unknown;
				status?: unknown;
				names?: { custom_1?: unknown; custom_2?: unknown };
			};
		};
		const d = body.data;
		if (!d) return;
		if (typeof d.extension_id === 'string' && EXTENSION_ID_RE.test(d.extension_id)) {
			host.extensionId = d.extension_id;
		}
		if (typeof d.status === 'string' && (USER_STATUSES as readonly string[]).includes(d.status)) {
			host.fetchedStatus = d.status as UserStatus;
		}
		if (d.names && validStatusLabel(d.names.custom_1) && validStatusLabel(d.names.custom_2)) {
			host.fetchedStatusNames = { custom_1: d.names.custom_1, custom_2: d.names.custom_2 };
		}
		updateTray();
	} catch {
		/* user not signed in or server does not expose status */
	}
}

/** Changes the active system's user status via bridge and (when signed in) via server API. */
async function changeUserStatus(host: SystemHost, nextStatus: UserStatus): Promise<void> {
	host.fetchedStatus = nextStatus;
	if (host.loaded && !host.window.isDestroyed()) {
		host.window.webContents.send(CHANNEL.statusChange, nextStatus);
	}
	updateTray();
	if (!host.extensionId) await refreshSystemStatusFromServer(host);
	if (!host.extensionId || !EXTENSION_ID_RE.test(host.extensionId) || host.offline) return;
	try {
		const stateRes = await host.session.fetch(`${host.system.origin}/api/auth/state`, {
			redirect: 'error',
			signal: AbortSignal.timeout(5_000)
		});
		if (!stateRes.ok) return;
		const stateBody = (await stateRes.json()) as { data?: { csrf_token?: unknown } };
		const csrf = typeof stateBody.data?.csrf_token === 'string' ? stateBody.data.csrf_token : '';
		if (!csrf || csrf.length > 256 || /[\r\n\0]/.test(csrf)) return;
		await host.session.fetch(
			`${host.system.origin}/api/extensions/${encodeURIComponent(host.extensionId)}/status`,
			{
				method: 'PUT',
				redirect: 'error',
				headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf },
				body: JSON.stringify({ status: nextStatus, message: '' }),
				signal: AbortSignal.timeout(5_000)
			}
		);
	} catch {
		diagnostics.warn('status.change_failed', `id=${host.system.id}`);
	}
}

/** Asks the fax printer to look again whether the person may send faxes, once things settled. */
function scheduleFaxRefresh(): void {
	if (!faxService) return;
	if (faxRefreshTimer) clearTimeout(faxRefreshTimer);
	faxRefreshTimer = setTimeout(() => {
		faxRefreshTimer = null;
		void faxService?.refresh();
	}, 2_000);
	faxRefreshTimer.unref();
}

/** Shows a system's window at a path of its web app (the fax list, the sign-in). */
function showSystemAt(systemId: string, at: string): void {
	const host = hosts.get(systemId);
	if (!host || host.window.isDestroyed()) return;
	switchToSystem(systemId, { show: true, focus: true });
	if (!host.offline && /^\/[A-Za-z0-9/_?&=.%-]*$/.test(at)) host.loads.load(`${host.system.origin}${at}`);
}

/** Countries that print on Letter: the printer starts with Letter there. */
const LETTER = new Set([
	'US',
	'CA',
	'MX',
	'PH',
	'CL',
	'CO',
	'VE',
	'GT',
	'CR',
	'PA',
	'DO',
	'PR',
	'SV',
	'NI',
	'HN',
	'BZ'
]);

/**
 * Whether the fax printer runs from the person's sign-in: on Windows only once somebody uses it, or
 * when an earlier version made the entry; elsewhere always.
 */
function faxAtSignIn(): boolean {
	if (process.platform !== 'win32' || settings.faxUsed || policy.faxPrinter === true) return true;
	return app.getLoginItemSettings().launchItems.some((i) => i.name === FAX_ENTRY);
}

function startFaxService(): void {
	const resources = process.resourcesPath ?? '';
	const args: string[] = [];
	// Runs with --profile leave the system's printers alone unless told (the tests)
	if (profile && !argv.includes('--manage-printer')) args.push('--manage=false');
	if (LETTER.has(app.getLocaleCountryCode().toUpperCase())) args.push('--media=letter');
	// The printer's requests in the app's log, for a printer that gets nothing (docs/desktop-fax.md)
	if (process.env.NEOPBX_FAX_PRINTER_DEBUG === '1') args.push('--debug');
	args.push(
		`--icons=${app.isPackaged ? path.join(resources, 'fax-printer', 'icons') : path.join(__dirname, '..', 'build', 'icons')}`
	);
	const program = programPath({
		packaged: app.isPackaged,
		resources,
		appDir: path.join(__dirname, '..'),
		env: process.env,
		platform: process.platform,
		arch: process.arch
	});
	faxService = new FaxService({
		dataDir: app.getPath('userData'),
		program,
		programArgs: args,
		startAtSignIn:
			process.platform === 'win32' && !profile
				? (start) => app.setLoginItemSettings(faxSignInItem(program, start))
				: undefined,
		tr: () => tr,
		systems: () => settings.systems.map((s) => ({ id: s.id, name: s.name, origin: s.origin })),
		fetchFor: (id) => {
			const h = hosts.get(id);
			return h && !h.window.isDestroyed() ? (u, init) => h.session.fetch(u, init) : null;
		},
		offline: (id) => hosts.get(id)?.offline ?? true,
		showSystem: showSystemAt,
		openSettings: () => openSetup('settings'),
		addSystem: () => openSetup('add'),
		icon: () => icon(64),
		info: (ev, detail) => diagnostics.info(ev, detail),
		warn: (ev, detail) => diagnostics.warn(ev, detail),
		settingOn: () => settings.faxPrinter,
		policyAllows: () => policy.faxPrinter !== false,
		quiet: () => dndActive,
		background: faxBackgroundAvailable ? () => settings.faxBackground && faxAtSignIn() : undefined,
		keepsPort: process.platform !== 'win32',
		secret: faxSecretStore(path.join(app.getPath('userData'), 'fax-printer', 'secret.json'), safeStorage),
		activeSystem: () => settings.activeSystemId ?? '',
		bringUp: (id) => {
			// From the tray too, and without loading the page again: a call may run in it
			switchToSystem(id, { show: true, focus: true });
		},
		toPage: (id, ev) => {
			const host = hosts.get(id);
			if (host && !host.window.isDestroyed()) host.window.webContents.send(CHANNEL.faxPrintout, ev);
		},
		printoutsChanged: (count) => {
			printoutsHeld = count;
			updateTray();
			if (count > 0 && !settings.faxUsed) {
				settings = { ...settings, faxUsed: true };
				config.save(settings);
			}
		}
	});
	void faxService.start().catch((e: Error) => diagnostics.warn('fax.start_failed', e.message.slice(0, 200)));
}

function showHostWindow(host: SystemHost, focus = true): void {
	if (host.window.isDestroyed()) return;
	if (host.window.isMinimized()) host.window.restore();
	host.window.show();
	if (focus) host.window.focus();
}

function showMain(): void {
	const host = getActiveHost();
	if (!host) {
		openSetup('first');
		return;
	}
	showHostWindow(host, true);
}

/** Switches the visible phone system without reloading or interrupting calls on any system. */
function switchToSystem(id: string, opts: { show?: boolean; focus?: boolean } = {}): boolean {
	const next = hosts.get(id);
	if (!next || next.window.isDestroyed()) return false;
	const prev = getActiveHost();
	const wasVisible = Boolean(prev && !prev.window.isDestroyed() && prev.window.isVisible());
	const prevBounds = prev && !prev.window.isDestroyed() ? prev.window.getNormalBounds() : null;
	const prevMax = Boolean(prev && !prev.window.isDestroyed() && prev.window.isMaximized());

	settings = { ...settings, activeSystemId: id };
	config.save(settings);

	if (prev && prev !== next && prevBounds) {
		const display = screen.getDisplayMatching(prevBounds);
		const clamped = clampToArea({ ...prevBounds, maximized: prevMax }, display.workArea);
		if (next.window.isMaximized()) next.window.unmaximize();
		next.window.setBounds({
			x: clamped.x,
			y: clamped.y,
			width: clamped.width,
			height: clamped.height
		});
		if (prevMax) next.window.maximize();
	}

	if (opts.show || wasVisible) {
		showHostWindow(next, opts.focus ?? true);
		for (const [otherId, other] of hosts) {
			if (otherId !== id && !other.window.isDestroyed()) other.window.hide();
		}
	}

	broadcastSystems();
	updateAllUi();
	return true;
}

function broadcastSystems(): void {
	const snap = buildSystemsSnapshot(settings.systems, settings.activeSystemId, runtimeMap());
	for (const host of hosts.values()) {
		if (host.loaded && !host.offline && !host.window.isDestroyed()) {
			host.window.webContents.send(CHANNEL.systemsChange, snap);
		}
	}
}

function broadcastLifecycleEvent(ev: SystemLifecycleEvent): void {
	for (const host of hosts.values()) {
		if (host.loaded && !host.offline && !host.window.isDestroyed()) {
			host.window.webContents.send(CHANNEL.systemEvent, ev);
		}
	}
}

function recordLocalRecent(host: SystemHost, number: string, name = ''): void {
	host.localRecents = mergeRecentNumbers(host.localRecents, [{ number, name }], 3);
	updateTray();
}

function dialOnSystem(systemId: string, number: string, call: boolean): void {
	const host = hosts.get(systemId) ?? getActiveHost();
	if (!host) return;
	switchToSystem(host.system.id, { show: true, focus: true });
	recordLocalRecent(host, number);
	const req: DialRequest = { number, call };
	if (host.loaded && !host.offline) host.window.webContents.send(CHANNEL.dial, req);
	else host.pendingDial = [...host.pendingDial.slice(-2), req];
}

function openSetup(mode: 'first' | 'add' | 'settings', address = ''): void {
	const query = `?mode=${mode}${address ? `&address=${encodeURIComponent(address)}` : ''}`;
	if (setupWin && !setupWin.isDestroyed()) {
		void setupWin.loadURL(appUrl('setup', query));
		setupWin.show();
		setupWin.focus();
		return;
	}
	setupWin = pageWindow({
		width: 580,
		height: 740,
		minWidth: 380,
		minHeight: 500,
		title: 'NeoPBX',
		show: false
	});
	setupWin.once('ready-to-show', () => setupWin?.show());
	setupWin.on('closed', () => {
		setupWin = null;
		if (settings.systems.length === 0 && !quitting) app.quit();
	});
	void setupWin.loadURL(appUrl('setup', query));
}

/**
 * Links are decided in the order they arrived (#1444). The list and the
 * server's reading each catch their own errors, so their checks do not fail;
 * if they ever did, the link is decided as possibly an emergency number.
 */
const decideInOrder = inArrivalOrder<boolean>(true);

function handleIncomingLink(link: string): void {
	// The lists, and each server's own reading of the number, which knows
	// the person's outside lines and site (#1916), within the same wait
	const number = numberOfLink(link);
	const live = [...hosts.values()].filter((h) => !h.offline && !h.window.isDestroyed());
	const checks = number
		? live.map((h) =>
				checkEmergency(h.system.origin, (u, init) => h.session.fetch(u, init), number, LINK_LIST_WAIT_MS)
			)
		: [];
	const ready = Promise.all([
		Promise.all([...hosts.values()].map((h) => refreshEmergencyList(h, LINK_LIST_WAIT_MS))),
		Promise.all(checks)
	]).then(([, said]) => said.some((s) => s === true));
	decideInOrder(ready, (serverSaysEmergency) => decideIncomingLink(link, serverSaysEmergency));
}

function decideIncomingLink(link: string, serverSaysEmergency = false): void {
	const decision = decideLinkAction(link, {
		systems: settings.systems,
		activeSystemId: settings.activeSystemId,
		defaultLinkSystemId: settings.defaultLinkSystemId,
		confirmLinks: settings.confirmLinks,
		emergencyList: (id) => emergencyLists?.get(id) ?? null,
		serverSaysEmergency
	});
	if (decision.kind === 'ignore') return;
	const emergency = 'emergency' in decision ? decision.emergency : false;
	diagnostics.info('link.received', `scheme=${decision.scheme} emergency=${emergency}`);
	if (decision.kind === 'no-system') {
		pendingStartupLink = link;
		openSetup('first');
		return;
	}
	if (decision.kind === 'prefill') {
		dialOnSystem(decision.targetSystemId, decision.number, false);
		return;
	}
	openLinkConfirm({
		promptId: crypto.randomBytes(8).toString('hex'),
		number: decision.number,
		scheme: decision.scheme,
		emergency: decision.emergency,
		targetSystemId: decision.targetSystemId
	});
}

function buildLinkPromptPayload(link: PendingLink): LinkPromptPayload {
	return {
		promptId: link.promptId,
		number: link.number,
		formatted: formatDisplayNumber(link.number),
		scheme: link.scheme,
		emergency: link.emergency,
		targetSystemId: link.targetSystemId,
		systems: settings.systems.map((s) => ({ id: s.id, name: s.name }))
	};
}

function openLinkConfirm(next: PendingLink): void {
	pendingLink = next;
	if (linkConfirmWin && !linkConfirmWin.isDestroyed()) {
		if (!linkConfirmWin.webContents.isLoadingMainFrame()) {
			linkConfirmWin.webContents.send(CHANNEL.linkShow, buildLinkPromptPayload(next));
		}
		linkConfirmWin.show();
		linkConfirmWin.focus();
		return;
	}
	const height = settings.systems.length > 1 ? 460 : 320;
	linkConfirmWin = pageWindow({
		width: 460,
		height,
		minWidth: 360,
		minHeight: 280,
		resizable: true,
		title: tr('desktop.link_title'),
		show: false
	});
	linkConfirmWin.webContents.once('did-finish-load', () => {
		if (!pendingLink || !linkConfirmWin || linkConfirmWin.isDestroyed()) return;
		linkConfirmWin.webContents.send(CHANNEL.linkShow, buildLinkPromptPayload(pendingLink));
		linkConfirmWin.show();
		linkConfirmWin.focus();
	});
	linkConfirmWin.on('closed', () => {
		linkConfirmWin = null;
		pendingLink = null;
	});
	void linkConfirmWin.loadURL(appUrl('link-confirm'));
}

function openHidPicker(
	host: SystemHost,
	initialDevices: HIDDevice[],
	onPick: (deviceId: string) => void
): void {
	if (pendingHid) {
		pendingHid.cleanup();
		pendingHid.resolve('');
		pendingHid = null;
	}
	let settled = false;
	const finish = (deviceId: string) => {
		if (settled) return;
		settled = true;
		if (pendingHid) {
			pendingHid.cleanup();
			pendingHid = null;
		}
		if (hidPickerWin && !hidPickerWin.isDestroyed()) hidPickerWin.close();
		onPick(deviceId);
	};

	const devices = [...initialDevices];
	const pushDevices = () => {
		if (!hidPickerWin || hidPickerWin.isDestroyed()) return;
		const payload: HidPickerPayload = {
			systemName: host.system.name,
			devices: devices.map((d) => ({
				deviceId: d.deviceId,
				name: d.name,
				vendorId: d.vendorId,
				productId: d.productId
			}))
		};
		hidPickerWin.webContents.send(CHANNEL.hidDevices, payload);
	};

	const onAdded = (_e: Electron.Event, d: Electron.HidDeviceAddedDetails) => {
		if (!devices.some((x) => x.deviceId === d.device.deviceId)) {
			devices.push(d.device);
			pushDevices();
		}
	};
	const onRemoved = (_e: Electron.Event, d: Electron.HidDeviceRemovedDetails) => {
		const idx = devices.findIndex((x) => x.deviceId === d.device.deviceId);
		if (idx >= 0) {
			devices.splice(idx, 1);
			pushDevices();
		}
	};
	host.session.on('hid-device-added', onAdded);
	host.session.on('hid-device-removed', onRemoved);

	pendingHid = {
		host,
		devices,
		resolve: finish,
		cleanup: () => {
			host.session.off('hid-device-added', onAdded);
			host.session.off('hid-device-removed', onRemoved);
		}
	};

	const win = pageWindow({
		width: 460,
		height: 440,
		minWidth: 360,
		minHeight: 320,
		title: tr('desktop.hid_title'),
		show: false
	});
	hidPickerWin = win;
	win.webContents.once('did-finish-load', () => {
		pushDevices();
		win.show();
		win.focus();
	});
	win.on('closed', () => {
		// The window of the request before closes only after this one was made
		if (hidPickerWin === win) hidPickerWin = null;
		finish('');
	});
	void win.loadURL(appUrl('hid-picker'));
}

function openScreenPicker(
	host: SystemHost,
	sources: DesktopCapturerSource[],
	audioSupported: boolean,
	callback: (streams: Electron.Streams | null) => void
): void {
	if (pendingScreen) {
		pendingScreen.resolve(null);
		pendingScreen = null;
	}
	thumbnailCache.clear();
	let settled = false;
	const finish = (streams: Electron.Streams | null) => {
		if (settled) return;
		settled = true;
		thumbnailCache.clear();
		pendingScreen = null;
		callback(streams);
		if (screenPickerWin && !screenPickerWin.isDestroyed()) screenPickerWin.close();
	};

	const viewSources = sources.map((src) => {
		const token = crypto.randomBytes(12).toString('hex');
		thumbnailCache.set(token, src.thumbnail.toPNG());
		return {
			id: src.id,
			name: src.name,
			kind: (src.id.startsWith('screen:') ? 'screen' : 'window') as 'screen' | 'window',
			thumbnailUrl: `${APP_SCHEME}://pages/thumbnails/${token}.png`
		};
	});

	pendingScreen = { host, sources, audioSupported, resolve: finish };
	const payload: ScreenPickerPayload = {
		systemName: host.system.name,
		audioSupported,
		sources: viewSources
	};

	const win = pageWindow({
		width: 720,
		height: 580,
		minWidth: 460,
		minHeight: 400,
		title: tr('desktop.screen_title'),
		show: false
	});
	screenPickerWin = win;
	win.webContents.once('did-finish-load', () => {
		win.webContents.send(CHANNEL.screenSources, payload);
		win.show();
		win.focus();
	});
	win.on('closed', () => {
		// The window of the request before closes only after this one was made
		if (screenPickerWin === win) screenPickerWin = null;
		finish(null);
	});
	void win.loadURL(appUrl('screen-picker'));
}

function handleCallDecision(systemId: string, callId: string, action: 'answer' | 'decline'): void {
	const target = hosts.get(systemId);
	if (!target || !target.state?.ringing.some((r) => r.call_id === callId)) return;

	const notifKey = `${systemId}:${callId}`;
	activeNotifications.get(notifKey)?.close();
	activeNotifications.delete(notifKey);

	if (action === 'answer') {
		callPageTracker.markDesktopAnswered(systemId, callId);
		// Only upon explicit Answer action, ask any other system with a live call to hold
		for (const other of hosts.values()) {
			if (other.system.id !== systemId && waitsForAnother(other.state) && !other.window.isDestroyed()) {
				// Empty: the page's current call, which after a swap is not the first or last here
				other.window.webContents.send(CHANNEL.callAction, {
					action: 'hold',
					call_id: ''
				} satisfies CallAction);
			}
		}
		switchToSystem(systemId, { show: true, focus: true });
	}
	if (!target.window.isDestroyed()) {
		target.window.webContents.send(CHANNEL.callAction, { action, call_id: callId } satisfies CallAction);
	}
	incomingWin?.hide();
}

async function onDialHotkey(): Promise<void> {
	const selected = process.platform === 'linux' ? await clipboard.selection.readText().catch(() => '') : '';
	const text = selected || (await clipboard.readText().catch(() => ''));
	const n = numberInText(text);
	const active = getActiveHost();
	if (n && active) dialOnSystem(active.system.id, n, true);
	else if (Notification.isSupported())
		new Notification({ title: 'NeoPBX', body: tr('desktop.hotkey_no_number'), silent: dndActive }).show();
}

/** Answers or declines the ring that began last on any system, the one the incoming call window names. */
function decideNewestRing(action: 'answer' | 'decline'): void {
	const newest = collectRingingAlerts().at(-1);
	if (newest) handleCallDecision(newest.system_id, newest.call_id, action);
}

function onHangupHotkey(): void {
	const active = getActiveHost();
	const ordered = active
		? [active, ...[...hosts.values()].filter((h) => h.system.id !== active.system.id)]
		: [...hosts.values()];
	for (const h of ordered) {
		if (h.state?.in_call && !h.window.isDestroyed()) {
			h.window.webContents.send(CHANNEL.callAction, {
				action: 'hangup',
				call_id: ''
			} satisfies CallAction);
			return;
		}
	}
	decideNewestRing('decline');
}

function applyAllHotkeys(hotkeys: HotkeySettings): Partial<Record<HotkeyAction, HotkeyError>> {
	hotkeyConflicts = registerHotkeys(
		hotkeys,
		{
			dial: () => void onDialHotkey(),
			answer: () => decideNewestRing('answer'),
			hangup: onHangupHotkey
		},
		globalShortcut
	);
	if (Object.keys(hotkeyConflicts).length) {
		diagnostics.warn('hotkeys.conflicts', JSON.stringify(hotkeyConflicts));
	}
	return hotkeyConflicts;
}

/** The fax printer's link (wakeURL in neopbx-fax-printer): always the app's, whatever the phone links do. */
const faxWake = (url: string) => url === 'neopbx-fax://printouts' || url === 'neopbx-fax://printouts/';

function applyProtocols(on: boolean): void {
	// Only the packaged app registers OS protocol handlers so dev runs do not capture links
	if (!app.isPackaged) return;
	app.setAsDefaultProtocolClient('neopbx-fax');
	for (const scheme of ['tel', 'callto', 'sip']) {
		if (on) app.setAsDefaultProtocolClient(scheme);
		else app.removeAsDefaultProtocolClient(scheme);
	}
}

function applyLaunchAtLogin(on: boolean): void {
	if (!app.isPackaged) return;
	if (process.platform === 'linux') {
		const file = autostartFile(process.env, os.homedir());
		if (on) {
			fs.mkdirSync(path.dirname(file), { recursive: true });
			fs.writeFileSync(file, autostartEntry(process.env.APPIMAGE ?? process.execPath));
		} else fs.rmSync(file, { force: true });
	} else app.setLoginItemSettings({ openAtLogin: on, args: ['--hidden'] });
}

function syncPowerSaveBlocker(): void {
	const needsWake = [...hosts.values()].some(
		(h) => !h.offline && (h.state?.in_call || (h.state?.ringing.length ?? 0) > 0)
	);
	if (needsWake && powerBlockerId === null) {
		powerBlockerId = powerSaveBlocker.start('prevent-app-suspension');
		diagnostics.info('power.blocker_started');
	} else if (!needsWake && powerBlockerId !== null) {
		if (powerSaveBlocker.isStarted(powerBlockerId)) powerSaveBlocker.stop(powerBlockerId);
		powerBlockerId = null;
		diagnostics.info('power.blocker_stopped');
	}
}

function updateWindowTitles(): void {
	const rt = runtimeMap();
	const title = windowTitle(settings.systems, settings.activeSystemId, rt, {
		incomingOn: (system) => tr('desktop.incoming_on_system', { system }),
		inCallOn: (system) => tr('desktop.in_call_on_system', { system })
	});
	const active = getActiveHost();
	if (active && !active.window.isDestroyed()) active.window.setTitle(title);
}

function updateBadgesAndTrayIcon(
	badgeCount: number,
	status: ReturnType<typeof aggregateTrayState>['status']
): void {
	// macOS dock badge and Linux launcher count
	if (process.platform === 'darwin') {
		app.dock?.setBadge(formatBadgeLabel(badgeCount));
	}
	if (process.platform === 'darwin' || process.platform === 'linux') {
		app.setBadgeCount(badgeCount);
	}
	// Windows taskbar overlay icon on the active window
	if (process.platform === 'win32') {
		const overlayBuf = renderOverlayBadgeBitmap(badgeCount, 16);
		const overlayImg = overlayBuf
			? nativeImage.createFromBitmap(overlayBuf, { width: 16, height: 16 })
			: null;
		const desc = badgeCount > 0 ? tr('desktop.badge_description', { count: badgeCount }) : '';
		const active = getActiveHost();
		for (const h of hosts.values()) {
			if (h.window.isDestroyed()) continue;
			if (h === active && overlayImg) h.window.setOverlayIcon(overlayImg, desc);
			else h.window.setOverlayIcon(null, '');
		}
	}
	// Tray icon state dot
	if (tray && baseTrayIcon) {
		const nextBuf = renderTrayIconBitmap(baseTrayIcon.bgra, baseTrayIcon.width, baseTrayIcon.height, status);
		tray.setImage(
			nativeImage.createFromBitmap(nextBuf, { width: baseTrayIcon.width, height: baseTrayIcon.height })
		);
	}
}

function statusLabelForHost(host: SystemHost | null, status: UserStatus): string {
	const names = host?.state?.status_names ?? host?.fetchedStatusNames;
	if (status === 'custom_1' && names?.custom_1) return names.custom_1;
	if (status === 'custom_2' && names?.custom_2) return names.custom_2;
	return tr(`desktop.tray_status_${status}`);
}

function updateTray(): void {
	const agg = aggregateTrayState(settings.systems, stateMap());
	updateBadgesAndTrayIcon(agg.badgeCount, agg.status);
	if (!tray) return;

	const statusLine =
		agg.status === 'ringing' && agg.callSystemName
			? tr('desktop.incoming_on_system', { system: agg.callSystemName })
			: agg.status === 'in_call' && agg.callSystemName
				? tr('desktop.in_call_on_system', { system: agg.callSystemName })
				: tr(TRAY_STATUS_KEY[agg.status]);

	const tooltip =
		agg.badgeCount > 0
			? `NeoPBX: ${statusLine}, ${tr('desktop.badge_description', { count: agg.badgeCount })}`
			: `NeoPBX: ${statusLine}`;
	tray.setToolTip(tooltip);

	const activeHost = getActiveHost();
	const currentUserStatus = activeHost?.state?.user_status ?? activeHost?.fetchedStatus ?? null;

	const statusSubmenu: MenuItemConstructorOptions[] = USER_STATUSES.map((st) => ({
		label: statusLabelForHost(activeHost, st),
		type: 'radio',
		checked: currentUserStatus === st,
		enabled: !!activeHost && !activeHost.offline,
		click: () => {
			if (activeHost) void changeUserStatus(activeHost, st);
		}
	}));

	const recentItems = activeHost
		? mergeRecentNumbers(activeHost.state?.recent_numbers ?? [], activeHost.localRecents, 3)
		: [];
	const redialSubmenu: MenuItemConstructorOptions[] = recentItems.length
		? recentItems.map((item) => ({
				label: item.name
					? `${item.name}, ${formatDisplayNumber(item.number)}`
					: formatDisplayNumber(item.number),
				click: () => activeHost && dialOnSystem(activeHost.system.id, item.number, true)
			}))
		: [{ label: tr('desktop.tray_redial_empty'), enabled: false }];

	const systemItems: MenuItemConstructorOptions[] = settings.systems.map((sys) => {
		const h = hosts.get(sys.id);
		const st = h?.offline ? 'offline' : trayStatus(h?.state ?? null);
		const suffix =
			st === 'ringing'
				? `, ${tr('desktop.tray_ringing')}`
				: st === 'in_call'
					? `, ${tr('desktop.tray_in_call')}`
					: '';
		return {
			label: `${sys.name}${suffix}`,
			type: 'radio',
			checked: sys.id === settings.activeSystemId,
			click: () => switchToSystem(sys.id, { show: true, focus: true })
		};
	});

	const template: MenuItemConstructorOptions[] = [
		{ label: statusLine, enabled: false },
		// Printouts that wait: one click to the Fax tab, where Open and Discard are
		// With no phone system left, the row leads to adding one: the printouts go out from there
		...(printoutsHeld > 0
			? [
					{
						label:
							printoutsHeld === 1
								? tr('desktop.fax_printouts_waiting_one')
								: tr('desktop.fax_printouts_waiting_other', { count: printoutsHeld }),
						click: () =>
							settings.activeSystemId ? showSystemAt(settings.activeSystemId, '/phone/fax') : openSetup('add')
					}
				]
			: []),
		{ type: 'separator' },
		{ label: tr('desktop.tray_show'), click: showMain, enabled: settings.systems.length > 0 },
		...(settings.systems.length > 0
			? [
					{
						label: tr('desktop.tray_systems_menu'),
						submenu: [
							...systemItems,
							{ type: 'separator' as const },
							{ label: tr('desktop.menu_add_system'), click: () => openSetup('add') }
						]
					},
					{
						label: currentUserStatus
							? `${tr('desktop.tray_status_menu')}: ${statusLabelForHost(activeHost, currentUserStatus)}`
							: tr('desktop.tray_status_menu'),
						submenu: statusSubmenu
					},
					{
						label: tr('desktop.tray_redial_menu'),
						submenu: redialSubmenu
					}
				]
			: []),
		{ type: 'separator' },
		{ label: tr('desktop.tray_settings'), click: () => openSetup('settings') },
		{ label: tr('desktop.tray_diagnostics'), click: () => void saveDiagnosticsDialog() },
		{ type: 'separator' },
		{ label: tr('desktop.tray_quit'), click: () => app.quit() }
	];
	tray.setContextMenu(Menu.buildFromTemplate(template));
}

function updateAppMenu(): void {
	const systemItems: MenuItemConstructorOptions[] = settings.systems.map((sys, idx) => ({
		label: sys.name,
		type: 'radio',
		checked: sys.id === settings.activeSystemId,
		accelerator: idx < 9 ? `CommandOrControl+${idx + 1}` : undefined,
		click: () => switchToSystem(sys.id, { show: true, focus: true })
	}));

	const systemsMenu: MenuItemConstructorOptions = {
		label: tr('desktop.menu_systems'),
		submenu: [
			...(systemItems.length
				? systemItems
				: [{ label: tr('desktop.settings_systems_empty'), enabled: false }]),
			{ type: 'separator' },
			{ label: tr('desktop.menu_add_system'), click: () => openSetup('add') },
			{ label: tr('desktop.menu_manage_systems'), click: () => openSetup('settings') }
		]
	};

	const helpMenu: MenuItemConstructorOptions = {
		label: tr('desktop.menu_help'),
		submenu: [
			{ label: tr('desktop.tray_settings'), click: () => openSetup('settings') },
			{ label: tr('desktop.tray_diagnostics'), click: () => void saveDiagnosticsDialog() }
		]
	};

	const template: MenuItemConstructorOptions[] = [
		...(process.platform === 'darwin' ? [{ role: 'appMenu' as const }] : []),
		systemsMenu,
		{ role: 'editMenu' },
		{ role: 'windowMenu' },
		helpMenu
	];
	Menu.setApplicationMenu(Menu.buildFromTemplate(template));
}

/**
 * Callers' profile pictures by system and address: the bytes, null when
 * there is none or it did not load, absent while it loads. An address names
 * the picture's version, so an entry never goes stale.
 */
const pictures = new Map<string, Uint8Array | null>();
/** When a picture began to load, so a notification waits for it only briefly */
const pictureSince = new Map<string, number>();

function pictureKey(systemId: string, path: string): string {
	return `${systemId} ${path}`;
}

/** The picture of a ringing call: its bytes, null without one, undefined while it loads (and starts loading it). */
function ringingPicture(h: SystemHost, path: string | undefined): Uint8Array | null | undefined {
	if (!path) return null;
	const key = pictureKey(h.system.id, path);
	if (pictures.has(key)) return pictures.get(key);
	if (!pictureSince.has(key)) {
		pictureSince.set(key, Date.now());
		void fetchPicture((url) => h.session.fetch(url), h.system.origin, path).then((bytes) => {
			if (pictures.size > 200) pictures.clear();
			pictures.set(key, bytes);
			pictureSince.delete(key);
			syncIncomingNotifications();
			updateIncomingWindow();
		});
		setTimeout(syncIncomingNotifications, PICTURE_WAIT_MS + 50);
	}
	return undefined;
}

function collectRingingAlerts(): IncomingAlertItem[] {
	const multi = settings.systems.length > 1;
	const anyInCall = [...hosts.values()].some((h) => !h.offline && h.state?.in_call);
	const items: IncomingAlertItem[] = [];
	for (const sys of settings.systems) {
		const h = hosts.get(sys.id);
		if (!h || h.offline || !h.state) continue;
		for (const r of h.state.ringing) {
			const picture = ringingPicture(h, r.picture);
			items.push({
				system_id: sys.id,
				system_name: sys.name,
				call_id: r.call_id,
				number: r.number,
				name: r.name,
				multi_system: multi,
				other_call_active: anyInCall,
				...(picture ? { picture: pictureDataUrl(picture) } : {}),
				...(picture === undefined && r.picture ? { picture_pending: pictureKey(sys.id, r.picture) } : {})
			});
		}
	}
	return ringingOrder.update(items);
}

/** Shows native OS notifications with Answer and Decline for every ringing call across systems. */
function syncIncomingNotifications(): void {
	if (quitting) return;
	const alerts = collectRingingAlerts();
	const currentKeys = new Set<string>();
	for (const item of alerts) {
		const key = `${item.system_id}:${item.call_id}`;
		currentKeys.add(key);
		if (activeNotifications.has(key)) continue;
		if (!Notification.isSupported() || !shouldShowIncomingCall(dndActive)) continue;
		// A colleague's picture that is still loading: wait for it briefly
		const since = item.picture_pending ? pictureSince.get(item.picture_pending) : undefined;
		if (since !== undefined && Date.now() - since < PICTURE_WAIT_MS) continue;

		const payload = buildIncomingNotification({
			systemId: item.system_id,
			systemName: item.system_name,
			multiSystem: item.multi_system,
			call: { call_id: item.call_id, number: item.number, name: item.name },
			dndActive,
			texts: {
				incomingTitle: tr('desktop.incoming_title'),
				incomingOn: (system) => tr('desktop.incoming_on_system', { system }),
				unknownCaller: tr('desktop.incoming_unknown'),
				answer: tr('desktop.incoming_answer'),
				decline: tr('desktop.incoming_decline')
			}
		});
		try {
			const notif = new Notification({
				id: payload.id,
				title: payload.title,
				body: payload.body,
				silent: payload.silent,
				urgency: payload.urgency,
				timeoutType: payload.timeoutType,
				closeButtonText: payload.closeButtonText,
				actions: payload.actions,
				icon: item.picture ? nativeImage.createFromDataURL(item.picture) : icon(64)
			});
			notif.on('action', (ev, idx) => {
				const resolved = typeof ev?.actionIndex === 'number' ? ev.actionIndex : idx;
				const action = actionFromNotificationIndex(resolved);
				if (action) handleCallDecision(item.system_id, item.call_id, action);
			});
			notif.on('click', () => {
				switchToSystem(item.system_id, { show: true, focus: true });
			});
			notif.on('close', () => {
				activeNotifications.delete(key);
			});
			activeNotifications.set(key, notif);
			notif.show();
		} catch {
			diagnostics.warn('notification.failed');
		}
	}
	for (const [key, notif] of [...activeNotifications.entries()]) {
		if (!currentKeys.has(key)) {
			notif.close();
			activeNotifications.delete(key);
		}
	}
}

/** Shows the always-on-top incoming call window when a call rings in the background or on another system. */
function updateIncomingWindow(): void {
	if (quitting) return;
	const alerts = collectRingingAlerts();
	const active = getActiveHost();
	const activeInFront =
		!!active && !active.window.isDestroyed() && active.window.isVisible() && active.window.isFocused();
	const visibleAlerts = alerts.filter((a) => !(activeInFront && active && a.system_id === active.system.id));
	if (!visibleAlerts.length) {
		incomingWin?.hide();
		return;
	}
	if (!incomingWin || incomingWin.isDestroyed()) {
		const area = screen.getPrimaryDisplay().workArea;
		const width = 392;
		const height = 168;
		incomingWin = pageWindow({
			width,
			height,
			x: area.x + area.width - width - 16,
			y: area.y + area.height - height - 16,
			frame: false,
			resizable: false,
			minimizable: false,
			maximizable: false,
			fullscreenable: false,
			skipTaskbar: true,
			alwaysOnTop: true,
			show: false,
			title: tr('desktop.incoming_title')
		});
		incomingWin.setAlwaysOnTop(true, 'floating');
		incomingWin.setVisibleOnAllWorkspaces(true);
		incomingWin.webContents.once('did-finish-load', () => {
			if (!incomingWin || incomingWin.isDestroyed()) return;
			const nowActive = getActiveHost();
			const inFront =
				!!nowActive &&
				!nowActive.window.isDestroyed() &&
				nowActive.window.isVisible() &&
				nowActive.window.isFocused();
			const currentAlerts = collectRingingAlerts().filter(
				(a) => !(inFront && nowActive && a.system_id === nowActive.system.id)
			);
			if (!currentAlerts.length) {
				incomingWin.hide();
				return;
			}
			incomingWin.webContents.send(CHANNEL.incomingShow, currentAlerts);
			incomingWin.showInactive();
		});
		incomingWin.on('closed', () => {
			incomingWin = null;
		});
		void incomingWin.loadURL(appUrl('incoming'));
		return;
	}
	incomingWin.webContents.send(CHANNEL.incomingShow, visibleAlerts);
	incomingWin.showInactive();
}

function updateAllUi(): void {
	emergencyQuestion.changed();
	syncPowerSaveBlocker();
	updateWindowTitles();
	updateAppMenu();
	updateTray();
	syncIncomingNotifications();
	updateIncomingWindow();
}

async function saveDiagnosticsDialog(): Promise<{ ok: boolean; canceled?: boolean }> {
	const parent = setupWin && !setupWin.isDestroyed() ? setupWin : (getActiveHost()?.window ?? undefined);
	const opts: Electron.SaveDialogOptions = {
		title: tr('desktop.settings_diagnostics_title'),
		defaultPath: 'neopbx-diagnostics.txt',
		filters: [{ name: 'Text', extensions: ['txt'] }]
	};
	const res = parent ? await dialog.showSaveDialog(parent, opts) : await dialog.showSaveDialog(opts);
	if (res.canceled || !res.filePath) return { ok: false, canceled: true };
	const rt = runtimeMap();
	const report = formatDiagnosticsReport(
		{
			generatedAt: new Date().toISOString(),
			appVersion: version(),
			electronVersion: process.versions.electron ?? '',
			chromeVersion: process.versions.chrome ?? '',
			nodeVersion: process.versions.node ?? '',
			platform: process.platform,
			release: os.release(),
			arch: process.arch,
			language: lang,
			packaged: app.isPackaged,
			systems: settings.systems.map((sys, idx) => {
				const h = hosts.get(sys.id);
				const info = rt.get(sys.id);
				return {
					index: idx + 1,
					active: sys.id === settings.activeSystemId,
					status: info?.status ?? 'offline',
					inCall: info?.inCall ?? false,
					ringingCount: info?.ringingCount ?? 0,
					offline: h?.offline ?? true,
					certError: h?.certError ?? false,
					retryAttempt: h?.retryAttempt ?? 0
				};
			}),
			settings: {
				launchAtLogin: settings.launchAtLogin,
				protocols: settings.protocols,
				confirmLinks: settings.confirmLinks,
				defaultLinkSystemSet: !!settings.defaultLinkSystemId,
				callPageConfigured: !!settings.callPage,
				callPageTrigger: settings.callPageTrigger,
				hotkeysSet: {
					dial: !!settings.hotkeys.dial,
					answer: !!settings.hotkeys.answer,
					hangup: !!settings.hotkeys.hangup
				},
				hotkeyConflicts,
				savedDisplays: Object.keys(settings.windowBounds).length
			},
			online: networkOnline,
			dndActive,
			powerSaveActive: powerBlockerId !== null
		},
		diagnostics.list()
	);
	fs.writeFileSync(res.filePath, report, { encoding: 'utf8', mode: 0o600 });
	diagnostics.info('diagnostics.saved');
	return { ok: true };
}

async function removeConfiguredSystem(id: string): Promise<boolean> {
	const result = removeSystem(settings.systems, id, settings.activeSystemId, settings.defaultLinkSystemId);
	if (!result.removed) return false;
	emergencyLists?.remove(id);
	const removedHost = hosts.get(id);
	const wasVisible = Boolean(
		removedHost && !removedHost.window.isDestroyed() && removedHost.window.isVisible()
	);
	if (removedHost) {
		if (pendingHid?.host === removedHost) pendingHid.resolve('');
		if (pendingScreen?.host === removedHost) pendingScreen.resolve(null);
		removedHost.grantedHidKeys.clear();
		clearRetryTimer(removedHost);
		for (const [k, n] of [...activeNotifications.entries()]) {
			if (k.startsWith(`${id}:`)) {
				n.close();
				activeNotifications.delete(k);
			}
		}
		if (!removedHost.window.isDestroyed()) removedHost.window.destroy();
		hosts.delete(id);
	}
	guardedPartitions.delete(result.removed.partition);
	// Wipe session cookies, storage, caches and open connections for the removed phone system
	const removedSession = removedHost?.session ?? session.fromPartition(result.removed.partition);
	try {
		await removedSession.closeAllConnections();
		await removedSession.clearStorageData();
		await removedSession.clearCache();
		await removedSession.clearAuthCache();
		await removedSession.clearCodeCaches({});
		removedSession.flushStorageData();
	} catch {
		diagnostics.warn('system.clear_partition_failed', `id=${id}`);
	}
	callPageTracker.clearSystem(id);
	settings = {
		...settings,
		systems: result.systems,
		activeSystemId: result.activeSystemId,
		defaultLinkSystemId: result.defaultLinkSystemId
	};
	config.save(settings);
	diagnostics.info('system.removed', `id=${id}`);
	scheduleFaxRefresh();
	if (settings.activeSystemId) switchToSystem(settings.activeSystemId, { show: wasVisible, focus: false });
	broadcastSystems();
	updateAllUi();
	return true;
}

/** Verifies an IPC message came from a tracked app-page window's main frame. */
function isTrackedAppPage(e: IpcMainInvokeEvent | IpcMainEvent): boolean {
	return (
		appPageContents.has(e.sender.id) &&
		e.senderFrame === e.sender.mainFrame &&
		isAppPage(e.senderFrame?.url ?? '')
	);
}

/** Resolves and validates a phone system's main-frame bridge sender. */
function validatedBridgeHost(e: IpcMainInvokeEvent | IpcMainEvent): SystemHost | null {
	const host = hostByContents.get(e.sender.id);
	if (!host) return null;
	const isMain = e.senderFrame === host.window.webContents.mainFrame;
	if (!canUseBridgeFrame(e.senderFrame?.url, isMain, host.system.origin)) return null;
	return host;
}

/** Resolves and validates a system window currently showing offline.html. */
function validatedOfflineHost(e: IpcMainInvokeEvent | IpcMainEvent): SystemHost | null {
	const host = hostByContents.get(e.sender.id);
	if (!host || !host.offline) return null;
	if (e.senderFrame !== host.window.webContents.mainFrame) return null;
	if (!isAppPage(e.senderFrame?.url ?? '', 'offline.html')) return null;
	return host;
}

function handleIpc(): void {
	const onlyApp =
		<A extends unknown[], R>(fn: (...a: A) => R) =>
		(e: IpcMainInvokeEvent, ...a: A): R => {
			if (!isTrackedAppPage(e)) throw new Error('not an app page');
			return fn(...a);
		};

	// Texts are safe for tracked app pages AND offline.html in a system window
	ipcMain.handle('neopbx:texts', (e) => {
		if (!isTrackedAppPage(e) && !validatedOfflineHost(e)) throw new Error('not an app page');
		return { lang, dir: RTL.has(lang) ? 'rtl' : 'ltr', texts: { ...table.en, ...table[lang] } };
	});

	ipcMain.handle(
		'neopbx:check',
		onlyApp(async (address: unknown) => {
			const probeSession = session.fromPartition('neopbx-probe');
			const r = await checkServer(String(address), (u, init) => probeSession.fetch(String(u), init));
			lastChecked = r.ok ? r.origin : '';
			return r;
		})
	);

	ipcMain.handle(
		'neopbx:connect',
		onlyApp((origin: unknown, name: unknown) => {
			if (typeof origin !== 'string' || origin !== lastChecked) return { ok: false, error: 'address' };
			const wasEmpty = settings.systems.length === 0;
			const added = addSystem(settings.systems, {
				origin,
				name: typeof name === 'string' ? name : undefined
			});
			if (!added.ok) return { ok: false, error: added.error };

			lastChecked = '';
			settings = {
				...settings,
				systems: added.systems,
				activeSystemId: added.system.id
			};
			config.save(settings);
			applyProtocols(settings.protocols);
			createSystemHost(added.system, wasEmpty);
			switchToSystem(added.system.id, { show: true, focus: wasEmpty });
			if (wasEmpty) setupWin?.destroy();
			if (pendingStartupLink) {
				const link = pendingStartupLink;
				pendingStartupLink = null;
				handleIncomingLink(link);
			}
			diagnostics.info('system.added', `count=${settings.systems.length}`);
			return { ok: true };
		})
	);

	ipcMain.handle(
		'neopbx:settings',
		onlyApp(() => {
			const rt = runtimeMap();
			return {
				systems: settings.systems.map((s) => ({
					id: s.id,
					name: s.name,
					origin: s.origin,
					active: s.id === settings.activeSystemId,
					status: rt.get(s.id)?.status ?? 'offline',
					offline: hosts.get(s.id)?.offline ?? false
				})),
				activeSystemId: settings.activeSystemId,
				defaultLinkSystemId: settings.defaultLinkSystemId,
				launchAtLogin: settings.launchAtLogin,
				protocols: settings.protocols,
				confirmLinks: settings.confirmLinks,
				hotkeys: { ...settings.hotkeys },
				hotkeyConflicts: { ...hotkeyConflicts },
				callPage: settings.callPage,
				callPageTrigger: settings.callPageTrigger,
				selection: process.platform === 'linux',
				version: version(),
				faxPrinter: settings.faxPrinter && policy.faxPrinter !== false,
				faxBackground: faxBackgroundAvailable ? settings.faxBackground : undefined,
				faxPrinterStatus: faxService?.printerStatus() ?? { state: 'off' }
			};
		})
	);

	ipcMain.handle(
		'neopbx:save-settings',
		onlyApp((v: unknown) => {
			if (typeof v !== 'object' || v === null || Array.isArray(v)) return { ok: false, error: 'invalid' };
			const next: Settings = { ...settings, hotkeys: { ...settings.hotkeys } };
			const o = v as Record<string, unknown>;

			if ('launchAtLogin' in o) {
				if (typeof o.launchAtLogin !== 'boolean') return { ok: false, error: 'invalid' };
				next.launchAtLogin = o.launchAtLogin;
				applyLaunchAtLogin(o.launchAtLogin);
			}
			if ('protocols' in o) {
				if (typeof o.protocols !== 'boolean') return { ok: false, error: 'invalid' };
				next.protocols = o.protocols;
				applyProtocols(o.protocols);
			}
			if ('confirmLinks' in o) {
				if (typeof o.confirmLinks !== 'boolean') return { ok: false, error: 'invalid' };
				next.confirmLinks = o.confirmLinks;
			}
			if ('defaultLinkSystemId' in o) {
				if (typeof o.defaultLinkSystemId !== 'string') return { ok: false, error: 'invalid' };
				if (o.defaultLinkSystemId !== '' && !settings.systems.some((s) => s.id === o.defaultLinkSystemId))
					return { ok: false, error: 'invalid' };
				next.defaultLinkSystemId = o.defaultLinkSystemId;
			}
			if ('hotkeys' in o) {
				if (typeof o.hotkeys !== 'object' || o.hotkeys === null || Array.isArray(o.hotkeys))
					return { ok: false, error: 'hotkey_invalid' };
				const h = o.hotkeys as Record<string, unknown>;
				if (typeof h.dial !== 'string' || typeof h.answer !== 'string' || typeof h.hangup !== 'string')
					return { ok: false, error: 'hotkey_invalid' };
				const checked = validateHotkeys({ dial: h.dial, answer: h.answer, hangup: h.hangup });
				if (!checked.ok) {
					const hasDup = Object.values(checked.errors).includes('duplicate');
					return {
						ok: false,
						error: hasDup ? 'hotkey_duplicate' : 'hotkey_invalid',
						hotkeyConflicts: checked.errors
					};
				}
				const osConflicts = applyAllHotkeys(checked.hotkeys);
				if (Object.keys(osConflicts).length > 0) {
					applyAllHotkeys(settings.hotkeys);
					return { ok: false, error: 'hotkey_taken', hotkeyConflicts: osConflicts };
				}
				next.hotkeys = checked.hotkeys;
			}
			if ('callPage' in o) {
				const page = typeof o.callPage === 'string' ? readCallPage(o.callPage) : null;
				if (page === null) return { ok: false, error: 'call_page_invalid' };
				next.callPage = page;
			}
			if ('callPageTrigger' in o) {
				if (o.callPageTrigger !== 'ringing' && o.callPageTrigger !== 'answered')
					return { ok: false, error: 'invalid' };
				next.callPageTrigger = o.callPageTrigger as CallPageTrigger;
			}
			let faxChanged = false;
			if ('faxPrinter' in o) {
				if (typeof o.faxPrinter !== 'boolean') return { ok: false, error: 'invalid' };
				faxChanged = next.faxPrinter !== o.faxPrinter;
				next.faxPrinter = o.faxPrinter;
				next.faxUsed ||= o.faxPrinter;
			}
			if ('faxBackground' in o) {
				if (!faxBackgroundAvailable || typeof o.faxBackground !== 'boolean')
					return { ok: false, error: 'invalid' };
				faxChanged ||= next.faxBackground !== o.faxBackground;
				next.faxBackground = o.faxBackground;
				next.faxUsed ||= o.faxBackground;
			}

			settings = next;
			config.save(settings);
			if (faxChanged && faxService) {
				return faxService.settingsChanged().then((faxPrinterStatus) => ({
					ok: true,
					hotkeys: settings.hotkeys,
					hotkeyConflicts,
					callPage: settings.callPage,
					callPageTrigger: settings.callPageTrigger,
					faxPrinterStatus
				}));
			}
			return {
				ok: true,
				hotkeys: settings.hotkeys,
				hotkeyConflicts,
				callPage: settings.callPage,
				callPageTrigger: settings.callPageTrigger
			};
		})
	);

	ipcMain.handle(
		'neopbx:system-switch',
		onlyApp((id: unknown) => {
			const sid = readSystemId(id);
			return { ok: !!sid && switchToSystem(sid, { show: true, focus: true }) };
		})
	);

	ipcMain.handle(
		'neopbx:system-rename',
		onlyApp((id: unknown, name: unknown) => {
			const sid = readSystemId(id);
			if (!sid || typeof name !== 'string') return { ok: false, error: 'invalid_name' };
			const renamed = renameSystem(settings.systems, sid, name);
			if (!renamed.ok) return { ok: false, error: renamed.error };
			settings = { ...settings, systems: renamed.systems };
			const host = hosts.get(sid);
			if (host) host.system = renamed.systems.find((s) => s.id === sid)!;
			config.save(settings);
			broadcastSystems();
			updateAllUi();
			return { ok: true };
		})
	);

	ipcMain.handle(
		'neopbx:system-move',
		onlyApp((id: unknown, delta: unknown) => {
			const sid = readSystemId(id);
			if (!sid || (delta !== -1 && delta !== 1)) return { ok: false };
			const reordered = moveSystem(settings.systems, sid, delta);
			if (!reordered) return { ok: false };
			settings = { ...settings, systems: reordered };
			config.save(settings);
			broadcastSystems();
			updateAllUi();
			return { ok: true };
		})
	);

	ipcMain.handle(
		'neopbx:system-remove',
		onlyApp(async (id: unknown) => {
			const sid = readSystemId(id);
			return { ok: !!sid && (await removeConfiguredSystem(sid)) };
		})
	);

	ipcMain.handle(
		'neopbx:save-diagnostics',
		onlyApp(() => saveDiagnosticsDialog())
	);

	ipcMain.handle(
		'neopbx:fax-printer-setup',
		onlyApp(async () => (faxService ? faxService.installAsAdmin() : { state: 'off' }))
	);

	// Offline page IPC (strictly bound to a system window currently in offline mode)
	ipcMain.handle(CHANNEL.offlineInfo, (e) => {
		const host = validatedOfflineHost(e);
		if (!host) throw new Error('not an offline page');
		return offlinePayload(host);
	});
	ipcMain.handle(CHANNEL.offlineRetry, async (e) => {
		const host = validatedOfflineHost(e);
		if (!host) throw new Error('not an offline page');
		host.retryAttempt = 0;
		return { ok: await attemptReconnect(host) };
	});
	ipcMain.on(CHANNEL.offlineSettings, (e) => {
		if (!validatedOfflineHost(e)) return;
		openSetup('settings');
	});

	// Web caller bridge IPC (strictly validated per system main frame)
	ipcMain.on(CHANNEL.state, (e, v: unknown) => {
		const host = validatedBridgeHost(e);
		if (!host) return;
		const s = readState(v);
		if (!s) return;
		host.state = s;
		const urls = callPageTracker.urlsToOpen(host.system.id, s, settings.callPage, settings.callPageTrigger);
		for (const url of urls) void shell.openExternal(url);
		broadcastSystems();
		updateAllUi();
	});

	ipcMain.handle(CHANNEL.mayTakeCall, async (e, v: unknown): Promise<Turn> => {
		const host = validatedBridgeHost(e);
		const callId = readCallId(v);
		if (!host || callId === null) return 'unasked';
		const id = host.system.id;
		const asks = emergencyQuestion.up(id);
		const said = await emergencyQuestion.mayTake(id, callId);
		// The emergency call ended first: back to the page whose call goes on now
		if (said === 'go' && asks && !emergencyQuestion.up(id)) switchToSystem(id, { show: true, focus: true });
		return said;
	});
	ipcMain.on(CHANNEL.emergencyDialled, (e) => {
		const host = validatedBridgeHost(e);
		if (host) emergencyQuestion.numberDialled(host.system.id);
	});
	const besideOf = (e: IpcMainEvent | IpcMainInvokeEvent) => {
		const host = validatedBridgeHost(e);
		return host && besideAsked?.systemId === host.system.id ? besideAsked : null;
	};
	// Also for a page that loaded anew meanwhile
	ipcMain.handle(CHANNEL.besideGet, (e) => besideOf(e)?.question ?? null);
	ipcMain.on(CHANNEL.besideShown, (e, id: unknown) => {
		const asked = besideOf(e);
		if (asked?.question.id === id) asked?.shown();
	});
	ipcMain.on(CHANNEL.besideAnswer, (e, id: unknown, take: unknown) => {
		const asked = besideOf(e);
		if (asked?.question.id === id) asked?.answer(take === true);
	});

	// The fax printer's printouts for the web caller's sender (fax/fax-handoff.ts)
	registerFaxBridge(
		ipcMain,
		(e) => validatedBridgeHost(e)?.system.id ?? null,
		() => faxService,
		(e) => {
			const w = validatedBridgeHost(e)?.window;
			return !!w && !w.isDestroyed() && w.isVisible() && !w.isMinimized();
		}
	);

	ipcMain.handle(CHANNEL.systemsGet, (e) => {
		if (!validatedBridgeHost(e)) return { activeId: '', systems: [] };
		return buildSystemsSnapshot(settings.systems, settings.activeSystemId, runtimeMap());
	});

	ipcMain.handle(CHANNEL.systemsSwitch, (e, targetId: unknown) => {
		const host = validatedBridgeHost(e);
		const sid = readSystemId(targetId);
		if (!host || !sid) return false;
		const configuredIds = new Set(settings.systems.map((s) => s.id));
		if (!canSwitchSystemFromRenderer(host.system.id, settings.activeSystemId, sid, configuredIds))
			return false;
		return switchToSystem(sid, { show: true, focus: true });
	});

	ipcMain.on(CHANNEL.systemsManage, (e) => {
		const host = validatedBridgeHost(e);
		if (!host || host.system.id !== settings.activeSystemId) return;
		openSetup('settings');
	});

	ipcMain.handle(CHANNEL.systemQuietGet, (e) => {
		if (!validatedBridgeHost(e)) return false;
		return dndActive;
	});

	// App-page dialog responses
	ipcMain.on(CHANNEL.incomingAction, (e, v: unknown) => {
		if (!incomingWin || e.sender !== incomingWin.webContents || !isTrackedAppPage(e)) return;
		const a = readIncomingAction(v);
		if (!a) return;
		handleCallDecision(a.system_id, a.call_id, a.action);
	});

	ipcMain.on(CHANNEL.linkAction, (e, v: unknown) => {
		if (!linkConfirmWin || e.sender !== linkConfirmWin.webContents || !isTrackedAppPage(e)) return;
		if (!pendingLink || typeof v !== 'object' || v === null) return;
		const d = v as {
			promptId?: unknown;
			action?: unknown;
			systemId?: unknown;
			rememberDefault?: unknown;
		};
		if (typeof d.promptId !== 'string' || d.promptId !== pendingLink.promptId) return;
		const current = pendingLink;
		pendingLink = null;
		linkConfirmWin.close();
		if (d.action !== 'call' && d.action !== 'prefill') return;
		const sid =
			typeof d.systemId === 'string' && settings.systems.some((s) => s.id === d.systemId)
				? d.systemId
				: current.targetSystemId;
		if (d.rememberDefault === true && settings.systems.length > 1) {
			settings = { ...settings, defaultLinkSystemId: sid };
			config.save(settings);
		}
		dialOnSystem(sid, current.number, d.action === 'call');
	});

	ipcMain.on(CHANNEL.hidPick, (e, deviceId: unknown) => {
		if (!hidPickerWin || e.sender !== hidPickerWin.webContents || !isTrackedAppPage(e)) return;
		const active = pendingHid;
		if (!active) return;
		if (typeof deviceId === 'string' && deviceId) {
			const chosen = active.devices.find((d) => d.deviceId === deviceId);
			if (chosen) {
				const key = hidDeviceKey(chosen);
				if (key) active.host.grantedHidKeys.add(key);
				diagnostics.info('hid.granted', `system=${active.host.system.id}`);
				active.resolve(chosen.deviceId);
				return;
			}
		}
		active.resolve('');
	});

	ipcMain.on(CHANNEL.screenPick, (e, choice: unknown) => {
		if (!screenPickerWin || e.sender !== screenPickerWin.webContents || !isTrackedAppPage(e)) return;
		const active = pendingScreen;
		if (!active) return;
		if (choice && typeof choice === 'object') {
			const c = choice as { sourceId?: unknown; shareAudio?: unknown };
			if (typeof c.sourceId === 'string') {
				const src = active.sources.find((s) => s.id === c.sourceId);
				if (src) {
					const streams: Electron.Streams = { video: src };
					if (c.shareAudio === true && active.audioSupported) streams.audio = 'loopback';
					diagnostics.info('screen.shared', `system=${active.host.system.id}`);
					active.resolve(streams);
					return;
				}
			}
		}
		active.resolve(null);
	});
}

function startSystemMonitors(): void {
	// Power and lock-screen lifecycle events
	powerMonitor.on('suspend', () => {
		diagnostics.info('power.suspend');
		broadcastLifecycleEvent({ type: 'suspend' });
	});
	powerMonitor.on('resume', () => {
		diagnostics.info('power.resume');
		broadcastLifecycleEvent({ type: 'resume' });
		checkNetworkNow();
		for (const h of hosts.values()) {
			if (h.offline) void attemptReconnect(h);
		}
	});
	powerMonitor.on('lock-screen', () => {
		diagnostics.info('power.lock');
		broadcastLifecycleEvent({ type: 'lock-screen' });
	});
	powerMonitor.on('unlock-screen', () => {
		diagnostics.info('power.unlock');
		broadcastLifecycleEvent({ type: 'unlock-screen' });
	});

	// Network connectivity and interface change monitoring
	const checkNetworkNow = () => {
		const ifaces = os.networkInterfaces();
		const fp = networkFingerprint(ifaces);
		const online =
			net.isOnline() &&
			(hasExternalNetwork(ifaces) || settings.systems.some((s) => isLoopbackOrigin(s.origin)));
		if (online !== networkOnline || fp !== lastNetworkFingerprint) {
			const cameOnline = online && !networkOnline;
			networkOnline = online;
			lastNetworkFingerprint = fp;
			diagnostics.info('network.changed', `online=${online}`);
			broadcastLifecycleEvent({ type: 'network', online });
			if (cameOnline) {
				for (const h of hosts.values()) {
					if (h.offline) void attemptReconnect(h);
				}
			}
		}
	};
	lastNetworkFingerprint = networkFingerprint(os.networkInterfaces());
	networkOnline = net.isOnline();
	networkTimer = setInterval(checkNetworkNow, 5_000);
	networkTimer.unref();

	// OS do not disturb / focus monitoring (sounds only, never suppresses incoming calls)
	const checkDndNow = async () => {
		const next = await detectSystemDoNotDisturb();
		if (next !== dndActive) {
			dndActive = next;
			diagnostics.info('dnd.changed', `quiet=${dndActive}`);
			broadcastLifecycleEvent({ type: 'dnd', quiet: dndActive });
		}
	};
	void checkDndNow();
	dndTimer = setInterval(() => void checkDndNow(), 10_000);
	dndTimer.unref();
}

function start(): void {
	app.on('second-instance', (_e, args) => {
		// The fax printer's link: printouts wait for the app
		if (args.some(faxWake)) {
			void faxService?.woken();
			return;
		}
		const link = linkInArgs(args);
		if (!appReady) {
			if (link) pendingStartupLink = link;
			return;
		}
		if (link) handleIncomingLink(link);
		else if (settings.systems.length > 0) showMain();
		else setupWin?.focus();
	});

	app.on('open-url', (e, url) => {
		e.preventDefault();
		if (faxWake(url)) {
			if (appReady) void faxService?.woken();
			return;
		}
		if (!appReady) {
			pendingStartupLink = url;
			return;
		}
		handleIncomingLink(url);
	});

	// Never click through TLS certificate errors
	app.on('certificate-error', (event, wc, url, error, _cert, callback) => {
		event.preventDefault();
		callback(false);
		diagnostics.warn('cert.error', `code=${error}`);
		const host = hostByContents.get(wc.id);
		if (host && parseOrigin(url) === host.system.origin) enterOffline(host, true);
	});

	app.on('web-contents-created', (_e, contents) => {
		hardenContents(contents);
		// At the session's end no page holds the quit with its beforeunload (P141)
		contents.on('will-prevent-unload', (e) => {
			if (quitQuestion.sessionEnding) e.preventDefault();
		});
	});
	app.on('before-quit', (e) => {
		// Printouts live only in the printer program: ask once before they are lost
		if (!quitQuestion.allows(faxService)) {
			e.preventDefault();
			return;
		}
		quitting = true;
		if (boundsTimer) clearTimeout(boundsTimer);
		if (networkTimer) clearInterval(networkTimer);
		if (dndTimer) clearInterval(dndTimer);
		for (const h of hosts.values()) clearRetryTimer(h);
		for (const n of activeNotifications.values()) n.close();
		activeNotifications.clear();
		faxService?.stop();
		tray?.destroy();
		tray = null;
		if (powerBlockerId !== null && powerSaveBlocker.isStarted(powerBlockerId)) {
			powerSaveBlocker.stop(powerBlockerId);
			powerBlockerId = null;
		}
	});
	app.on('will-quit', () => globalShortcut.unregisterAll());
	// The phone lives in the tray: closing windows does not quit the app
	app.on('window-all-closed', () => undefined);
	app.on('activate', () => {
		if (!appReady) return;
		if (settings.systems.length > 0) showMain();
		else openSetup('first');
	});

	void app.whenReady().then(() => {
		app.setAppUserModelId('org.neopbx.desktop');
		const forcedLang = arg('lang');
		lang = pickLanguage(
			table,
			forcedLang ? [forcedLang, ...app.getPreferredSystemLanguages()] : app.getPreferredSystemLanguages()
		);
		tr = translator(table, lang);
		diagnostics = new DiagnosticsLog(path.join(app.getPath('userData'), 'logs'));
		diagnostics.info('app.ready', `version=${version()} platform=${process.platform}`);
		config = new Config(app.getPath('userData'), safeStorage);
		settings = config.load();
		emergencyLists = new EmergencyLists(path.join(app.getPath('userData'), 'emergency-numbers.json'));
		policy = readPolicy(policyPath(process.platform, process.env));
		appReady = true;

		serveAppPages();
		guardDefaultSession();
		handleIpc();

		const trayImg = icon(process.platform === 'win32' ? 16 : 32);
		const traySize = trayImg.getSize();
		baseTrayIcon = { bgra: trayImg.toBitmap(), width: traySize.width, height: traySize.height };
		tray = new Tray(trayImg);
		tray.on('click', () => (settings.systems.length > 0 ? showMain() : openSetup('first')));

		applyAllHotkeys(settings.hotkeys);
		startSystemMonitors();
		// The computer's session ends: never held or delayed, nothing asked (P141). Once ready: a signal
		// handler set before that is replaced by Electron's own, which quits through the question
		watchSessionEnd({ powerMonitor, signals: process.platform === 'win32' ? null : process, app }, (source) =>
			onSessionEnd(source, {
				log: (s) => diagnostics.info('session.ending', `source=${s}`),
				sessionEnds: () => quitQuestion.sessionEnds(),
				stopPrinter: () => faxService?.stop(),
				quit: () => app.quit(),
				exit: () => {
					diagnostics.warn('session.quit_held');
					faxService?.stop();
					app.exit(0);
				},
				later: (run, ms) => setTimeout(run, ms).unref()
			})
		);

		const startHidden = argv.includes('--hidden') && !argv.some(faxWake);
		const preset = serverOrigin(arg('server') ?? '');
		if (settings.systems.length === 0) {
			openSetup('first', preset ?? '');
		} else {
			applyProtocols(settings.protocols);
			const front = activeSystem(settings.systems, settings.activeSystemId);
			for (const sys of settings.systems) {
				createSystemHost(sys, !startHidden && sys.id === front?.id);
			}
		}

		updateAllUi();
		startFaxService();

		const startupLink = pendingStartupLink ?? linkInArgs(argv);
		pendingStartupLink = null;
		if (startupLink) handleIncomingLink(startupLink);
	});
}

if (!app.requestSingleInstanceLock()) app.quit();
else start();
