// @vitest-environment node
import { describe, expect, test, vi } from 'vitest';
import { ApiError } from '../../../src/lib/api/client.ts';
import {
	codeDigits,
	hasNotices,
	readLoginQuery,
	refusalText,
	withoutNotices
} from '../../../src/lib/public/login.ts';
import { DEFAULT_POLICY, passwordHint, passwordProblem } from '../../../src/lib/account/password-rules.ts';
import { safeReturnPath } from '../../../src/lib/public/returnUrl.ts';
import { tokenFromHash } from '../../../src/lib/public/link-token.ts';

vi.mock('$app/paths', () => ({ resolve: (p: string) => p || '/', asset: (p: string) => '/' + p }));

describe('the sign-in address', () => {
	test('return is followed only to a page of this console', () => {
		expect(readLoginQuery('?return=%2F%3Ffrom%3Dmail').returnPath).toBe('/?from=mail');
		expect(readLoginQuery('?return=%2F%2Fevil.example').returnPath).toBeNull();
		expect(readLoginQuery('?return=https%3A%2F%2Fevil.example%2F').returnPath).toBeNull();
		expect(readLoginQuery('?return=%2Fapi%2Fusers').returnPath).toBeNull();
	});

	test('the public pages are no place to return to', () => {
		for (const p of ['/login', '/setup', '/set-password', '/logout', '/login?x=1'])
			expect(safeReturnPath(p), p).toBeNull();
		expect(safeReturnPath('/settings')).toBe('/settings');
		expect(safeReturnPath('/setup-guide')).toBe('/setup-guide');
	});

	test('the reason of an ended session picks its sentence', () => {
		expect(readLoginQuery('?expired=1&reason=session_idle').endedKey).toBe('auth.ended_idle');
		expect(readLoginQuery('?expired=1&reason=session_signed_out').endedKey).toBe('auth.ended_signed_out');
		expect(readLoginQuery('?expired=1&reason=session_provider_sign_in').endedKey).toBe(
			'auth.ended_provider_sign_in'
		);
		expect(readLoginQuery('?expired=1').endedKey).toBe('auth.ended_expired');
		expect(readLoginQuery('?expired=1&reason=something_else').endedKey).toBe('auth.ended_expired');
	});

	test('someone who was never signed in hears nothing about an ended session', () => {
		expect(readLoginQuery('?expired=1&reason=session_required&return=%2F').endedKey).toBeNull();
		expect(readLoginQuery('').endedKey).toBeNull();
	});

	test('the notices leave the address, the way back stays', () => {
		const href = 'http://localhost/login?expired=1&return=%2Fx&reason=session_idle';
		expect(hasNotices(href)).toBe(true);
		expect(withoutNotices(href)).toBe('/login?return=%2Fx');
		expect(hasNotices('http://localhost/login?return=%2Fx')).toBe(false);
	});
});

describe('refusals', () => {
	test("the server's own sentence, the lockout's too", () => {
		const locked = new ApiError('Too many failed sign-ins for this account.', 429, {
			code: 'account_locked'
		});
		expect(refusalText(locked, 'auth.sign_in_failed')).toBe('Too many failed sign-ins for this account.');
		const wrong = new ApiError('Wrong username or password.', 401, { code: 'invalid_credentials' });
		expect(refusalText(wrong, 'auth.sign_in_failed')).toBe('Wrong username or password.');
	});

	test("the rate limiter's English refusal gets the page's own sentence", () => {
		const limited = new ApiError('Too many sign-in attempts.', 429, { code: 'login_rate_limited' });
		expect(refusalText(limited, 'auth.sign_in_failed')).toBe('auth.too_many_attempts');
		const codes = new ApiError('Too many codes.', 429, { code: 'second_factor_rate_limited' });
		expect(refusalText(codes, 'auth.code_failed')).toBe('auth.too_many_attempts');
	});

	test('a lost connection and an answer of the wrong shape', () => {
		expect(refusalText(new ApiError('x', 0), 'auth.sign_in_failed')).toContain('Could not reach the server');
		expect(refusalText(new ApiError('x', 200, { code: 'invalid_response' }), 'auth.sign_in_failed')).toBe(
			'auth.sign_in_failed'
		);
		expect(refusalText(new Error('boom'), 'auth.sign_in_failed')).toBe('auth.sign_in_failed');
	});
});

describe('the password rule', () => {
	test('8 to 128 characters, counted as the server counts them', () => {
		expect(passwordProblem('1234567')).toBe('api_errors.password_policy_too_short');
		expect(passwordProblem('12345678')).toBeUndefined();
		expect(passwordProblem('x'.repeat(128))).toBeUndefined();
		expect(passwordProblem('x'.repeat(129))).toBe('password_rule.too_long');
		// A character outside the BMP counts twice on the server too
		expect(passwordProblem('🔑🔑🔑🔑')).toBeUndefined();
		expect(passwordProblem('🔑🔑🔑')).toBe('api_errors.password_policy_too_short');
	});

	test('the rules of the server show before a person types', () => {
		expect(passwordHint(DEFAULT_POLICY)).toBe('password_rule.hint');
		const strict = { ...DEFAULT_POLICY, min_length: 10, require_mixed_case: true, refuse_username: true };
		expect(passwordHint(strict)).toBe('password_rule.hint password_rule.mixed_case password_rule.username');
		expect(passwordProblem('123456789', strict)).toBe('api_errors.password_policy_too_short');
	});

	test('the code field keeps six digits', () => {
		expect(codeDigits('123 456')).toBe('123456');
		expect(codeDigits('12a34-5678')).toBe('123456');
	});
});

describe('the token of a password link', () => {
	test('read from the fragment when it has the shape of a token', () => {
		const token = 'a'.repeat(64);
		expect(tokenFromHash('#' + token)).toBe(token);
		expect(tokenFromHash('#short')).toBe('');
		expect(tokenFromHash('#' + 'a'.repeat(30) + '<script>')).toBe('');
		expect(tokenFromHash('#%E0%A4%A')).toBe('');
		expect(tokenFromHash('')).toBe('');
	});
});
