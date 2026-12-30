<!--
  What the dial pad offers before a key is pressed: the last number dialled,
  a number on the clipboard where the browser lets the page read it, else
  the word Paste where it can do something. Each is a row; the first two call,
  Paste fills the field. A text with several numbers gives a row for each, and
  the one picked goes into the field.
-->
<script lang="ts">
	import { onMount, tick, untrack } from 'svelte';
	import { formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import type { HistoryRow } from '#lib/webcaller/history.ts';
	import { canPaste, markHandled, offeredNumbers, readNumbers } from './clipboard.ts';
	import Glyph from './Glyph.svelte';
	import type { Pasted } from './smartpaste.ts';
	import { ui } from './ui.svelte.ts';

	interface Props {
		redial: HistoryRow | null;
		/** A call goes out from here, or Paste put a number in: the popover closes */
		onused?: () => void;
	}

	let { redial, onused }: Props = $props();

	// The clipboard is looked at when the pad shows and whenever the window comes back to the front
	let clips = $state.raw<Pasted[]>([]);
	let pasteWord = $state(false);
	onMount(() => {
		const look = () => {
			if (document.visibilityState !== 'visible') return;
			void offeredNumbers(globalThis.navigator).then((found) => (clips = found));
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
	/** Several numbers to pick from: just pasted, or offered by itself */
	const choice = $derived(ui.choice.length ? ui.choice : clips.length > 1 ? clips : []);
	const clip = $derived(clips.length === 1 ? (clips[0]?.number ?? '') : '');
	const offer = $derived(clip && clip !== redial?.callback ? clip : '');
	let box = $state<HTMLElement | null>(null);

	/** The offer is used or set aside: it does not come back for the same numbers */
	function settle(numbers: readonly Pasted[]) {
		markHandled(...numbers.map((n) => n.number));
		clips = [];
	}

	// Typing while a number is offered sets the offer aside, as in the phone app
	$effect(() => {
		if (ui.number && clips.length) untrack(() => settle(clips));
	});

	function call(n: string) {
		settle([{ number: n, fax: false }]);
		onused?.();
		void ui.dial(n);
	}

	async function pasteNow() {
		const found = await readNumbers(globalThis.navigator);
		if (found.length) {
			settle(found);
			ui.pasteNumbers(found);
			await tick();
			// Paste is gone: the keyboard goes on with the first number
			box?.querySelector('button')?.focus();
		} else ui.say(t('mobile.dial.paste_not_a_number'));
	}
</script>

{#if !ui.number}
	<div class={['offers', choice.length && 'several']} bind:this={box}>
		{#each choice as n (n.number)}
			<button type="button" class="match" onclick={() => ui.paste(n.number)}>
				<Glyph name={n.fax ? 'fax' : 'paste'} size={18} />
				<span class="m-name">{formatPhone(n.number)}</span>
				<span class="m-number">{n.fax ? t('caller.tabs.fax') : ''}</span>
			</button>
		{/each}
		{#if offer}
			<button type="button" class="match clip" onclick={() => call(offer)}>
				<span class="sr-only">{t('caller.dial.call')}</span><Glyph name="paste" size={18} />
				<span class="m-name">{formatPhone(offer)}</span>
				<span class="m-number">{t('mobile.dial.smart_paste_label')}</span>
			</button>
		{/if}
		{#if redial && !choice.length}
			<button type="button" class="match redial" onclick={() => call(redial.callback)}>
				<span class="sr-only">{t('caller.dial.call')}</span><Glyph name="redial" size={18} />
				<span class="m-name">{redial.name || formatPhone(redial.callback)}</span>
				<span class="m-number">{redial.name ? formatPhone(redial.callback) : ''}</span>
			</button>
		{/if}
		{#if pasteWord && !offer && !choice.length}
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
		.offers:not(.several) {
			display: flex;
		}
		.offers:not(.several) .match {
			flex: 1 1 0;
			grid-template-columns: 18px minmax(0, 1fr);
			min-width: 0;
		}
		.paste {
			flex: none;
			width: auto;
		}
		.offers:not(.several) .m-number {
			display: none;
		}
	}
	@media (hover: hover) {
		.match:hover {
			background: var(--np-hover);
		}
	}
</style>
