/**
 * Why "Mark addresses as confirmed" left accounts out: one entry per
 * reason the server gave (skipped[].code of POST /api/users/email-confirmations),
 * with the language key that names it and how many accounts it covers, in
 * the order of SKIP_REASONS. A code this console does not know counts as
 * people.skip_other.
 */

const REASON_KEYS = {
	email_confirmed_elsewhere: 'people.skip_email_confirmed_elsewhere',
	email_already_confirmed: 'people.skip_email_already_confirmed',
	email_missing: 'people.skip_email_missing',
	owner_account: 'people.skip_owner_account',
	system_role_account: 'people.skip_system_role_account',
	account_opens_door: 'people.skip_account_opens_door',
	cannot_manage_account: 'people.skip_cannot_manage_account',
	account_not_found: 'people.skip_account_not_found'
} as const;

const OTHER_KEY = 'people.skip_other';

export const SKIP_REASONS = Object.keys(REASON_KEYS) as (keyof typeof REASON_KEYS)[];

export interface SkipReason {
	key: string;
	count: number;
}

export function skipReasons(skipped: readonly { code: string }[]): SkipReason[] {
	const counts = new Map<string, number>();
	for (const s of skipped) {
		const key = REASON_KEYS[s.code as keyof typeof REASON_KEYS] ?? OTHER_KEY;
		counts.set(key, (counts.get(key) ?? 0) + 1);
	}
	return [...Object.values(REASON_KEYS), OTHER_KEY]
		.filter((key) => counts.has(key))
		.map((key) => ({ key, count: counts.get(key) ?? 0 }));
}
