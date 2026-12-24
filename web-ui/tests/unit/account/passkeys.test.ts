// @vitest-environment node
import { describe, expect, test } from 'vitest';
import { passkeyAddedLine, passkeyKind, removesLastFactor } from '../../../src/lib/account/passkeys.ts';
import {
	creationOptions,
	credentialJSON,
	fromBase64url,
	requestOptions,
	toBase64url
} from '../../../src/lib/api/passkeys.ts';

describe('the words for a passkey', () => {
	test('a passkey added under the default name is not named twice (#198)', () => {
		expect(passkeyAddedLine('Passkey', 'Passkey').key).toBe('account.passkey_added_plain');
		expect(passkeyAddedLine('', 'Passkey').key).toBe('account.passkey_added_plain');
		expect(passkeyAddedLine('Work laptop', 'Passkey')).toEqual({
			key: 'account.passkey_added',
			values: { name: 'Work laptop' }
		});
	});

	test('a synced passkey, one on a device and a security key read apart', () => {
		expect(passkeyKind({ synced: true, passwordless: true })).toBe('account.passkey_kind_synced');
		expect(passkeyKind({ synced: false, passwordless: true })).toBe('account.passkey_kind_device');
		expect(passkeyKind({ synced: false, passwordless: false })).toBe('account.passkey_kind_key');
	});

	test('only the last passkey of an account without the app is its last factor', () => {
		expect(removesLastFactor(1, ['passkey'])).toBe(true);
		expect(removesLastFactor(1, ['totp', 'passkey'])).toBe(false);
		expect(removesLastFactor(2, ['passkey'])).toBe(false);
	});
});

describe('the browser side of a ceremony', () => {
	test('base64url goes both ways without padding', () => {
		const bytes = new Uint8Array([0, 251, 255, 16, 63]);
		const text = toBase64url(bytes);
		expect(text).toBe('APv_ED8');
		expect(new Uint8Array(fromBase64url(text))).toEqual(bytes);
	});

	test('the server options become bytes where the browser wants bytes', () => {
		const create = creationOptions({
			publicKey: {
				challenge: 'AQID',
				rp: { id: 'pbx.fernhill.example', name: 'NeoPBX' },
				user: { id: 'BAUG', name: 'e2e_user', displayName: 'Ben Schulz' },
				excludeCredentials: [{ id: 'BwgJ', type: 'public-key' }]
			}
		});
		expect(new Uint8Array(create.publicKey!.challenge as ArrayBuffer)).toEqual(new Uint8Array([1, 2, 3]));
		expect(new Uint8Array(create.publicKey!.user.id as ArrayBuffer)).toEqual(new Uint8Array([4, 5, 6]));
		expect(new Uint8Array(create.publicKey!.excludeCredentials![0]!.id as ArrayBuffer)).toEqual(
			new Uint8Array([7, 8, 9])
		);
		const get = requestOptions({
			publicKey: { challenge: 'AQID', allowCredentials: [{ id: 'BwgJ', type: 'public-key' }] }
		});
		expect(new Uint8Array(get.publicKey!.allowCredentials![0]!.id as ArrayBuffer)).toEqual(
			new Uint8Array([7, 8, 9])
		);
	});

	test('the answer goes back as the JSON the server reads', () => {
		const assertion = {
			id: 'BwgJ',
			rawId: new Uint8Array([7, 8, 9]).buffer,
			type: 'public-key',
			authenticatorAttachment: 'platform',
			response: {
				clientDataJSON: new Uint8Array([1]).buffer,
				authenticatorData: new Uint8Array([2]).buffer,
				signature: new Uint8Array([3]).buffer,
				userHandle: new Uint8Array([4]).buffer
			},
			getClientExtensionResults: () => ({})
		} as unknown as PublicKeyCredential;
		expect(credentialJSON(assertion)).toEqual({
			id: 'BwgJ',
			rawId: 'BwgJ',
			type: 'public-key',
			authenticatorAttachment: 'platform',
			response: { clientDataJSON: 'AQ', authenticatorData: 'Ag', signature: 'Aw', userHandle: 'BA' },
			clientExtensionResults: {}
		});
	});
});
