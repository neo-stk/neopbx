import { EventEmitter } from 'node:events';
import { describe, expect, it } from 'vitest';
import { onSessionEnd, SESSION_END_QUIT_MS, watchSessionEnd, type SessionEndSource } from '../../src/session-end.ts';

function sources(signals = true) {
	const powerMonitor = new EventEmitter();
	const process = signals ? new EventEmitter() : null;
	const app = new EventEmitter();
	const said: SessionEndSource[] = [];
	watchSessionEnd({ powerMonitor, signals: process, app }, (source) => said.push(source));
	return { powerMonitor, process, app, said };
}

describe('the end of the computer session', () => {
	it('a shutdown and the signals that follow are each said, so the signal still quits', () => {
		const s = sources();
		s.powerMonitor.emit('shutdown');
		s.process!.emit('SIGTERM');
		s.process!.emit('SIGHUP');
		expect(s.said).toEqual(['shutdown', 'SIGTERM', 'SIGHUP']);
	});

	it("Windows' end of session reaches the app through any of its windows, also one made later", () => {
		const s = sources(false);
		const first = new EventEmitter();
		const later = new EventEmitter();
		s.app.emit('browser-window-created', {}, first);
		s.app.emit('browser-window-created', {}, later);
		later.emit('session-end');
		expect(s.said).toEqual(['session-end']);
		// Asking whether the session may end is not its end
		first.emit('query-session-end');
		expect(s.said).toEqual(['session-end']);
	});

	it('nothing else is taken for the end of the session', () => {
		const s = sources();
		s.powerMonitor.emit('suspend');
		s.powerMonitor.emit('lock-screen');
		s.process!.emit('SIGINT');
		expect(s.said).toEqual([]);
	});
});

describe("what the app does at the session's end", () => {
	function app() {
		const did: string[] = [];
		const later: [() => void, number][] = [];
		return {
			did,
			later,
			actions: {
				log: (s: SessionEndSource) => did.push(`log ${s}`),
				sessionEnds: () => did.push('sessionEnds'),
				stopPrinter: () => did.push('stopPrinter'),
				quit: () => did.push('quit'),
				exit: () => did.push('exit'),
				later: (run: () => void, ms: number) => later.push([run, ms])
			}
		};
	}

	it("Windows' session end stops the printer at once: no before-quit follows", () => {
		const a = app();
		onSessionEnd('session-end', a.actions);
		expect(a.did).toEqual(['log session-end', 'sessionEnds', 'stopPrinter']);
	});

	it('a signal quits, and ends the app should anything still hold that quit', () => {
		const a = app();
		onSessionEnd('SIGTERM', a.actions);
		expect(a.did).toEqual(['log SIGTERM', 'sessionEnds', 'quit']);
		expect(a.later.map(([, ms]) => ms)).toEqual([SESSION_END_QUIT_MS]);
		a.later[0]![0]();
		expect(a.did.at(-1)).toBe('exit');
	});

	it('the power-off notice only lets the quit that follows through', () => {
		const a = app();
		onSessionEnd('shutdown', a.actions);
		expect(a.did).toEqual(['log shutdown', 'sessionEnds']);
		expect(a.later).toEqual([]);
	});
});
