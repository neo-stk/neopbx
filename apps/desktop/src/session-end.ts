/**
 * The computer's session ends (shutdown, restart, sign-out). NeoPBX never
 * holds or delays that (P141): the quit question is skipped and the fax
 * printer stops taking printouts at once. What the print system still
 * queues stays there for the next start; printouts the printer program
 * already took are counted as lost and said at the next start.
 *
 * What tells the app, per system:
 * - Linux: logind's PrepareForShutdown before a shutdown or restart
 *   (powerMonitor 'shutdown'); at sign-out, and after that signal, the
 *   session's SIGTERM and SIGHUP, which Electron would otherwise turn into
 *   a quit that asks.
 * - macOS: NSWorkspaceWillPowerOffNotification (powerMonitor 'shutdown')
 *   before loginwindow asks the app to quit; SIGTERM when something else
 *   ends the app.
 * - Windows: WM_ENDSESSION on the app's windows (BrowserWindow
 *   'session-end'). No before-quit follows: Windows ends the process.
 *   WM_QUERYENDSESSION is left to its default, so the app never asks
 *   Windows to wait.
 */

export type SessionEndSource = 'shutdown' | 'SIGTERM' | 'SIGHUP' | 'session-end';

type On<E extends string, L> = { on(event: E, listener: L): unknown };

export interface SessionEndSources {
	/** Electron's powerMonitor */
	powerMonitor: On<'shutdown', () => void>;
	/** The process's signals; null on Windows, which has none of these */
	signals: On<'SIGTERM' | 'SIGHUP', () => void> | null;
	/** Electron's app, for the windows it makes */
	app: On<'browser-window-created', (event: unknown, window: On<'session-end', () => void>) => void>;
}

/** Calls ended with what said so, for every signal: after 'shutdown' the SIGTERM still has to quit the app. */
export function watchSessionEnd(s: SessionEndSources, ended: (source: SessionEndSource) => void): void {
	s.powerMonitor.on('shutdown', () => ended('shutdown'));
	s.signals?.on('SIGTERM', () => ended('SIGTERM'));
	s.signals?.on('SIGHUP', () => ended('SIGHUP'));
	s.app.on('browser-window-created', (_e, window) => window.on('session-end', () => ended('session-end')));
}
