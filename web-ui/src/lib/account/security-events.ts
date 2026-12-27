/** The words of the own security events (GET /api/me/security-events). Pure, unit tested. */

/** How many events show before Show more */
export const FIRST_EVENTS = 10;

const KEYS: Readonly<Record<string, string>> = {
	'auth.signed_in': 'account.event_signed_in',
	'app_session.signed_in': 'account.event_app_signed_in',
	'auth.sign_in_failed': 'account.event_sign_in_failed',
	'auth.signed_out': 'account.event_signed_out',
	'auth.signed_out_everywhere': 'account.event_signed_out_everywhere',
	'session.ended': 'account.event_session_ended',
	'app_session.removed': 'account.event_session_ended',
	'account.sessions_ended': 'account.event_session_ended',
	'profile.password_changed': 'account.event_password_changed',
	'account.password_set_by_link': 'account.event_password_changed',
	'account.password_link_created': 'account.event_password_link',
	'profile.passkey_added': 'account.event_passkey_added',
	'profile.passkey_removed': 'account.event_passkey_removed',
	'profile.second_factor_enabled': 'account.event_factor_on',
	'profile.second_factor_removed': 'account.event_factor_off',
	'account.second_factor_removed': 'account.event_factor_off',
	'profile.recovery_codes_renewed': 'account.event_codes_renewed',
	'profile.email_confirmed': 'account.event_email_confirmed',
	'account.updated': 'account.event_email_changed',
	'account.disabled': 'account.event_disabled',
	'account.enabled': 'account.event_enabled',
	'account.system_role_changed': 'account.event_role_changed'
};

/** The label of an event; one a newer server adds reads as a change of the account */
export function eventKey(action: string): string {
	return KEYS[action] ?? 'account.event_other';
}
