/**
 * Handing on a meeting's link: the device's own share menu, or the
 * clipboard where there is none (docs/meetings.md, "The meeting page").
 */
import { copyText } from '#lib/ui/clipboard.svelte.ts';

export const canShare = (): boolean =>
	typeof navigator !== 'undefined' && typeof navigator.share === 'function';

/** What came of it: copied says so to the person, shared and dismissed need no word */
export async function shareLink(
	title: string,
	url: string
): Promise<'shared' | 'dismissed' | 'copied' | 'failed'> {
	if (canShare()) {
		try {
			await navigator.share({ title, url });
			return 'shared';
		} catch (err) {
			if (err instanceof DOMException && err.name === 'AbortError') return 'dismissed';
			// The device has a menu but refuses this: copy it
		}
	}
	return (await copyText(url)) ? 'copied' : 'failed';
}
