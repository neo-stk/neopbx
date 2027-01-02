<!--
  Hand a conversation with a contact on: to a colleague who takes such
  conversations, or back to where it waits (its ring group, queue or
  extension), where the first agent to answer takes it again. The server
  decides who may take it and says why not here.
-->
<script lang="ts">
	import { conversationTitle } from './logic.ts';
	import { untrack } from 'svelte';
	import {
		listPeople,
		transferConversation,
		type ChatConversation,
		type ChatPersonResult
	} from '#lib/api/chat.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Radio from '#lib/ui/Radio.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import States from '#lib/ui/States.svelte';

	interface Props {
		conversation: ChatConversation;
		me: string;
		onclose: () => void;
		ondone: (c: ChatConversation) => void;
	}

	let { conversation: c, me, onclose, ondone }: Props = $props();

	const BACK = '__destination__';
	let search = $state('');
	let people = $state.raw<ChatPersonResult[]>([]);
	let loading = $state(true);
	let choice = $state('');
	$effect.pre(() => {
		if (!choice && c.destination) choice = BACK;
	});
	let busy = $state(false);
	let error = $state('');

	$effect(() => {
		const q = search.trim();
		// An answer to what was typed before counts no more
		let current = true;
		const id = setTimeout(
			() =>
				void untrack(async () => {
					try {
						const page = await listPeople(q);
						if (current) people = page.items.filter((p) => p.id !== me && p.id !== c.assignee?.id);
					} catch (err) {
						if (current) error = err instanceof Error && err.message ? err.message : t('chat.people_failed');
					} finally {
						if (current) loading = false;
					}
				}),
			250
		);
		return () => {
			current = false;
			clearTimeout(id);
		};
	});

	async function submit() {
		if (!choice || busy) return;
		busy = true;
		error = '';
		try {
			const out =
				choice === BACK && c.destination
					? await transferConversation(c.id, { destination: c.destination })
					: await transferConversation(c.id, { account_id: choice });
			ondone(out);
		} catch (err) {
			error = err instanceof Error && err.message ? err.message : t('chat.transfer_failed');
		} finally {
			busy = false;
		}
	}
</script>

<Dialog open title={t('chat.transfer_title', { title: conversationTitle(c) })} {onclose}>
	<div class="transfer">
		{#if c.destination}
			<Radio
				name="chat-transfer"
				value={BACK}
				bind:group={choice}
				label={t('chat.transfer_back', { name: c.destination_name || c.destination.kind })}
			/>
		{/if}
		<SearchField label={t('chat.search_people')} bind:value={search} small />
		{#if loading && !people.length}
			<States kind="loading" message={t('chat.loading_people')} />
		{:else if !people.length}
			<States kind="empty" message={t('chat.no_people_found')} />
		{:else}
			<fieldset class="people">
				<legend class="sr-only">{t('chat.choose_person')}</legend>
				{#each people as p (p.id)}
					<Radio
						name="chat-transfer"
						value={p.id}
						bind:group={choice}
						label={p.name}
						hint={joinParts([p.extension, p.departments])}
					/>
				{/each}
			</fieldset>
		{/if}
		{#if error}<FormStatus tone="error" message={error} />{/if}
	</div>
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" icon="swap_horiz" {busy} disabled={!choice} onclick={() => void submit()}
			>{t('chat.transfer')}</Button
		>
	{/snippet}
</Dialog>

<style>
	.transfer {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	.people {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		max-height: 18rem;
		overflow-y: auto;
		margin: 0;
		padding: 0;
		border: 0;
	}
</style>
