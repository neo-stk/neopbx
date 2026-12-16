/**
 * The web preferences of a phone system's window, which runs the server's
 * web caller. Kept apart from main.ts so a test holds them.
 */
export interface CallerWebPreferences {
	partition: string;
	preload: string;
	additionalArguments: string[];
	contextIsolation: true;
	sandbox: true;
	nodeIntegration: false;
	webSecurity: true;
	allowRunningInsecureContent: false;
	experimentalFeatures: false;
	webviewTag: false;
	navigateOnDragDrop: false;
	spellcheck: false;
	backgroundThrottling: false;
	autoplayPolicy: 'no-user-gesture-required';
}

export function callerWebPreferences(
	partition: string,
	preload: string,
	args: string[]
): CallerWebPreferences {
	return {
		partition,
		preload,
		additionalArguments: args,
		contextIsolation: true,
		sandbox: true,
		nodeIntegration: false,
		webSecurity: true,
		allowRunningInsecureContent: false,
		experimentalFeatures: false,
		webviewTag: false,
		navigateOnDragDrop: false,
		spellcheck: false,
		backgroundThrottling: false,
		// The tray, the shortcut and tel: links dial without a click in the
		// window. The silent track of an emergency call without a microphone
		// is Web Audio, which Chromium's own policy holds suspended until a
		// click; a call must send from its first moment (P84b (1)). Set
		// here so a later Electron default cannot change it.
		autoplayPolicy: 'no-user-gesture-required'
	};
}
