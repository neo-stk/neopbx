<!--
  One recent call: who, the number, Call back and Chat (for colleagues with
  a chat account), the facts (what kind of call, when, how long), Add to
  contacts (for an unknown external number), and the recording when there
  is one and the person may hear it. On the phone it replaces the list
  (Back); on the desktop it fills the side column (Close).
-->
<script lang="ts">
	import { goto } from '$app/navigation';
	import type { ChatPersonResult } from '#lib/api/chat.ts';
	import type { LookupContact } from '#lib/api/lookup.ts';
	import type { PhonebookEntry } from '#lib/api/phonebook.ts';
	import { listRecordings, audioHref, type Recording } from '#lib/api/recordings.ts';
	import { formatClock, formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import { KIND_LABEL, type HistoryRow } from '#lib/webcaller/history.ts';
	import Btn from './Btn.svelte';
	import { findChatPeer, isNumberInPhonebook, openDirectChat, prefillContact } from './chat-peer.ts';
	import ContactSheet from './ContactSheet.svelte';
	import DetailHead from './DetailHead.svelte';
	import Facts from './Facts.svelte';
	import LineRow from './LineRow.svelte';
	import PlayBar from './PlayBar.svelte';
	import { ui, upCalls } from './ui.svelte.ts';
	import { whenText } from './when.ts';

	interface Props {
		row: HistoryRow;
		side: boolean;
	}

	let { row, side }: Props = $props();

	const busy = $derived(
		upCalls(caller.phone?.snapshot ?? null).length > 0 || caller.phone?.snapshot.registration !== 'registered'
	);
	const colleague = $derived(
		(row.extension_id ? caller.colleagues.find((c) => c.extension_id === row.extension_id) : undefined) ??
			(row.number ? caller.colleagues.find((c) => c.number === row.number) : undefined) ??
			null
	);
	const isInternal = $derived(Boolean(row.extension_id || colleague));

	let savedName = $state('');
	const displayName = $derived(savedName || row.name);
	const title = $derived(
		displayName || (row.number ? formatPhone(row.number) : t('webcaller.history.hidden_number'))
	);

	let recordings = $state.raw<Recording[]>([]);
	const ready = $derived(recordings.find((r) => r.state === 'ready') ?? null);
	let chatPeer = $state.raw<ChatPersonResult | null>(null);
	let openingChat = $state(false);
	let bookChecked = $state(false);
	let inPhonebook = $state(false);
	let contactOpen = $state(false);
	let contactAnchor = $state<HTMLElement | null>(null);

	$effect(() => {
		const id = row.id;
		savedName = '';
		recordings = [];
		listRecordings({ call_id: id, limit: 5, offset: 0 })
			.then((p) => id === row.id && (recordings = p.items))
			.catch(() => undefined);
	});

	$effect(() => {
		const ext = colleague?.number || (row.extension_id ? row.number : '');
		chatPeer = null;
		if (!ext) return;
		const ac = new AbortController();
		findChatPeer(ext, ac.signal)
			.then((p) => {
				if (!ac.signal.aborted) chatPeer = p;
			})
			.catch(() => undefined);
		return () => ac.abort();
	});

	$effect(() => {
		const num = !isInternal ? row.callback : '';
		bookChecked = false;
		inPhonebook = false;
		if (!num) return;
		const ac = new AbortController();
		isNumberInPhonebook(num, ac.signal)
			.then((found) => {
				if (ac.signal.aborted) return;
				inPhonebook = found;
				bookChecked = true;
			})
			.catch(() => {
				if (!ac.signal.aborted) bookChecked = false;
			});
		return () => ac.abort();
	});

	const canAddContact = $derived(!isInternal && !!row.callback && bookChecked && !inPhonebook);
	const contactInitial = $derived(prefillContact(row.name, row.number));

	async function startChat() {
		if (!chatPeer || openingChat) return;
		openingChat = true;
		try {
			const id = await openDirectChat(chatPeer.id);
			ui.selected = null;
			// eslint-disable-next-line svelte/no-navigation-without-resolve
			void goto(link(`/phone/chat?c=${encodeURIComponent(id)}`));
		} catch {
			ui.say(t('caller.recent.chat_failed'));
		} finally {
			openingChat = false;
		}
	}

	function contactSaved(entry: PhonebookEntry) {
		inPhonebook = true;
		savedName = entry.display_name;
		ui.say(t('webcaller.contacts.added', { name: entry.display_name }));
	}

	function contactAdded(c: LookupContact) {
		const name = c.name || c.company;
		savedName = name;
		ui.say(t('webcaller.contacts.added_at', { name, provider: c.provider_name }));
	}

	const callKind = $derived(
		row.asFax
			? t('caller.recent.missed_fax')
			: row.line && row.kind !== 'outgoing'
				? t(row.kind === 'incoming' ? 'caller.recent.line_incoming_on' : 'caller.recent.line_missed_on', {
						line: row.line
					})
				: t(KIND_LABEL[row.kind].key)
	);

	const facts = $derived([
		{
			label: t('caller.recent.fact_call'),
			value: callKind + (row.elsewhere ? `, ${t('webcaller.history.elsewhere')}` : '')
		},
		{ label: t('caller.recent.fact_when'), value: whenText(row.at) },
		...(row.talk_seconds > 0
			? [{ label: t('caller.recent.fact_length'), value: formatClock(row.talk_seconds, { pad: true }) }]
			: [])
	]);
</script>

<section class="np-detail">
	<DetailHead {title} back={t('caller.recent.back')} {side} onclose={() => (ui.selected = null)}>
		{#snippet sub()}{displayName && row.number ? formatPhone(row.number) : ''}{/snippet}
	</DetailHead>
	{#if row.callback || chatPeer}
		<div class="actions">
			{#if row.callback}
				<Btn
					variant={side ? 'plain' : 'lime'}
					glyph="call"
					disabled={busy}
					onclick={() => void ui.dial(row.callback)}>{t('webcaller.history.call_back')}</Btn
				>
			{/if}
			{#if chatPeer}
				<Btn variant="plain" glyph="chat" disabled={openingChat} onclick={() => void startChat()}
					>{t('caller.tabs.chat')}</Btn
				>
			{/if}
		</div>
	{/if}
	<Facts items={facts} />
	{#if canAddContact}
		<LineRow
			label={t('caller.recent.add_contact')}
			glyph="person_add"
			haspopup
			onclick={(e) => {
				contactAnchor = e.currentTarget instanceof HTMLElement ? e.currentTarget : null;
				contactOpen = true;
			}}
		/>
	{/if}
	{#if ready}
		<h3 class="group">{t('caller.recent.recording')}</h3>
		<PlayBar src={audioHref(ready.id)} length={Math.round(ready.duration_ms / 1000)} />
	{:else if recordings.length}
		<!-- A recording that is not ready says why instead of leaving the place empty -->
		<h3 class="group">{t('caller.recent.recording')}</h3>
		<p class="note">
			{t(
				recordings.some((r) => r.state === 'failed')
					? 'caller.recent.recording_failed'
					: 'caller.recent.recording_pending'
			)}
		</p>
	{/if}
</section>

<ContactSheet
	bind:open={contactOpen}
	scope="personal"
	chooseScope={can('phonebook.edit')}
	initial={contactInitial}
	anchor={contactAnchor}
	onsaved={contactSaved}
	onadded={contactAdded}
/>

<style>
	.np-detail {
		padding: 0 var(--np-space-5) var(--np-space-5);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--np-space-2);
		margin: var(--np-space-5) 0;
	}
	.note {
		margin: 0;
		padding: 0 var(--np-space-1);
		color: var(--np-ink-2);
	}
	.group {
		margin: 0;
		padding: var(--np-space-4) var(--np-space-1) var(--np-space-2);
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
		font-weight: 500;
		line-height: var(--np-line-1);
	}
</style>
