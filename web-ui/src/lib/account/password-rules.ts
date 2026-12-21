/**
 * The password rules in words, where a password is chosen, and the length
 * check before the server is asked. The server checks every rule
 * (security.PasswordPolicy.Problems).
 */

import type { PasswordPolicy } from '#lib/api/password-policy.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';

/** The most characters a password may have (auth.MaxPasswordLength), counted as UTF-16 units like the server */
export const PASSWORD_MAX = 128;

/** The rules of a server that never saved any, as the first-run setup has them */
export const DEFAULT_POLICY: PasswordPolicy = {
	min_length: 8,
	require_mixed_case: false,
	require_digit: false,
	require_symbol: false,
	refuse_common: false,
	refuse_username: false
};

/** The rules as the hint under a password field */
export function passwordHint(p: PasswordPolicy): string {
	const rules = [t('password_rule.hint', { count: p.min_length })];
	if (p.require_mixed_case) rules.push(t('password_rule.mixed_case'));
	if (p.require_digit) rules.push(t('password_rule.digit'));
	if (p.require_symbol) rules.push(t('password_rule.symbol'));
	if (p.refuse_common) rules.push(t('password_rule.common'));
	if (p.refuse_username) rules.push(t('password_rule.username'));
	return rules.join(' ');
}

/** What is wrong with the length of a new password; undefined when it is fine */
export function passwordProblem(password: string, p: PasswordPolicy = DEFAULT_POLICY): string | undefined {
	if (password.length < p.min_length)
		return t('api_errors.password_policy_too_short', { count: p.min_length });
	if (password.length > PASSWORD_MAX) return t('password_rule.too_long');
	return undefined;
}
