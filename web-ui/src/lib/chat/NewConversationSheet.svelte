<!--
  Start a conversation: with one person, a group of people (a title and
  its members), or an SMS to a number from one of the SMS numbers the
  person may text from. People come from the people one may chat with.
  It says in the sheet why a start failed.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		listPeople,
		listSMSNumbers,
		startConversation,
		type ChatConversation,
		type ChatPersonResult,
		type ChatSMSNumber,
		type StartInput
	} from '#lib/api/chat.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Radio from '#lib/ui/Radio.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import SegmentedFilter from '#lib/ui/SegmentedFilter.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import States from '#lib/ui/States.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';

	interface Props {
		/** SMS may be offered (the person takes conversations with contacts) */
		sms: boolean;
		onclose: () => void;
		onstarted: (c: ChatConversation) => void;
	}

	let { sms, onclose, onstarted }: Props = $props();

	type Mode = 'direct' | 'group' | 'sms';
	let mode = $state<Mode>('direct');
	let search = $state('');
	let people = $state.raw<ChatPersonResult[]>([]);
	let peopleLoading = $state(true);
	let peopleError = $state('');
	let chosen = $state<string>('');
	let members = $state.raw<string[]>([]);
	let title = $state('');
	let numbers = $state.raw<ChatSMSNumber[]>([]);
	let numberId = $state('');
	let to = $state('');
	let body = $state('');
	let busy = $state(false);
	let error = $state('');

	let gen = 0;
	async function loadPeople(q: string) {
		const mine = ++gen;
		peopleLoading = true;
		try {
			const page = await listPeople(q);
			if (mine !== gen) return;
			people = page.items;
			peopleError = '';
		} catch (err) {
			if (mine === gen)
				peopleError = err instanceof Error && err.message ? err.message : t('chat.people_failed');
		} finally {
			if (mine === gen) peopleLoading = false;
		}
	}

	$effect(() => {
		const q = search.trim();
		const id = setTimeout(() => void untrack(() => loadPeople(q)), 250);
		return () => clearTimeout(id);
	});

	$effect(() => {
		if (mode !== 'sms' || numbers.length) return;
		void untrack(async () => {
			try {
				numbers = (await listSMSNumbers()).items.filter((n) => n.enabled);
				if (numbers[0]) numberId = numbers[0].id;
			} catch (err) {
				error = err instanceof Error && err.message ? err.message : t('chat.numbers_failed');
			}
		});
	});

	const modes = $derived([
		{ value: 'direct' as Mode, label: t('chat.new_direct') },
		{ value: 'group' as Mode, label: t('chat.new_group') },
		...(sms ? [{ value: 'sms' as Mode, label: t('chat.new_sms') }] : [])
	]);
	const ready = $derived(
		mode === 'direct'
			? chosen !== ''
			: mode === 'group'
				? title.trim() !== '' && members.length > 0
				: numberId !== '' && to.trim() !== ''
	);

	async function start(e: SubmitEvent) {
		e.preventDefault();
		if (!ready || busy) return;
		busy = true;
		error = '';
		try {
			let input: StartInput;
			if (mode === 'direct') input = { kind: 'direct', account_id: chosen };
			else if (mode === 'group') input = { kind: 'group', title: title.trim(), account_ids: members };
			else
				input = {
					kind: 'external',
					channel: 'sms',
					number_id: numberId,
					to: to.trim(),
					body: body.trim() || undefined
				};
			onstarted(await startConversation(input));
		} catch (err) {
			error = err instanceof Error && err.message ? err.message : t('chat.start_failed');
		} finally {
			busy = false;
		}
	}

	function toggle(id: string, on: boolean) {
		members = on ? [...members, id] : members.filter((x) => x !== id);
	}
</script>

<Sheet
	title={t('chat.new_title')}
	status={error}
	statusTone={error ? 'error' : 'neutral'}
	beforeclose={() => !busy}
	{onclose}
>
	<form id="chat-new" class="new" onsubmit={start} novalidate>
		<SegmentedFilter label={t('chat.new_kind')} options={modes} bind:value={mode} />
		{#if mode === 'group'}
			<Field label={t('chat.group_title')} required>
				{#snippet children(f)}<Input {...f} maxlength={80} bind:value={title} data-autofocus />{/snippet}
			</Field>
		{/if}
		{#if mode === 'sms'}
			{#if numbers.length}
				<Field label={t('chat.sms_from')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							options={numbers.map((n) => ({
								value: n.id,
								label: n.did_name ? `${n.number} ${n.did_name}` : n.number
							}))}
							bind:value={numberId}
						/>{/snippet}
				</Field>
				<Field label={t('chat.sms_to')} hint={t('chat.sms_to_hint')} width="medium" required>
					{#snippet children(f)}<Input
							{...f}
							type="tel"
							inputmode="tel"
							autocomplete="off"
							bind:value={to}
						/>{/snippet}
				</Field>
				<Field label={t('chat.sms_first_message')}>
					{#snippet children(f)}<Textarea {...f} rows={4} maxlength={1530} bind:value={body} />{/snippet}
				</Field>
			{:else if !error}
				<States kind="empty" message={t('chat.no_sms_numbers')} />
			{/if}
		{:else}
			<SearchField label={t('chat.search_people')} bind:value={search} small />
			{#if peopleLoading && !people.length}
				<States kind="loading" message={t('chat.loading_people')} />
			{:else if peopleError}
				<States kind="error" message={peopleError} onretry={() => void loadPeople(search.trim())} />
			{:else if !people.length}
				<States kind="empty" message={search ? t('chat.no_people_found') : t('chat.no_people')} />
			{:else}
				<fieldset class="people">
					<legend class="sr-only"
						>{mode === 'direct' ? t('chat.choose_person') : t('chat.choose_members')}</legend
					>
					{#each people as p (p.id)}
						{#if mode === 'direct'}
							<Radio
								name="chat-person"
								label={p.name}
								value={p.id}
								bind:group={chosen}
								hint={joinParts([p.extension, p.departments])}
							/>
						{:else}
							<Checkbox
								label={p.name}
								hint={joinParts([p.extension, p.departments])}
								checked={members.includes(p.id)}
								onchange={(e) => toggle(p.id, e.currentTarget.checked)}
							/>
						{/if}
					{/each}
				</fieldset>
			{/if}
		{/if}
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form="chat-new" {busy} disabled={!ready}>{t('chat.start')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.new {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.people {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		margin: 0;
		padding: 0;
		border: 0;
	}
</style>
