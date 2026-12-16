/**
 * /api/settings/accounts: the sign-in settings (sessions, lockout, the
 * mandatory second factor, passkey sign-in, the network allow list), the
 * console's public address and multi-company mode.
 * Saving needs server.config and a step-up; the values apply within
 * seconds. Shape as in openapi.json (AccountSettings).
 */

import * as v from 'valibot';
import { api, wrapped } from './client.ts';

export const AccountSettings = v.object({
	require_second_factor: v.boolean(),
	multi_company: v.boolean(),
	session_idle_seconds: v.number(),
	session_max_age_seconds: v.number(),
	remember_me_seconds: v.number(),
	sessions_per_account: v.number(),
	login_max_failures: v.number(),
	login_lockout_seconds: v.number(),
	address_max_failures: v.number(),
	console_allow_from: v.array(v.string()),
	/** The address the server sees for this browser: an allow list must hold it */
	your_address: v.string(),
	/** A passkey may sign in without a username or password */
	passkey_sign_in: v.boolean(),
	/** People's pictures come from the sign-in provider and the directory */
	pictures_from_sign_in: v.boolean(),
	/** The console's address as people reach it; '' uses each request's address */
	public_url: v.string(),
	/** API tokens may change single sign-on, the directory and the mail server (decision P148) */
	api_tokens_change_sign_in: v.boolean()
});
export type AccountSettings = v.InferOutput<typeof AccountSettings>;

export type AccountSettingsChange = Partial<Omit<AccountSettings, 'your_address'>>;

export function getAccountSettings(signal?: AbortSignal): Promise<AccountSettings> {
	return api(wrapped(AccountSettings), '/api/settings/accounts', { signal });
}

export function saveAccountSettings(body: AccountSettingsChange): Promise<AccountSettings> {
	return api(wrapped(AccountSettings), '/api/settings/accounts', { method: 'PATCH', body });
}
