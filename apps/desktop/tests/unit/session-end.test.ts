import { EventEmitter } from 'node:events';
import { describe, expect, it } from 'vitest';
import { watchSessionEnd, type SessionEndSource } from '../../src/session-end.ts';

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
