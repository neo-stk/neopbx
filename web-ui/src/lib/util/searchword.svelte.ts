/**
 * The search field of a list whose word stands in the address. What is typed
 * goes there a moment after the last key. The field follows the address only
 * when the word there changes by another way, such as Back: a word this field
 * sent itself never comes back over what was typed since.
 */
import { untrack } from 'svelte';
import { beforeNavigate } from '$app/navigation';
import { page } from '$app/state';

const AFTER_MS = 250;

/** `address` reads the word in the address, `send` puts another one there. Call it while the page is set up. */
export function searchWord(address: () => string, send: (word: string) => void): { text: string } {
	let text = $state(untrack(address));
	let timer: ReturnType<typeof setTimeout> | undefined;
	/** The words sent whose navigation has not ended, oldest first */
	let sent: string[] = [];
	const inAddress = $derived(address());

	$effect(() => {
		const word = inAddress;
		const mine = sent.indexOf(word);
		sent = mine < 0 ? [] : sent.slice(mine + 1);
		if (mine < 0) untrack(() => word !== text.trim() && (text = word));
	});
	$effect(() => {
		const word = text.trim();
		if (word === inAddress) return;
		timer = setTimeout(() => {
			sent.push(word);
			send(word);
		}, AFTER_MS);
		return () => clearTimeout(timer);
	});
	// A row opened right after typing: the search must not take the person back to the list
	beforeNavigate((nav) => {
		if (nav.to?.url.pathname !== page.url.pathname) clearTimeout(timer);
	});

	return {
		get text() {
			return text;
		},
		set text(v) {
			text = v;
		}
	};
}
