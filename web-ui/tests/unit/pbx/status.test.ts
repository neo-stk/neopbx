// @vitest-environment node
/**
 * The phone system page's words for the link's status, read from answers
 * recorded with Asterisk switched off, connected, and owing a restart with
 * a file changed by hand.
 */
import { expect, test } from 'vitest';
import type { PBXStatus } from '../../../src/lib/api/pbx.ts';
import { driftFiles, hasDrift, linkState, linkStatus, restartOwed } from '../../../src/lib/pbx/status.ts';
import off from '../../fixtures/settings/pbx-status-off.json';
import restart from '../../fixtures/settings/pbx-status-restart.json';
import up from '../../fixtures/settings/pbx-status-up.json';

const OFF = off.data as PBXStatus;
const UP = up.data as PBXStatus;
const RESTART = restart.data as PBXStatus;
const DOWN: PBXStatus = { ...UP, link: { ...UP.link!, connected: false, error: 'connection refused' } };

test('the three states and their words', () => {
	expect([linkState(OFF), linkState(DOWN), linkState(UP)]).toEqual(['off', 'down', 'up']);
	expect(linkStatus(OFF)).toEqual({ tone: 'neutral', key: 'pbx.state_off' });
	expect(linkStatus(DOWN)).toEqual({ tone: 'danger', key: 'pbx.state_down' });
	expect(linkStatus(UP)).toEqual({ tone: 'good', key: 'pbx.state_up' });
});

test('a restart is owed until one is on its way', () => {
	expect(restartOwed(UP)).toBe(false);
	expect(restartOwed(RESTART)).toBe(true);
	expect(restartOwed({ ...RESTART, restart: { ...RESTART.restart!, scheduled: 'idle' } })).toBe(false);
});

test('files changed by hand, removed ones marked', () => {
	expect(hasDrift(UP)).toBe(false);
	expect(driftFiles(RESTART, (f) => `${f} gone`)).toEqual(['rtp.conf']);
	const missing: PBXStatus = {
		...RESTART,
		config: { ...RESTART.config!, drift: [{ file: 'rtp.conf', kind: 'missing' }] }
	};
	expect(driftFiles(missing, (f) => `${f} gone`)).toEqual(['rtp.conf gone']);
	expect(driftFiles(OFF, (f) => f)).toEqual([]);
});
