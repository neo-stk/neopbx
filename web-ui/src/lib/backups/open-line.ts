/** The question before backups go to an FTP server without encryption. */

import { t } from '#lib/i18n/i18n.svelte.ts';
import { confirm } from '#lib/ui/dialogs.svelte.ts';

export function askOpenLine(): Promise<boolean> {
	return confirm({
		title: t('backups.tls_none_title'),
		message: t('backups.tls_none_hint'),
		confirmLabel: t('backups.target_save')
	});
}
