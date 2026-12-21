/**
 * The rules a new password must meet (SecurityPasswordPolicy in
 * openapi.json): the security settings change them, the bootstrap and a
 * password link carry them to where a password is chosen.
 */

import * as v from 'valibot';

export const PasswordPolicy = v.object({
	min_length: v.number(),
	require_mixed_case: v.boolean(),
	require_digit: v.boolean(),
	require_symbol: v.boolean(),
	refuse_common: v.boolean(),
	refuse_username: v.boolean()
});
export type PasswordPolicy = v.InferOutput<typeof PasswordPolicy>;
