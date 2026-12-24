// @vitest-environment node
/**
 * The web caller asks for SIP credentials only once the profile says the
 * person has an extension (#828).
 */
import { describe, expect, test, vi } from 'vitest';
import type { WebCallerProfile } from '../../../src/lib/api/webcaller.ts';
import type { Credentials, SoftphoneDeps } from '../../../src/lib/softphone/softphone.ts';
import { afterProfile } from '../../../src/lib/webcaller/profile-gate.ts';

const creds = { device_id: 'dev-1' } as unknown as Credentials;

function deps() {
	const credentials = vi.fn(async () => creds);
	return { credentials, deps: { credentials } as unknown as SoftphoneDeps };
}

describe('the credentials request after the profile', () => {
	test('is not sent for a person without an extension, who gets no_extension', async () => {
		const d = deps();
		const gated = afterProfile(d.deps, async () => ({ extension: null }) as unknown as WebCallerProfile);
		await expect(gated.credentials()).rejects.toEqual({ status: 409, code: 'no_extension' });
		expect(d.credentials).not.toHaveBeenCalled();
	});

	test('waits for the profile, then goes out for a person with an extension', async () => {
		const d = deps();
		let answer!: (p: WebCallerProfile) => void;
		const profile = new Promise<WebCallerProfile>((r) => (answer = r));
		const pending = afterProfile(d.deps, () => profile).credentials();
		await Promise.resolve();
		expect(d.credentials).not.toHaveBeenCalled();
		answer({ extension: { id: '7', number: '201' } } as unknown as WebCallerProfile);
		await expect(pending).resolves.toBe(creds);
		expect(d.credentials).toHaveBeenCalledOnce();
	});

	test('goes out as before when the profile could not be read', async () => {
		const d = deps();
		await expect(afterProfile(d.deps, async () => null).credentials()).resolves.toBe(creds);
	});
});
