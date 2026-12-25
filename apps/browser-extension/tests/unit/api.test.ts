import { describe, expect, it, vi } from 'vitest';
import {
	ApiError,
	health,
	NOT_NEOPBX,
	placeCall,
	serverOrigin,
	startPairing,
	UNREACHABLE
} from '../../src/api.ts';

function answer(status: number, body: unknown) {
	return vi.fn(
		async () =>
			new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
	);
}

describe('the server address', () => {
	it('gets https when people leave it out, and keeps only the origin', () => {
		expect(serverOrigin('pbx.fernhill.example')).toBe('https://pbx.fernhill.example');
		expect(serverOrigin(' https://pbx.fernhill.example:8443/phone ')).toBe(
			'https://pbx.fernhill.example:8443'
		);
	});

	it('takes plain http only for this computer', () => {
		expect(serverOrigin('http://127.0.0.1:3376')).toBe('http://127.0.0.1:3376');
		expect(serverOrigin('http://localhost:3376')).toBe('http://localhost:3376');
		expect(serverOrigin('http://127.1')).toBe('http://127.0.0.1');
		expect(serverOrigin('http://[::1]:3376')).toBe('http://[::1]:3376');
		expect(serverOrigin('http://pbx.fernhill.example')).toBeNull();
		expect(serverOrigin('http://127.fernhill.example')).toBeNull();
		expect(serverOrigin('http://127.0.0.1.fernhill.example')).toBeNull();
		expect(serverOrigin('ftp://pbx.fernhill.example')).toBeNull();
		expect(serverOrigin('https://user:pw@pbx.fernhill.example')).toBeNull();
	});
});

describe('requests', () => {
	it('know a NeoPBX server by its health answer', async () => {
		await expect(
			health(
				answer(200, { success: true, data: { status: 'ok', product: 'neopbx', version: '0.0.66' } }),
				'https://x'
			)
		).resolves.toBe('0.0.66');
		await expect(
			health(answer(200, { success: true, data: { status: 'ok', version: '1' } }), 'https://x')
		).rejects.toMatchObject({ code: NOT_NEOPBX });
		await expect(
			health(
				vi.fn(async () => new Response('<html>')),
				'https://x'
			)
		).rejects.toMatchObject({
			code: NOT_NEOPBX
		});
		await expect(
			health(
				vi.fn(async () => {
					throw new TypeError('network');
				}),
				'https://x'
			)
		).rejects.toMatchObject({ code: UNREACHABLE });
	});

	it('send the poll secret and the token as bearer values and no cookies', async () => {
		const f = answer(201, {
			success: true,
			data: {
				id: 'p1',
				code: 'WDJB-MJHT',
				verification_path: '/click-to-call',
				expires_at: '2026-12-06T10:00:00.000Z',
				interval_seconds: 3
			}
		});
		await startPairing(f, 'https://pbx', 'secret-of-the-extension', 'Firefox (Linux)');
		const [url, init] = f.mock.calls[0] as unknown as [string, RequestInit];
		expect(url).toBe('https://pbx/api/clicktocall/pairings');
		expect(init.credentials).toBe('omit');
		expect((init.headers as Record<string, string>).Authorization).toBe('Bearer secret-of-the-extension');
		expect(JSON.parse(init.body as string)).toEqual({ client_name: 'Firefox (Linux)' });
	});

	it('pass the server’s refusal on with its sentence and code', async () => {
		const f = answer(409, {
			success: false,
			error: 'None of the extension’s devices is registered.',
			code: 'no_device_online'
		});
		const err = await placeCall(f, 'https://pbx', 'npt_x', '202').catch((e: unknown) => e);
		expect(err).toBeInstanceOf(ApiError);
		expect(err).toMatchObject({
			status: 409,
			code: 'no_device_online',
			message: 'None of the extension’s devices is registered.'
		});
	});

	it('refuse an approval page outside the server', async () => {
		const f = answer(201, {
			success: true,
			data: {
				id: 'p1',
				code: 'WDJB-MJHT',
				verification_path: 'https://evil.example/',
				expires_at: 'x',
				interval_seconds: 3
			}
		});
		await expect(startPairing(f, 'https://pbx', 'secret', 'Chrome')).rejects.toMatchObject({
			code: NOT_NEOPBX
		});
	});
});
