<!--
  An action on a call that is up (listen, whisper, join, pick up, transfer,
  park, end): a round key of 48 px with its word under it, so it is easy to
  hit on a busy board and on a phone. Pick up is lime, End is red, the rest
  sit on the neutral fill. A mode (listen, whisper, join) passes `pressed`:
  its on-state fills the key with ink. `icon` is a Material Symbols name;
  Park passes `park` instead: its P is drawn, as the font subset has none.
  With `menu` (MenuItems) the key opens that menu instead of acting.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import Menu from '#lib/ui/Menu.svelte';

	interface Props {
		label: string;
		icon?: string;
		/** Draws the parking P instead of an icon */
		park?: boolean;
		tone?: 'lime' | 'red';
		pressed?: boolean;
		disabled?: boolean;
		onclick?: () => void;
		menu?: Snippet;
	}

	let { label, icon = '', park = false, tone, pressed, disabled = false, onclick, menu }: Props = $props();

	const uid = $props.id();
	let key = $state<HTMLButtonElement | null>(null);
	let open = $state(false);
	const popup = $derived(
		menu
			? ({
					'aria-haspopup': 'menu',
					'aria-expanded': open,
					'aria-controls': open ? `${uid}-menu` : undefined
				} as const)
			: {}
	);
</script>

<button
	bind:this={key}
	id={`${uid}-key`}
	type="button"
	class={['call-key', tone]}
	aria-pressed={pressed === undefined ? undefined : pressed}
	{disabled}
	onclick={menu ? () => (open = !open) : onclick}
	{...popup}
>
	<span class="face" aria-hidden="true">
		{#if park}
			<svg viewBox="0 0 24 24" width="22" height="22"
				><path
					fill="currentColor"
					d="M13 3H6v18h4v-6h3c3.31 0 6-2.69 6-6s-2.69-6-6-6Zm.2 8H10V7h3.2c1.1 0 2 .9 2 2s-.9 2-2 2Z"
				/></svg
			>
		{:else}
			<Icon name={icon} />
		{/if}
	</span>
	<span class="word">{label}</span>
</button>
{#if menu}
	<Menu
		bind:open
		anchor={key}
		id={`${uid}-menu`}
		labelledby={`${uid}-key`}
		onclose={(back) => {
			if (back) key?.focus();
		}}
	>
		{@render menu()}
	</Menu>
{/if}

<style>
	.call-key {
		display: inline-flex;
		flex-direction: column;
		align-items: center;
		gap: 4px;
		min-width: 56px;
		padding: 0;
		border: 0;
		background: none;
		color: var(--np-ink);
		font: inherit;
		cursor: pointer;
		-webkit-tap-highlight-color: transparent;
	}
	.call-key:focus-visible {
		outline: none;
	}
	.call-key:focus-visible .face {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	.call-key:disabled {
		cursor: not-allowed;
		opacity: 0.45;
	}
	.face {
		display: grid;
		place-items: center;
		width: 48px;
		height: 48px;
		border-radius: 50%;
		background: var(--np-fill);
		color: var(--np-ink);
		transition:
			background-color var(--np-motion-fill) var(--np-ease-out),
			color var(--np-motion-fill),
			transform var(--np-motion-press) var(--np-ease-out);
	}
	.face :global(.material-icons) {
		font-size: 22px;
	}
	.call-key:active:not(:disabled) .face {
		transform: scale(var(--np-press-scale));
	}
	.call-key[aria-pressed='true'] .face {
		background: var(--np-ink);
		color: var(--np-inverse);
	}
	.lime .face {
		background: var(--np-lime-btn);
		color: var(--np-on-lime-btn);
	}
	.red .face {
		background: var(--np-red);
		color: var(--np-on-red);
	}
	@media (hover: hover) {
		.call-key:hover:not(:disabled):not([aria-pressed='true']) .face {
			background: var(--np-pressed);
		}
		.lime:hover:not(:disabled) .face {
			background: var(--np-lime-btn-hover);
		}
		.red:hover:not(:disabled) .face {
			background: var(--np-red-hover);
		}
	}
	.word {
		max-width: 80px;
		color: var(--np-ink-2);
		font-size: 12px;
		font-weight: 500;
		line-height: 16px;
		text-align: center;
		hyphens: auto;
	}
	.call-key[aria-pressed='true'] .word {
		color: var(--np-ink);
	}
	/* Six keys stay on one line of a phone */
	@media (max-width: 479px) {
		.call-key {
			min-width: 52px;
		}
		.word {
			max-width: 60px;
		}
	}
	/* Fills vanish in Windows contrast themes: the key keeps a ring */
	@media (forced-colors: active) {
		.face {
			border: 1px solid ButtonText;
		}
		.call-key[aria-pressed='true'] .face {
			background: Highlight;
			color: HighlightText;
		}
	}
</style>
