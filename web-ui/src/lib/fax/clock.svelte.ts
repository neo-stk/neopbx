/**
 * The second a running fax's bar and its time left are drawn for: one
 * timer for every fax on the page, going only while one of them moves.
 */

import { onDestroy } from 'svelte';
import { steadyNow } from './pace.ts';

let now = $state(steadyNow());
let watchers = 0;
let timer: ReturnType<typeof setInterval> | undefined;

/** The present, new every second while useFaxClock is in use with a moving fax */
export function faxNow(): number {
	return now;
}

/** Keeps the clock going while `moving` says a fax moves; call it as a component starts */
export function useFaxClock(moving: () => boolean): void {
	let on = false;
	function set(want: boolean) {
		if (want === on) return;
		on = want;
		watchers += want ? 1 : -1;
		if (watchers && !timer) {
			now = steadyNow();
			timer = setInterval(() => (now = steadyNow()), 1000);
		} else if (!watchers && timer) {
			clearInterval(timer);
			timer = undefined;
		}
	}
	$effect(() => set(moving()));
	onDestroy(() => set(false));
}
