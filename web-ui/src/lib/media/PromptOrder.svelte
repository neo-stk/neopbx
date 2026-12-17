<!--
  A queue's comfort prompts in the order they play: the chosen ones first,
  each with up and down, then the others to add, as the codec order does
  (#2301). The others show after Add a prompt, or at once while none is
  chosen. An empty list plays none.
-->
<script lang="ts">
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import { moveCodec as move, toggleCodec as toggle } from './media.ts';

	let {
		id,
		describedby,
		value,
		choices,
		onchange
	}: {
		id: string;
		describedby?: string | undefined;
		value: readonly string[];
		choices: readonly { value: string; label: string }[];
		onchange: (next: string[]) => void;
	} = $props();

	const rest = $derived(choices.filter((c) => !value.includes(c.value)));
	let adding = $state(false);
	const name = (key: string) => choices.find((c) => c.value === key)?.label ?? key;
</script>

<div {id} class="prompts" role="group" aria-describedby={describedby}>
	{#if value.length}
		<ol class="list" aria-label={t('queues.prompts_chosen')}>
			{#each value as key, i (key)}
				<li class="row">
					<span class="pos">{formatNumber(i + 1)}</span>
					<Checkbox label={name(key)} checked inline onchange={() => onchange(toggle(value, key, false))} />
					<span class="moves">
						<IconButton
							icon="expand_less"
							label={t('queues.prompt_up', { prompt: name(key) })}
							disabled={i === 0}
							onclick={() => onchange(move(value, key, -1))}
						/>
						<IconButton
							icon="expand_more"
							label={t('queues.prompt_down', { prompt: name(key) })}
							disabled={i === value.length - 1}
							onclick={() => onchange(move(value, key, 1))}
						/>
					</span>
				</li>
			{/each}
		</ol>
	{/if}
	{#if rest.length && value.length && !adding}
		<span><Button flush onclick={() => (adding = true)}>{t('queues.prompt_add')}</Button></span>
	{:else if rest.length}
		<ul class="list more" aria-label={t('queues.prompts_more')}>
			{#each rest as c (c.value)}
				<li class="row">
					<Checkbox
						label={c.label}
						inline
						checked={false}
						onchange={() => onchange(toggle(value, c.value, true))}
					/>
				</li>
			{/each}
		</ul>
	{/if}
</div>

<style>
	.prompts {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		max-width: var(--measure);
	}
	.list {
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.row {
		display: flex;
		gap: var(--space-2);
		align-items: center;
		min-height: var(--control-h);
	}
	.pos {
		min-width: 1.5em;
		color: var(--text-muted);
		font-variant-numeric: tabular-nums;
	}
	.moves {
		display: inline-flex;
		margin-inline-start: auto;
	}
	.more .row {
		padding-inline-start: calc(1.5em + var(--space-2));
	}
</style>
