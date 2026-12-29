<!--
  The number being typed on the dial pad, large in Funnel Display. A number
  is grouped as people read it (formatPhone); a name stays as typed. Each
  character fades and slides in (80 ms), and the text steps down from
  44 px to 32 and 24 so it never wraps or runs out of its line. With
  nothing typed it says `placeholder` in the text face.
-->
<script lang="ts">
	import { formatPhone } from '#lib/i18n/format.ts';
	import { fitText } from './fit.ts';

	interface Props {
		value: string;
		placeholder: string;
		/** The name screen readers hear when nothing is typed */
		emptyLabel: string;
		/** The id the dial pad's controls point at */
		id?: string;
		/** The desktop's column: the empty line in the text size */
		column?: boolean;
	}

	let { value, placeholder, emptyLabel, id, column = false }: Props = $props();

	const shown = $derived(/[a-zäöüß]/i.test(value) ? value : formatPhone(value));
	const chars = $derived([...shown].map((c, i) => ({ c, i })));
</script>

<output {id} class={['np-typed', column && 'column']} aria-live="polite" aria-label={shown || emptyLabel}>
	{#if shown}
		<span class="line" use:fitText={shown}>
			{#each chars as ch (ch.i + ch.c)}
				{#if ch.c === ' '}<span class="gap"></span>{:else}<span class="d">{ch.c}</span>{/if}
			{/each}
		</span>
	{:else}
		<span class="line empty">{placeholder}</span>
	{/if}
</output>

<style>
	.np-typed {
		display: flex;
		flex: none;
		align-items: center;
		height: 56px;
		min-width: 0;
	}
	.line {
		width: 100%;
		overflow: hidden;
		font-family: var(--np-font-display);
		font-size: var(--np-size-6);
		font-weight: 500;
		font-variant-numeric: var(--np-numbers);
		line-height: var(--np-line-6);
		letter-spacing: -0.02em;
		text-align: center;
		white-space: nowrap;
		unicode-bidi: plaintext;
	}
	.line:global([data-size='5']) {
		font-size: var(--np-size-5);
	}
	.line:global([data-size='4']) {
		font-size: var(--np-size-4);
	}
	.line.empty {
		color: var(--np-ink-2);
		font-family: var(--np-font-text);
		font-size: var(--np-size-4);
		font-weight: 400;
		letter-spacing: 0;
	}
	.column .line.empty {
		font-size: var(--np-size-3);
	}
	@media (max-width: 359px) {
		.line.empty {
			font-size: var(--np-size-3);
		}
	}
	.d {
		display: inline-block;
		animation: digit-in var(--np-motion-digit) var(--np-ease-out) both;
	}
	.gap {
		display: inline-block;
		width: 0.26em;
	}
	@keyframes digit-in {
		from {
			opacity: 0;
			transform: translateY(0.18em);
		}
	}
</style>
