/**
 * The choices for transcripts of a queue, an extension or a voicemail box:
 * as on the server, on or off (#602, #2843).
 */

import type { RecordingTranscripts } from '#lib/api/speech.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import { canWrite } from '#lib/state/session.svelte.ts';

/**
 * What the person may pick. On needs server.config, as the server's own
 * switch does; whoever lacks it keeps an on that is there and can turn it
 * off. With `ownOnly`, the owner of a box keeps the value it has or turns
 * it off.
 */
export function transcriptOptions(
	saved: RecordingTranscripts | null,
	ownOnly = false
): { value: RecordingTranscripts; label: string }[] {
	const server = !ownOnly || saved === 'server';
	const on = saved === 'on' || (!ownOnly && canWrite('server.config'));
	return [
		...(server ? [{ value: 'server' as const, label: t('speech.transcripts_server') }] : []),
		...(on ? [{ value: 'on' as const, label: t('common.on') }] : []),
		{ value: 'off' as const, label: t('common.off') }
	];
}
