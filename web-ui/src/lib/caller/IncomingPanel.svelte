<!--
  A call that rings here with no other one up: who, the number, which line
  was called when it is known, and Decline and Answer as 72 px circles. It
  fills the screen of a phone and the page elsewhere, whose content waits
  behind it. Send to voicemail and Reply stay quiet words. Answer takes the
  focus, so Enter answers; Escape declines (the layout's keyboard map).
-->
<script lang="ts">
	import { onMount } from 'svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Avatar from './Avatar.svelte';
	import RoundAction from './RoundAction.svelte';
	import DoorPicture from './DoorPicture.svelte';
	import type { DoorView, RingingView } from './types.ts';

	interface Props {
		call: RingingView;
		/** Answer takes the focus when it shows, so Enter answers */
		autofocus?: boolean;
		/** A door station rings: its camera stands where the picture of a person would */
		door?: DoorView | null;
		onanswer: () => void;
		ondecline: () => void;
		onvoicemail?: () => void;
		onreply?: (anchor: HTMLElement | null) => void;
	}

	let {
		call,
		autofocus = true,
		door = null,
		onanswer,
		ondecline,
		onvoicemail,
		onreply
	}: Props = $props();

	let answer = $state<HTMLButtonElement | null>(null);
	onMount(() => {
		if (autofocus) answer?.focus({ preventScroll: true });
	});
</script>

<section class="np-incoming" aria-label={t('webcaller.incoming.announce', { name: call.name })}>
	<div class="party">
		{#if door?.camera}
			<DoorPicture call={door.call} name={door.name}
				><Avatar name={call.name} number={call.number} size="l" ring pictureOnly /></DoorPicture
			>
		{:else}
			<Avatar name={call.name} number={call.number} size="l" ring pictureOnly />
		{/if}
		<h2 class="name">{call.name}</h2>
		{#if call.detail}<p class="meta">{call.detail}</p>{/if}
		{#if call.line}<p class="line">{call.line}</p>{/if}
	</div>
	{#if onvoicemail || onreply}
		<div class="quiet-actions">
			{#if onvoicemail}
				<button type="button" class="quiet-action" onclick={onvoicemail}>
					{t('caller.incoming.send_voicemail')}
				</button>
			{/if}
			{#if onreply}
				<button
					type="button"
					class="quiet-action"
					aria-haspopup="dialog"
					onclick={(e) => onreply(e.currentTarget)}
				>
					{t('caller.incoming.reply')}
				</button>
			{/if}
		</div>
	{/if}
	<div class="actions">
			<RoundAction
				tone="red"
				glyph="end"
				label={t('webcaller.incoming.decline')}
				keyshortcuts="Escape"
				onclick={ondecline}
			/>
			<RoundAction
				tone="lime"
				glyph="call"
				label={t('webcaller.incoming.answer')}
				keyshortcuts="Enter"
				bind:element={answer}
				onclick={onanswer}
			/>
	</div>
</section>

<style>
	.np-incoming {
		display: flex;
		flex-direction: column;
		width: 100%;
		max-width: 560px;
		min-height: 100%;
		margin-inline: auto;
		padding: var(--np-space-5);
	}
	.party {
		margin: auto 0;
		text-align: center;
	}
	.party > :global(.np-avatar) {
		margin: 0 auto var(--np-space-4);
	}
	.name {
		margin: 0;
		font: 500 var(--np-size-5) / var(--np-line-5) var(--np-font-display);
		letter-spacing: -0.02em;
		overflow-wrap: anywhere;
		unicode-bidi: plaintext;
	}
	.meta,
	.line {
		margin: var(--np-space-2) 0 0;
		color: var(--np-ink-2);
		font-variant-numeric: var(--np-numbers);
	}
	.quiet-actions {
		display: flex;
		flex-wrap: wrap;
		justify-content: center;
		gap: var(--np-space-1);
		margin-top: var(--np-space-4);
	}
	.quiet-action {
		display: inline-flex;
		align-items: center;
		min-height: var(--np-touch);
		padding: 0 var(--np-space-3);
		border: 0;
		border-radius: var(--np-radius-m);
		background: none;
		color: var(--np-ink-2);
		font-size: var(--np-size-2);
		font-weight: 500;
		line-height: var(--np-line-2);
		cursor: pointer;
	}
	.quiet-action:focus-visible {
		color: var(--np-ink);
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	@media (hover: hover) {
		.quiet-action:hover {
			background: var(--np-hover);
			color: var(--np-ink);
		}
	}
	/* Beside a page there is room: the actions stand under the name, not at the bottom edge */
	@media (min-width: 720px) {
		.np-incoming {
			justify-content: center;
		}
		.np-incoming > .party {
			margin: 0;
		}
	}
	.actions {
		display: grid;
		grid-template-columns: 1fr 1fr;
		justify-items: center;
		margin-top: var(--np-space-5);
	}
</style>
