<!--
  A #<id> in a page's address, and the search in the top bar when it finds
  a setting this address shows already: scrolls to that setting and marks
  it (reveal.ts). A page of settings puts one on itself; `active` is false
  while the page shows no settings.
-->
<script lang="ts">
	import { tick, untrack } from 'svelte';
	import { page } from '$app/state';
	import { clearAllReveals, findTarget, highlight, onControlChange, whenPresent } from './reveal.ts';
	import { REVEAL_EVENT } from './reveal-event.ts';
	import { decodeHash } from './tabs.ts';

	let { active = true }: { active?: boolean } = $props();

	let following: AbortController | null = null;

	async function followHash(hash: string): Promise<void> {
		following?.abort();
		following = null;
		if (!hash || hash === '#') return;
		const ctrl = new AbortController();
		following = ctrl;
		// The forms draw parts of themselves when their data arrives
		const target = await whenPresent(decodeHash(hash), ctrl.signal);
		if (!target || ctrl.signal.aborted) return;
		await tick();
		highlight(target);
	}

	$effect(() => {
		const hash = page.url.hash;
		void page.url.pathname;
		if (!active) return;
		untrack(() => void followHash(hash));
	});

	$effect(() => () => {
		following?.abort();
		clearAllReveals();
	});

	// The search in the top bar found a setting this address shows already
	$effect(() => {
		const again = (e: Event) => {
			const target = (e as CustomEvent<unknown>).detail;
			const el = typeof target === 'string' ? findTarget(target) : null;
			if (el) highlight(el);
		};
		window.addEventListener(REVEAL_EVENT, again);
		return () => window.removeEventListener(REVEAL_EVENT, again);
	});

	// A switch that changes ends the "shown for the search" state of what it controls
	$effect(() => {
		const onChange = (e: Event) => onControlChange(e.target);
		document.addEventListener('change', onChange);
		return () => document.removeEventListener('change', onChange);
	});
</script>
