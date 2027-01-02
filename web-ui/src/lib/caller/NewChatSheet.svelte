<!--
  Start a new conversation inside the caller's Quiet design: direct chat
  with a colleague, a group chat, or an SMS (when the person has chat.view
  and at least one enabled SMS number).
-->
<script lang="ts">
	import {
		listPeople,
		listSMSNumbers,
		startConversation,
		type ChatConversation,
		type ChatPersonResult,
		type ChatSMSNumber
	} from '#lib/api/chat.ts';
	import { formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import Avatar from './Avatar.svelte';
	import Btn from './Btn.svelte';
	import Chips from './Chips.svelte';
	import Option from './Option.svelte';
	import Rows from './Rows.svelte';
	import SearchField from './SearchField.svelte';
	import Sheet from './Sheet.svelte';
	import { viewport } from './viewport.svelte.ts';

	interface Props {
		open: boolean;
		anchor?: HTMLElement | null;
		onclose: () => void;
		onstarted: (c: ChatConversation) => void;
	}

	let { open, anchor = null, onclose, onstarted }: Props = $props();

	type Kind = 'direct' | 'group' | 'sms';
	let kind = $state<Kind>('direct');
	let search = $state('');
	let people = $state.raw<ChatPersonResult[]>([]);
	let loadingPeople = $state(false);
	let peopleError = $state(false);
	let pickedId = $state<string | null>(null);
	let groupTitle = $state('');
	let groupIds = $state.raw<string[]>([]);
	let smsNumbers = $state.raw<ChatSMSNumber[]>([]);
	let smsNumberId = $state('');
	let smsTo = $state('');
	let smsBody = $state('');
	let busy = $state(false);
	let error = $state('');
	let gen = 0;

	const allowSms = $derived(can('chat.view') && smsNumbers.length > 0);
	const kindChoices = $derived<{ value: Kind; label: string }[]>([
		{ value: 'direct', label: t('chat.new_direct') },
		{ value: 'group', label: t('chat.new_group') },
		...(allowSms ? [{ value: 'sms' as const, label: t('chat.new_sms') }] : [])
	]);

	$effect(() => {
		if (!open) return;
		kind = 'direct';
		search = '';
		pickedId = null;
		groupTitle = '';
		groupIds = [];
		smsTo = '';
		smsBody = '';
		error = '';
		peopleError = false;
		busy = false;
		if (can('chat.view')) {
			void listSMSNumbers()
				.then((list) => {
					const enabled = list.filter((n) => n.enabled);
					smsNumbers = enabled;
					if (!smsNumberId && enabled[0]) smsNumberId = enabled[0].id;
				})
				.catch(() => undefined);
		}
	});

	$effect(() => {
		if (!open || kind === 'sms') return;
		const q = search.trim();
		const my = ++gen;
		loadingPeople = true;
		peopleError = false;
		const timer = setTimeout(
			() => {
				void listPeople(q)
					.then((p) => {
						if (my !== gen) return;
						people = p.items;
						loadingPeople = false;
					})
					.catch(() => {
						if (my !== gen) return;
						people = [];
						peopleError = true;
						loadingPeople = false;
					});
			},
			q ? 200 : 0
		);
		return () => clearTimeout(timer);
	});

	const canSubmit = $derived.by(() => {
		if (busy) return false;
		if (kind === 'direct') return Boolean(pickedId);
		if (kind === 'group') return groupTitle.trim() !== '';
		return Boolean(smsNumberId && smsTo.trim());
	});

	function toggleMember(id: string) {
		groupIds = groupIds.includes(id) ? groupIds.filter((x) => x !== id) : [...groupIds, id];
	}

	async function submit() {
		if (!canSubmit) return;
		busy = true;
		error = '';
		try {
			const c =
				kind === 'direct'
					? await startConversation({ kind: 'direct', account_id: pickedId ?? '' })
					: kind === 'group'
						? await startConversation({ kind: 'group', title: groupTitle.trim(), account_ids: groupIds })
						: await startConversation({
								kind: 'external',
								channel: 'sms',
								number_id: smsNumberId,
								to: smsTo.trim(),
								body: smsBody.trim() || undefined
							});
			onstarted(c);
		} catch (err) {
			error = err instanceof Error && err.message ? err.message : t('chat.start_failed');
		} finally {
			busy = false;
		}
	}
</script>

{#snippet foot()}
	<Btn onclick={onclose}>{t('actions.cancel')}</Btn>
	<Btn variant="primary" disabled={!canSubmit} onclick={() => void submit()}>{t('chat.start')}</Btn>
{/snippet}

<Sheet {open} title={t('chat.new_title')} kind="new-chat" mode={viewport.sheetMode} {anchor} {onclose} {foot}>
	<div class="body">
		<Chips label={t('chat.new_kind')} options={kindChoices} value={kind} onchange={(v) => (kind = v)} />

		{#if kind === 'group'}
			<label class="field">
				<span>{t('chat.group_title')}</span>
				<input type="text" bind:value={groupTitle} maxlength="80" autocomplete="off" />
			</label>
		{/if}

		{#if kind === 'direct' || kind === 'group'}
			<SearchField
				bind:value={search}
				label={t('chat.search_people')}
				placeholder={t('chat.search_people')}
			/>
			{#if loadingPeople}
				<p class="quiet">{t('chat.loading_people')}</p>
			{:else if peopleError}
				<p class="err" role="alert">{t('chat.people_failed')}</p>
			{:else if people.length === 0}
				<p class="quiet">{search.trim() ? t('chat.no_people_found') : t('chat.no_people')}</p>
			{:else}
				<Rows
					role={kind === 'direct' ? 'radiogroup' : 'group'}
					name={kind === 'direct' ? t('chat.choose_person') : t('chat.choose_members')}
				>
					{#each people as p (p.id)}
						<Option
							title={p.name}
							detail={p.extension ? t('caller.dial.extension', { number: p.extension }) : p.username}
							role={kind === 'direct' ? 'radio' : 'checkbox'}
							checked={kind === 'direct' ? pickedId === p.id : groupIds.includes(p.id)}
							onpick={() => (kind === 'direct' ? (pickedId = p.id) : toggleMember(p.id))}
						>
							{#snippet start()}<Avatar name={p.name} id={p.id} />{/snippet}
						</Option>
					{/each}
				</Rows>
			{/if}
		{:else}
			<label class="field">
				<span>{t('chat.sms_from')}</span>
				<select bind:value={smsNumberId}>
					{#each smsNumbers as n (n.id)}
						<option value={n.id}>{formatPhone(n.number)}</option>
					{/each}
				</select>
			</label>
			<label class="field">
				<span>{t('chat.sms_to')}</span>
				<input type="tel" bind:value={smsTo} placeholder={t('chat.sms_to_hint')} autocomplete="off" />
			</label>
			<label class="field">
				<span>{t('chat.sms_first_message')}</span>
				<textarea bind:value={smsBody} rows="3" maxlength="1600"></textarea>
			</label>
		{/if}

		{#if error}<p class="err" role="alert">{error}</p>{/if}
	</div>
</Sheet>

<style>
	.body {
		display: flex;
		flex-direction: column;
		gap: var(--np-space-3);
		padding: 4px 4px var(--np-space-1);
	}
	.field {
		display: flex;
		flex-direction: column;
		gap: var(--np-space-1);
	}
	.field span {
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
		font-weight: 500;
	}
	.field input,
	.field select,
	.field textarea {
		width: 100%;
		min-height: 44px;
		padding: var(--np-space-2) var(--np-space-3);
		border: 1px solid var(--np-line-strong);
		border-radius: var(--np-radius-m);
		background: var(--np-bg);
		color: var(--np-ink);
		font: inherit;
	}
	.field textarea {
		min-height: 84px;
		resize: vertical;
	}
	/* Quiet keeps the browser's own select arrow (the console's base styles draw their own) */
	.field select {
		appearance: auto;
	}
	.field input:focus-visible,
	.field select:focus-visible,
	.field textarea:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	.quiet {
		margin: var(--np-space-2) 0;
		color: var(--np-ink-2);
	}
	.err {
		margin: 0;
		color: var(--np-red);
		font-size: var(--np-size-2);
	}
</style>
