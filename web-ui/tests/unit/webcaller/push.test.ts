// @vitest-environment node
/**
 * Switching push on for a browser: permission, subscription with the
 * server's key, saving it, and what each refusal says.
 */
import { describe, expect, test, vi } from 'vitest';
import {
	browserLabel,
	enablePush,
	forgetPush,
	keyBytes,
	pushSupport,
	type PushDeps
} from '../../../src/lib/webcaller/push.ts';

const SERVER_POINT =
	'BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4';

function fakeSub(key: Uint8Array | null, endpoint = 'https://fcm.googleapis.com/fcm/send/abc') {
	return {
		options: { applicationServerKey: key ? key.buffer : null },
		unsubscribe: vi.fn(async () => true),
		toJSON: () => ({ endpoint, expirationTime: null, keys: { p256dh: 'p', auth: 'a' } })
	} as unknown as PushSubscription & { unsubscribe: ReturnType<typeof vi.fn> };
}

function deps(over: Partial<PushDeps> = {}): PushDeps & { saved: unknown[] } {
	const saved: unknown[] = [];
	return {
		saved,
		permission: () => 'granted',
		requestPermission: async () => 'granted',
		current: async () => null,
		subscribe: async (key) => fakeSub(key),
		save: async (input) => {
			saved.push(input);
			return { id: '5' };
		},
		label: 'Firefox, Linux',
		...over
	};
}

describe('pushSupport', () => {
	test('iOS needs the home screen first; without a push manager there is none', () => {
		const all = {
			hasServiceWorker: true,
			hasPushManager: true,
			hasNotification: true,
			ios: false,
			standalone: false
		};
		expect(pushSupport(all)).toBe('supported');
		expect(pushSupport({ ...all, hasPushManager: false, hasNotification: false, ios: true })).toBe(
			'install_first'
		);
		expect(pushSupport({ ...all, hasPushManager: false })).toBe('unsupported');
	});
});

describe('enablePush', () => {
	test('asks once, subscribes with the server key and saves what the browser made', async () => {
		const request = vi.fn(async () => 'granted' as NotificationPermission);
		const subscribe = vi.fn(async (key: Uint8Array<ArrayBuffer>) => fakeSub(key));
		const d = deps({ permission: () => 'default', requestPermission: request, subscribe });
		expect(await enablePush(d, SERVER_POINT)).toEqual({ ok: true, id: '5' });
		expect(request).toHaveBeenCalledTimes(1);
		expect(subscribe.mock.calls[0]?.[0]).toEqual(keyBytes(SERVER_POINT));
		expect(keyBytes(SERVER_POINT)).toHaveLength(65);
		expect(d.saved).toEqual([
			{
				endpoint: 'https://fcm.googleapis.com/fcm/send/abc',
				expirationTime: null,
				keys: { p256dh: 'p', auth: 'a' },
				label: 'Firefox, Linux'
			}
		]);
	});

	test('a subscription made with another key is replaced', async () => {
		const old = fakeSub(new Uint8Array(65).fill(7));
		const subscribe = vi.fn(async (key: Uint8Array<ArrayBuffer>) => fakeSub(key));
		expect((await enablePush(deps({ current: async () => old, subscribe }), SERVER_POINT)).ok).toBe(true);
		expect(old.unsubscribe).toHaveBeenCalled();
		expect(subscribe).toHaveBeenCalled();
		const same = fakeSub(keyBytes(SERVER_POINT));
		const again = vi.fn();
		await enablePush(deps({ current: async () => same, subscribe: again }), SERVER_POINT);
		expect(again).not.toHaveBeenCalled();
	});

	test('denied, dismissed, push off and a failed save each say so', async () => {
		expect(await enablePush(deps({ permission: () => 'denied' }), SERVER_POINT)).toEqual({
			ok: false,
			reason: 'denied'
		});
		expect(
			await enablePush(
				deps({ permission: () => 'default', requestPermission: async () => 'default' }),
				SERVER_POINT
			)
		).toEqual({ ok: false, reason: 'dismissed' });
		expect(await enablePush(deps(), '')).toEqual({ ok: false, reason: 'push_off' });
		expect(
			await enablePush(
				deps({
					save: async () => {
						throw new Error('no');
					}
				}),
				SERVER_POINT
			)
		).toEqual({ ok: false, reason: 'failed' });
	});
});

describe('browserLabel', () => {
	test('names the browser and the system', () => {
		expect(browserLabel('Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0')).toBe(
			'Firefox, Linux'
		);
		expect(
			browserLabel(
				'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36 Edg/140.0'
			)
		).toBe('Edge, Windows');
		expect(
			browserLabel(
				'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1'
			)
		).toBe('Safari, iOS');
	});
});

describe('forgetPush at sign-out (#464)', () => {
	test('ends the subscription of this browser', async () => {
		const sub = fakeSub(null);
		expect(await forgetPush(async () => sub)).toBe(true);
		expect(sub.unsubscribe).toHaveBeenCalledOnce();
	});

	test('does nothing without a subscription and never throws', async () => {
		expect(await forgetPush(async () => null)).toBe(false);
		expect(
			await forgetPush(async () => {
				throw new Error('no service worker');
			})
		).toBe(false);
	});
});

describe('browserPushSubscription', () => {
	test('returns null when Firefox rejects getSubscription without a push service', async () => {
		const { browserPushSubscription } = await import('#lib/webcaller/push.ts');
		const prev = Object.getOwnPropertyDescriptor(globalThis, 'navigator');
		Object.defineProperty(globalThis, 'navigator', {
			configurable: true,
			value: {
				serviceWorker: {
					getRegistration: async () => ({
						pushManager: {
							getSubscription: async () => {
								throw new DOMException('Error retrieving push subscription.');
							}
						}
					})
				}
			}
		});
		try {
			expect(await browserPushSubscription()).toBeNull();
		} finally {
			if (prev) Object.defineProperty(globalThis, 'navigator', prev);
		}
	});
});
