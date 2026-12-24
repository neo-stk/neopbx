<!--
  How far a running fax is, as a thin line: it moves on its own between
  the server's messages (pace.ts), never goes back within a page and never
  ends a page before the server says it is over. Screen readers hear the
  words beside it instead.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { faxNow, useFaxClock } from './clock.svelte.ts';
	import { faxShare, type Pace } from './pace.ts';

	interface Props {
		/** Where the page stands; null while none goes over (a fax that dials or negotiates) */
		pace: Pace | null;
		/** All pages; 0 for a fax coming in: the line is the page going over */
		pages?: number;
		/** What it shows without a pace, 0 to 1 */
		share?: number;
	}

	let { pace, pages = 0, share = 0 }: Props = $props();

	useFaxClock(() => !!pace && pace.page > pace.pagesDone);

	const raw = $derived(pace ? faxShare(pace, pages, Math.max(faxNow(), pace.at)) : share);
	// A fax coming in starts the line again with each page; a sent one has one line for all
	const line = $derived(pace && !pages ? pace.page : 0);
	let most = { line: 0, share: 0 };
	const shown = $derived.by(() => {
		const [l, s] = [line, raw];
		return untrack(
			() => (most = l === most.line ? { line: l, share: Math.max(most.share, s) } : { line: l, share: s })
		).share;
	});
</script>

<span class="np-fax-meter" aria-hidden="true"
	>{#key line}<span style:inline-size={`${Math.round(shown * 1000) / 10}%`}></span>{/key}</span
>

<style>
	.np-fax-meter {
		display: block;
		block-size: 2px;
		background: var(--np-line, var(--border));
	}
	.np-fax-meter > span {
		display: block;
		block-size: 100%;
		background: var(--np-ink, var(--text));
		/* As long as the clock's step: the line moves evenly */
		transition: inline-size 1s linear;
	}
	@media (prefers-reduced-motion: reduce) {
		.np-fax-meter > span {
			transition: none;
		}
	}
</style>
