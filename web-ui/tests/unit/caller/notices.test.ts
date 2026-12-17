/**
 * The softphone's notices on the call screen (#2356): one shows once, and
 * while an emergency notice stays on screen the others wait behind it.
 */
import { beforeEach, describe, expect, test, vi } from 'vitest';
import en from '../../../../neopbx-server/console/static/files/lang/en.json';
import { setStrings } from '#lib/i18n/i18n.svelte.ts';
import type { Snapshot } from '../../../src/lib/softphone/types.ts';

const caller = vi.hoisted(() => ({ phone: null, profile: null, nameOf: (_n: string, f: string) => f }));
vi.mock('#lib/webcaller/caller.svelte.ts', () => ({ caller }));

const { ui } = await import('../../../src/lib/caller/ui.svelte.ts');

type Strings = Parameters<typeof setStrings>[2];

function snap(notice: Snapshot['notice'], emergency: Snapshot['emergency_notice'] = null): Snapshot {
	return { calls: [], notice, emergency_notice: emergency } as unknown as Snapshot;
}

describe('the notices of the softphone', () => {
	beforeEach(() => {
		setStrings('en', 'ltr', en as unknown as Strings);
		ui.notice = '';
		// The first snapshot a screen sees says nothing that came before
		ui.follow(snap({ seq: 1, code: 'hangup_sent' }));
		expect(ui.notice).toBe('');
	});

	test('a new notice shows once', () => {
		ui.follow(snap({ seq: 2, code: 'hangup_not_sent' }));
		expect(ui.notice).toBe(en.caller.call.hangup_not_sent);
		ui.notice = '';
		ui.follow(snap({ seq: 2, code: 'hangup_not_sent' }));
		expect(ui.notice).toBe('');
	});

	test('while an emergency notice stays, another waits behind it and shows once it is closed', () => {
		const emergency = { seq: 1, code: 'emergency_may_not_be_out' } as const;
		ui.follow(snap({ seq: 1, code: 'hangup_sent' }, emergency));
		ui.follow(snap({ seq: 2, code: 'hangup_not_sent' }, emergency));
		expect(ui.notice).toBe('');
		ui.follow(snap({ seq: 2, code: 'hangup_not_sent' }, null));
		expect(ui.notice).toBe(en.caller.call.hangup_not_sent);
	});
});
