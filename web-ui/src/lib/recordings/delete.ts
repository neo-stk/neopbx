/**
 * Deleting one recording, asked first. When its copy in the archive cannot
 * be removed, the server keeps the recording and tries again every hour. To
 * who may leave the copy there it says which file stays where; they are
 * asked a second time.
 */

import * as v from 'valibot';
import { ApiError } from '#lib/api/client.ts';
import { CopyStays, deleteRecording, type CopyLeft } from '#lib/api/recordings.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import { confirm } from '#lib/ui/dialogs.svelte.ts';
import { toast } from '#lib/ui/toasts.svelte.ts';
import { ICONS } from '#lib/util/display.ts';

/** deleted: it is gone. kept: it stays for now, and its row says so. cancelled: nothing happened. */
export type Deletion = 'deleted' | 'kept' | 'cancelled';

export async function askAndDelete(id: string, busy: (on: boolean) => void = () => {}): Promise<Deletion> {
	const ok = await confirm({
		title: t('recordings.delete_title'),
		message: t('recordings.delete_confirm'),
		confirmLabel: t('recordings.delete'),
		confirmIcon: ICONS.delete,
		danger: true
	});
	if (!ok) return 'cancelled';
	const send = async (leave = ''): Promise<CopyLeft | null> => {
		busy(true);
		try {
			return await deleteRecording(id, leave);
		} finally {
			busy(false);
		}
	};
	let copy: string;
	try {
		await send();
		toast.success(t('recordings.deleted_done'));
		return 'deleted';
	} catch (err) {
		if (!(err instanceof ApiError) || err.code !== 'recording_archive_copy_stays') throw err;
		copy = v.parse(v.object({ data: CopyStays }), err.data).data.leave_copy;
		const leave = await confirm({
			title: t('recordings.leave_copy_title'),
			message: `${err.message} ${t('recordings.leave_copy_confirm')}`,
			confirmLabel: t('recordings.leave_copy'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!leave) return 'kept';
	}
	const left = await send(copy);
	toast.success(
		left
			? t('recordings.deleted_copy_left', {
					file: `${left.place.replace(/\/$/, '')}/${left.file}`,
					target: left.target
				})
			: t('recordings.deleted_done')
	);
	return 'deleted';
}
