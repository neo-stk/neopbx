// @vitest-environment node
import { describe, expect, test } from 'vitest';
import { CLIENT_ID_KEY, clientIdentity, newClientId } from '#lib/softphone/client.ts';

function store(initial: Record<string, string> = {}) {
	const m = new Map(Object.entries(initial));
	return { read: (k: string) => m.get(k) ?? null, write: (k: string, v: string) => void m.set(k, v), m };
}

describe('the client identity', () => {
	test('makes an id once and keeps it', () => {
		const s = store();
		let made = 0;
		const make = () => `client-${++made}-0000000000000`;
		const a = clientIdentity(s.read, s.write, null, make);
		const b = clientIdentity(s.read, s.write, null, make);
		expect(a).toEqual({ client_id: 'client-1-0000000000000', client_kind: 'web' });
		expect(b.client_id).toBe(a.client_id);
		expect(s.m.get(CLIENT_ID_KEY)).toBe(a.client_id);
	});

	test('replaces a kept id that is not one', () => {
		const s = store({ [CLIENT_ID_KEY]: 'short' });
		expect(clientIdentity(s.read, s.write, null, () => 'a-new-id-of-sixteen').client_id).toBe(
			'a-new-id-of-sixteen'
		);
	});

	test('is the desktop app with the computer name inside the app', () => {
		const s = store({ [CLIENT_ID_KEY]: 'kept-id-0000000000001' });
		expect(clientIdentity(s.read, s.write, { deviceName: 'clara-laptop' })).toEqual({
			client_id: 'kept-id-0000000000001',
			client_kind: 'desktop',
			client_name: 'clara-laptop'
		});
		expect(clientIdentity(s.read, s.write, {})).toEqual({
			client_id: 'kept-id-0000000000001',
			client_kind: 'desktop'
		});
	});

	test('new ids are 32 characters the server takes', () => {
		const id = newClientId();
		expect(id).toMatch(/^[A-Za-z0-9_-]{32}$/);
		expect(newClientId()).not.toBe(id);
	});
});
