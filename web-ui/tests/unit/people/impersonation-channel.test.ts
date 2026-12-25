// @vitest-environment node
import { describe, expect, test, vi } from 'vitest';
import { announceImpersonationChange, onImpersonationChange } from '../../../src/lib/api/impersonation.ts';

const settle = () => new Promise((r) => setTimeout(r, 30));

describe('the tab channel of Sign in as', () => {
	test('the tab that starts or stops does not load its old page again', async () => {
		const reload = vi.fn();
		const stop = onImpersonationChange(reload);
		announceImpersonationChange();
		await settle();
		expect(reload).not.toHaveBeenCalled();
		stop();
	});

	test('another tab loads again', async () => {
		const reload = vi.fn();
		const stop = onImpersonationChange(reload);
		const other = new BroadcastChannel('neopbx-impersonation');
		other.postMessage({ type: 'changed', tab: 'another-tab' });
		await settle();
		expect(reload).toHaveBeenCalledTimes(1);
		other.close();
		stop();
	});
});
