import { ApiError } from '#lib/api/client.ts';
import { canWrite } from '#lib/state/session.svelte.ts';

export function mailAddressSetting(error: unknown) {
	return error instanceof ApiError && error.code === 'public_url_required' && canWrite('server.config')
		? '/admin/settings/server#public-url'
		: '';
}
