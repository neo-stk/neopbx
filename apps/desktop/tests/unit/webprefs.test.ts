import { describe, expect, it } from 'vitest';
import { callerWebPreferences } from '../../src/webprefs.ts';

describe("a phone system's window", () => {
	it('lets audio start without a click, so a silent emergency call sends from its first moment (P84b (1))', () => {
		const p = callerWebPreferences('persist:system-1', '/app/preload.cjs', [
			'--neopbx-server=https://pbx.example.com'
		]);
		expect(p.autoplayPolicy).toBe('no-user-gesture-required');
		expect(p).toMatchObject({
			partition: 'persist:system-1',
			preload: '/app/preload.cjs',
			additionalArguments: ['--neopbx-server=https://pbx.example.com'],
			contextIsolation: true,
			sandbox: true,
			nodeIntegration: false,
			webSecurity: true,
			backgroundThrottling: false
		});
	});
});
