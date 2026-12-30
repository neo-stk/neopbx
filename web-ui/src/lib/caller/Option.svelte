<!--
  A choice in a sheet or in the settings: role radio inside a radiogroup
  (the status, a colleague, a device, a speaker), with a check at the end
  when chosen. `start` holds an icon, a mark or initials; `end` a small
  value such as an extension. `unavailable` greys it out and keeps it out
  of reach (aria-disabled), as for a colleague who does not take calls.
  `opening` turns a ring in the check's place while the choice takes effect,
  such as a microphone that opens.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import Glyph from './Glyph.svelte';

	interface Props {
		title: string;
		detail?: string;
		checked: boolean;
		role?: 'radio' | 'checkbox';
		unavailable?: boolean;
		opening?: boolean;
		start?: Snippet;
		sub?: Snippet;
		end?: Snippet;
		onpick: () => void;
	}

	let {
		title,
		detail = '',
		checked,
		role = 'radio',
		unavailable = false,
		opening = false,
		start,
		sub,
		end,
		onpick
	}: Props = $props();
</script>

<button
	type="button"
	class="np-option"
	{role}
	aria-checked={checked}
	aria-disabled={unavailable ? 'true' : undefined}
	aria-busy={opening ? 'true' : undefined}
	onclick={() => !unavailable && onpick()}
>
	{#if start}<span class="icon">{@render start()}</span>{/if}
	<span class="copy">
		<strong>{title}</strong>
		{#if sub}<span>{@render sub()}</span>{:else if detail}<span>{detail}</span>{/if}
	</span>
	{#if end}<span class="end">{@render end()}</span>{/if}
	<span class="radio" aria-hidden="true"
		>{#if checked}<Glyph name="check" />{:else if opening}<span class="ring"></span>{/if}</span
	>
</button>

<style>
	.np-option {
		display: flex;
		align-items: center;
		gap: var(--np-space-3);
		width: 100%;
		min-height: var(--np-row);
		padding: var(--np-space-2) var(--np-space-1);
		border: 0;
		border-bottom: 1px solid var(--np-line);
		background: none;
		color: var(--np-ink);
		font: inherit;
		text-align: start;
		cursor: pointer;
	}
	.icon {
		display: grid;
		flex: none;
		place-items: center;
		width: 32px;
		color: var(--np-ink-2);
	}
	.copy {
		display: grid;
		flex: 1;
		min-width: 0;
	}
	strong {
		overflow: hidden;
		font-size: var(--np-size-3);
		font-weight: 500;
		line-height: var(--np-line-3);
		text-overflow: ellipsis;
		text-align: var(--np-start);
		unicode-bidi: plaintext;
	}
	[aria-checked='true'] strong {
		font-weight: 600;
	}
	.copy span {
		color: var(--np-ink-2);
	}
	.end {
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
	}
	.radio {
		display: grid;
		flex: none;
		place-items: center;
		width: 24px;
		height: 24px;
	}
	/* Only for one that takes its time: most open before it would show */
	.ring {
		width: 16px;
		height: 16px;
		border: 2px solid var(--np-line-strong);
		border-top-color: var(--np-ink);
		border-radius: 50%;
		animation:
			ring-in 0s 0.3s both,
			ring-turn 0.8s linear infinite;
	}
	@keyframes ring-in {
		from {
			visibility: hidden;
		}
	}
	@keyframes ring-turn {
		to {
			transform: rotate(1turn);
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.ring {
			animation: ring-in 0s 0.3s both;
		}
	}
	[aria-disabled='true'] {
		opacity: 0.45;
		cursor: default;
	}
	.np-option:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	@media (hover: hover) {
		.np-option:not([aria-disabled='true']):hover {
			background: var(--np-hover);
		}
	}
</style>
