<!--
  What the dial pad offers before a key is pressed: the last number dialled,
  a number on the clipboard where the browser lets the page read it, else
  the word Paste where it can do something. Each is a row; the first two call, Paste fills the field.
-->
<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import type { HistoryRow } from '#lib/webcaller/history.ts';
	import { canPaste, markHandled, offeredNumber, readNumber } from './clipboard.ts';
	import Glyph from './Glyph.svelte';
	import { ui } from './ui.svelte.ts';

	interface Props {
		redial: HistoryRow | null;
		/** A call goes out from here, or Paste put a number in: the popover closes */
		onused?: () => void;
	}

	let { redial, onused }: Props = $props();

	// The clipboard is looked at when the pad shows and whenever the window comes back to the front
	let clip = $state('');
	let pasteWord = $state(false);
	onMount(() => {
		const look = () => {
			if (document.visibilityState !== 'visible') return;
			void offeredNumber(globalThis.navigator).then((n) => (clip = n));
			void canPaste(globalThis.navigator).then((yes) => (pasteWord = yes));
		};
		look();
		window.addEventListener('focus', look);
		document.addEventListener('visibilitychange', look);
		return () => {
			window.removeEventListener('focus', look);
			document.removeEventListener('visibilitychange', look);
		};
	});
	const offer = $derived(clip && clip !== redial?.callback ? clip : '');

	/** The offer is used or set aside: it does not come back for the same number */
	function settle(n: string) {
		markHandled(n);
		if (clip === n) clip = '';
	}

	// Typing while a number is offered sets the offer aside, as in the phone app
	$effect(() => {
		if (ui.number && clip) untrack(() => settle(clip));
	});

	function call(n: string) {
		settle(n);
		onused?.();
		void ui.dial(n);
	}

	async function pasteNow() {
		const n = await readNumber(globalThis.navigator);
		if (n) {
			settle(n);
			ui.paste(n);
		} else ui.say(t('mobile.dial.paste_not_a_number'));
	}
</script>

{#if !ui.number}
	<div class="offers">
		{#if offer}
			<button type="button" class="match clip" onclick={() => call(offer)}>
				<span class="sr-only">{t('caller.dial.call')}</span><Glyph name="paste" size={18} />
				<span class="m-name">{formatPhone(offer)}</span>
				<span class="m-number">{t('mobile.dial.smart_paste_label')}</span>
			</button>
		{/if}
		{#if redial}
			<button type="button" class="match redial" onclick={() => call(redial.callback)}>
				<span class="sr-only">{t('caller.dial.call')}</span><Glyph name="redial" size={18} />
				<span class="m-name">{redial.name || formatPhone(redial.callback)}</span>
				<span class="m-number">{redial.name ? formatPhone(redial.callback) : ''}</span>
			</button>
		{/if}
		{#if pasteWord && !offer}
			<button type="button" class="match paste" onclick={() => void pasteNow()}
				><Glyph name="paste" size={18} /><span class="m-name">{t('mobile.dial.paste')}</span></button
			>
		{/if}
	</div>
{/if}

<style>
	.match {
		display: grid;
		grid-template-columns: 18px minmax(0, 1fr) auto;
		align-items: center;
		gap: var(--np-space-3);
		width: 100%;
		min-height: var(--np-touch);
		padding: 0 var(--np-space-3);
		border: 0;
		border-radius: var(--np-radius-m);
		background: none;
		color: var(--np-ink);
		font: inherit;
		text-align: start;
		cursor: pointer;
	}
	.match > :global(.np-glyph) {
		color: var(--np-ink-2);
	}
	.m-name {
		overflow: hidden;
		font-size: var(--np-size-3);
		line-height: var(--np-line-3);
		text-overflow: ellipsis;
		white-space: nowrap;
		text-align: var(--np-start);
		unicode-bidi: plaintext;
	}
	.m-number {
		color: var(--np-ink-2);
		font-variant-numeric: var(--np-numbers);
		white-space: nowrap;
	}
	.match:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	/* A short phone has one line for them */
	@media (max-width: 719px) and (max-height: 740px) {
		.offers {
			display: flex;
		}
		.match {
			flex: 1 1 0;
			grid-template-columns: 18px minmax(0, 1fr);
			min-width: 0;
		}
		.paste {
			flex: none;
			width: auto;
		}
		.m-number {
			display: none;
		}
	}
	@media (hover: hover) {
		.match:hover {
			background: var(--np-hover);
		}
	}
</style>
