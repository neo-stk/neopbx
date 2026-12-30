/**
 * The question about a folder target on the server's own disk, where the drive
 * it is meant for may not be mounted (docs/backup.md).
 */

import { t } from '#lib/i18n/i18n.svelte.ts';
import { confirm } from '#lib/ui/dialogs.svelte.ts';
import { ICONS } from '#lib/util/display.ts';

export function askOwnDisk(path: string): Promise<boolean> {
	return confirm({
		title: t('backups.own_disk_title'),
		message: t('backups.own_disk_text', { path }),
		confirmLabel: t('backups.own_disk_confirm'),
		confirmIcon: ICONS.approve
	});
}
