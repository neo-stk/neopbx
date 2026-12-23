<!--
  "What should happen?": the steps a flow can take, in plain words and
  grouped by what they are for, with a search; then going on at a step
  that is already in the flow, and pasting copied steps. Picking one
  closes the dialog and hands the choice back.
-->
<script lang="ts">
	import type { Catalogue } from '#lib/api/callflows.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import Select from '#lib/ui/Select.svelte';
	import { ADD_KEY, textOf, TYPE_ABOUT_KEY } from '../labels.ts';
	import { typeReason, type Restricted } from '../restricted.ts';
	import type { Choice } from '../story.ts';

	interface Props {
		catalogue: Catalogue | null;
		/** Steps already in the flow that the way may go on at */
		targets: readonly { value: string; label: string }[];
		canPaste: boolean;
		restricted?: Restricted;
		onpick: (c: Choice) => void;
		onclose: () => void;
	}

	let { catalogue, targets, canPaste, restricted = {}, onpick, onclose }: Props = $props();

	const GROUPS: readonly { key: string; types: readonly string[] }[] = [
		{
			key: 'callflows.story.group.say',
			types: ['play', 'menu', 'input', 'speech_input', 'record', 'set_language']
		},
		{
			key: 'callflows.story.group.send',
			types: ['transfer', 'disconnect', 'make_call', 'sub_flow', 'go_back']
		},
		{
			key: 'callflows.story.group.decide',
			types: ['office_hours', 'queue_status', 'date_time', 'condition', 'loop']
		},
		{
			key: 'callflows.story.group.systems',
			types: ['http_request', 'lookup', 'email', 'send_sms', 'chat_post', 'webhook_event']
		},
		{
			key: 'callflows.story.group.keep',
			types: ['tag_call', 'show_caller_as', 'record_call', 'agent_login', 'set', 'extension_status', 'log']
		}
	];

	let query = $state('');
	let jumpTarget = $state('');

	const has = (type: string) => !!catalogue?.components.some((c) => c.type === type);
	const matches = (type: string) => {
		const q = query.trim().toLocaleLowerCase();
		if (!q) return true;
		return `${textOf(ADD_KEY, type)} ${textOf(TYPE_ABOUT_KEY, type, '')}`.toLocaleLowerCase().includes(q);
	};
	const groups = $derived(
		GROUPS.map((g) => ({ ...g, types: g.types.filter((x) => has(x) && matches(x)) })).filter(
			(g) => g.types.length
		)
	);
</script>

<Dialog title={t('callflows.story.choose_title')} size="large" {onclose}>
	<SearchField
		label={t('callflows.story.choose_search')}
		value={query}
		data-autofocus
		oninput={(e) => (query = e.currentTarget.value)}
	/>
	{#each groups as g (g.key)}
		<h3 class="add-group">{t(g.key)}</h3>
		<ul class="add-list">
			{#each g.types as type (type)}
				{@const reason = typeReason(restricted, type)}
				<li>
					<button
						type="button"
						class="add-choice"
						disabled={!!reason}
						onclick={() => onpick({ kind: 'step', type })}
					>
						<span class="add-name">{textOf(ADD_KEY, type)}</span>
						<span class="add-about">{reason || textOf(TYPE_ABOUT_KEY, type, '')}</span>
					</button>
				</li>
			{/each}
		</ul>
	{/each}
	{#if !groups.length}<p class="add-none">{t('callflows.story.search_none')}</p>{/if}
	{#if targets.length}
		<h3 class="add-group">{t('callflows.story.go_on_at')}</h3>
		<div class="add-jump">
			<Select
				aria-label={t('callflows.story.go_on_at')}
				options={[{ value: '', label: t('callflows.pick') }, ...targets]}
				value={jumpTarget}
				onchange={(e) => (jumpTarget = e.currentTarget.value)}
			/>
			<Button disabled={!jumpTarget} onclick={() => onpick({ kind: 'jump', to: jumpTarget })}
				>{t('callflows.story.go_on')}</Button
			>
		</div>
	{/if}
	{#if canPaste}
		<p class="add-paste">
			<Button variant="link" onclick={() => onpick({ kind: 'paste' })}>{t('callflows.story.paste')}</Button>
		</p>
	{/if}
</Dialog>

<style>
	.add-group {
		margin: var(--space-4) 0 var(--space-1);
		font-size: var(--text-sm);
		color: var(--np-ink-2);
		font-weight: 600;
	}
	.add-list {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.add-list li + li {
		border-block-start: 1px solid var(--np-line);
	}
	.add-choice {
		display: grid;
		gap: 2px;
		inline-size: 100%;
		min-block-size: 2.75rem;
		padding: var(--space-2) var(--space-1);
		border: 0;
		background: none;
		color: var(--np-ink);
		text-align: start;
		font: inherit;
		cursor: pointer;
	}
	.add-choice:disabled {
		cursor: not-allowed;
		color: var(--np-ink-2);
	}
	.add-choice:enabled:hover {
		background: var(--np-hover);
	}
	.add-choice:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	.add-name {
		font-weight: 600;
	}
	.add-about {
		color: var(--np-ink-2);
		font-size: var(--text-sm);
	}
	.add-none {
		color: var(--np-ink-2);
	}
	.add-jump {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		align-items: center;
	}
	.add-paste {
		margin: var(--space-4) 0 0;
	}
</style>
