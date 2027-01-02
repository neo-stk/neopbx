<!--
  Everything about somebody, the same wherever they were picked: in the
  calls, the team, the contacts, the voicemail, a chat or the field. Call
  (Pick up while a call rings there), Chat, SMS, Fax and Edit as far as
  each is possible, their numbers, and what happened with them. While a
  call runs Transfer stands beside Call, which keeps its place, so neither
  is pressed for the other when a call begins or ends. `top` is what they were picked by when that
  is more than a call: a voicemail message.

  A colleague comes from the people of the system: whoever may edit those
  gets a link to their page there, and everybody can keep a contact of
  their own for them; both are in the menu beside the star. The contact is filled in here, in place.
-->
<script lang="ts">
	import { untrack, type Snippet } from 'svelte';
	import { goto } from '$app/navigation';
	import { listSMSNumbers, startConversation, type ChatPersonResult } from '#lib/api/chat.ts';
	import type { LookupContact } from '#lib/api/lookup.ts';
	import type { NumberKind, PhonebookEntry } from '#lib/api/phonebook.ts';
	import { formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { link } from '#lib/nav.ts';
	import { can, session } from '#lib/state/session.svelte.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import { contactOf, hasDetails } from '#lib/webcaller/contact.ts';
	import ContactPanel from '#lib/webcaller/ContactPanel.svelte';
	import Menu from '#lib/ui/Menu.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import { KIND_KEY } from '#lib/webcaller/contacts.ts';
	import { lamp } from '#lib/webcaller/lamp.ts';
	import Btn from './Btn.svelte';
	import {
		findChatPeer,
		openDirectChat,
		phonebookEntryOf,
		prefillContact,
		samePhoneNumber
	} from './chat-peer.ts';
	import ContactForm from './ContactForm.svelte';
	import { bookChanged, bookVersion } from './contacts.svelte.ts';
	import { callerFax } from './fax.svelte.ts';
	import Glyph from './Glyph.svelte';
	import { canCall, onTheLine, takesCall, transferable } from './handover.ts';
	import IconBtn from './IconBtn.svelte';
	import { leavesCall } from './menu.svelte.ts';
	import { colleagueOf, numberParty, type Party } from './party.ts';
	import { presenceOf } from './people.ts';
	import { recent } from './recent.svelte.ts';
	import PersonHistory from './PersonHistory.svelte';
	import PresenceMark from './PresenceMark.svelte';
	import TransferButton from './TransferButton.svelte';
	import { ui } from './ui.svelte.ts';
	import { viewport } from './viewport.svelte.ts';

	interface Props {
		party: Party;
		/** Starts with the contact to fill in */
		editing?: boolean;
		/** Back to the list, where the page took its place */
		onback: () => void;
		/** Show Back even beside a list, when this page covers another view such as a chat or fax */
		back?: boolean;
		top?: Snippet;
		/** The voicemail message `top` shows: left out of what happened */
		without?: string;
	}

	let { party, editing = false, onback, back = false, top, without = '' }: Props = $props();

	const colleague = $derived(colleagueOf(party, caller.colleagues));
	const own = $derived(!!colleague && colleague.extension_id === caller.profile?.extension?.id);

	/* Their contact: the entry they were picked by, or the one that has their number */
	let entry = $state.raw<PhonebookEntry | null>(untrack(() => party.entry ?? null));
	let looked = $state(untrack(() => !!party.entry || !party.number));
	$effect(() => {
		void bookVersion.at;
		const number = colleague?.number || party.number;
		if (party.entry || !number) return;
		const ac = new AbortController();
		phonebookEntryOf(number, ac.signal)
			.then((e) => {
				if (ac.signal.aborted) return;
				entry = e;
				looked = true;
			})
			.catch(() => undefined);
		return () => ac.abort();
	});
	// What a lookup provider knows about the number (docs/lookup.md); the server answers around a call.
	// The phonebooks are read above, whatever the age of the call
	$effect(() => {
		if (party.number && !colleague && recent.answersLookup(party.number)) void caller.lookup(party.number);
	});
	const contact = $derived(party.contact ?? contactOf(caller.names[party.number]));

	const name = $derived(
		colleague?.name || entry?.display_name || entry?.company || party.name || caller.nameOf(party.number)
	);
	const title = $derived(
		name || (party.number ? formatPhone(party.number) : t('webcaller.history.hidden_number'))
	);

	type Kind = NumberKind | 'extension' | 'did';
	const WORD: Record<Kind, string> = {
		...KIND_KEY,
		extension: 'caller.team.extension',
		did: 'caller.person.direct'
	};
	/** Every number once: the system's for a colleague, then the contact's, then the one they were met with */
	const numbers = $derived.by(() => {
		const out: { kind: Kind | ''; number: string }[] = [];
		const add = (kind: Kind | '', number: string) => {
			if (number && !out.some((x) => samePhoneNumber(x.number, number))) out.push({ kind, number });
		};
		if (colleague) {
			add('extension', colleague.number);
			for (const n of colleague.numbers) add(n.kind, n.number);
		}
		for (const n of entry?.numbers ?? []) add(n.kind, n.number);
		for (const n of contact?.numbers ?? []) add('', n);
		add('', party.number);
		return out;
	});
	const voice = $derived(numbers.filter((n) => n.kind !== 'fax'));
	const faxNumber = $derived(
		callerFax.available && callerFax.canSend ? (numbers.find((n) => n.kind === 'fax')?.number ?? '') : ''
	);
	/** What Call dials: the number they were met with, unless that is their fax */
	const main = $derived(
		voice.find((n) => samePhoneNumber(n.number, colleague?.number || party.number))?.number ||
			(voice[0]?.number ?? '')
	);
	/** The numbers stand below, unless the only one says nothing the title and the line under it don't */
	const listed = $derived(!!entry?.email || numbers.length > 1 || !!numbers[0]?.kind);
	const presence = $derived(colleague ? presenceOf(colleague) : null);
	const sub = $derived(
		joinParts(
			[
				// Once: with their numbers below, not here too
				listed || !name ? '' : formatPhone(main),
				entry?.company && entry.company !== title ? entry.company : '',
				colleague?.status_message ?? ''
			].filter(Boolean)
		)
	);

	/* Call, pick up, or hand the running call on */
	const ringsThere = $derived(!!colleague && lamp(colleague).pickup);
	const running = $derived(transferable());
	/** They are on a call here already */
	const talking = $derived(onTheLine(numbers.map((n) => n.number)));
	const takes = $derived(running ? takesCall(running, colleague) : null);

	async function pick() {
		if (!colleague) return;
		try {
			await caller.pickup(colleague.number);
		} catch (err) {
			ui.say(ui.errorText(err));
		}
	}

	/* Chat with a colleague, SMS to a number outside */
	let chatPeer = $state.raw<ChatPersonResult | null>(null);
	$effect(() => {
		const ext = own || session.impersonation ? '' : (colleague?.number ?? '');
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
	const smsTo = $derived(
		!colleague && can('chat.view') && caller.hasSMS
			? (voice.find((n) => n.kind === 'mobile')?.number ?? main)
			: ''
	);
	let opening = $state(false);
	async function openChat(start: () => Promise<string>) {
		if (opening) return;
		opening = true;
		try {
			const id = await start();
			ui.selected = null;
			// eslint-disable-next-line svelte/no-navigation-without-resolve
			void goto(link(`/phone/chat?c=${encodeURIComponent(id)}`));
		} catch (err) {
			ui.say(err instanceof Error && err.message ? err.message : t('caller.recent.chat_failed'));
		} finally {
			opening = false;
		}
	}
	async function startSMS(): Promise<string> {
		const from = (await listSMSNumbers()).find((n) => n.enabled);
		if (!from) throw new Error(t('caller.recent.chat_failed'));
		return (await startConversation({ kind: 'external', channel: 'sms', number_id: from.id, to: smsTo })).id;
	}

	function startFax(number: string) {
		callerFax.compose({ number, name: title });
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link('/phone/fax'));
		// Last: the page has no person any more after it
		ui.selected = null;
	}

	/* The favourites of the team */
	const favourite = $derived(!!colleague && caller.isFavourite(colleague.extension_id));
	let starring = $state(false);
	async function star() {
		if (!colleague) return;
		starring = true;
		try {
			const on = await caller.toggleFavourite(colleague);
			ui.say(t(on ? 'webcaller.favourites.added' : 'webcaller.favourites.removed', { name: colleague.name }));
		} catch {
			ui.say(t('webcaller.favourites.failed'));
		} finally {
			starring = false;
		}
	}

	const uid = $props.id();
	let moreOpen = $state(false);
	let moreButton = $state<HTMLButtonElement | null>(null);

	/* The contact, filled in in place */
	let filling = $state(untrack(() => editing));
	const canKeep = $derived(looked && !entry && !own && !!(colleague || party.number));
	const adminPage = $derived(
		colleague && can('extension.edit') ? link(`/admin/people/extensions/${colleague.extension_id}`) : ''
	);
	function saved(e: PhonebookEntry, created: boolean) {
		entry = e;
		filling = false;
		ui.say(t(created ? 'webcaller.contacts.added' : 'webcaller.contacts.saved', { name: e.display_name }));
		caller.contactSaved(e);
		bookChanged();
	}
	function added(c: LookupContact) {
		filling = false;
		ui.say(t('webcaller.contacts.added_at', { name: c.name || c.company, provider: c.provider_name }));
		caller.contactAdded(c, party.number);
		bookChanged();
		if (!party.number && !colleague) {
			const number = c.numbers[0] ?? '';
			const label = c.name || c.company;
			ui.selected =
				number || label ? { kind: 'party', party: { ...numberParty(number, label), contact: c } } : null;
		}
	}
	function deleted() {
		if (entry) caller.contactGone(entry.id);
		entry = null;
		filling = false;
		bookChanged();
		if (party.entry || (!party.number && !colleague)) ui.selected = null;
	}
</script>

<article class="np-person" aria-label={title}>
	<header>
		{#if !viewport.panes || back}
			<div class="back"><IconBtn label={t('caller.back')} glyph="back" onclick={onback} /></div>
		{/if}
		<h2>{title}</h2>
		{#if colleague && !own && caller.favouritesReady}
			<IconBtn
				label={t(favourite ? 'webcaller.favourites.remove' : 'webcaller.favourites.add')}
				glyph={favourite ? 'star_on' : 'star'}
				pressed={favourite}
				disabled={starring}
				onclick={() => void star()}
			/>
		{/if}
		{#if colleague && (canKeep || adminPage)}
			<IconBtn
				bind:element={moreButton}
				label={t('phone.more')}
				glyph="more"
				haspopup="menu"
				expanded={moreOpen}
				onclick={() => (moreOpen = !moreOpen)}
			/>
			<Menu
				bind:open={moreOpen}
				anchor={moreButton}
				align="end"
				id={`${uid}-more`}
				label={t('phone.more')}
				onclose={(ret) => {
					if (ret) moreButton?.focus();
				}}
			>
				{#if canKeep}
					<MenuItem onselect={() => (filling = true)}>{t('caller.person.save')}</MenuItem>
				{/if}
				{#if adminPage}
					<!-- Another page ends the call here: while one is up it opens in a window of its own -->
					<MenuItem
						href={leavesCall() ? undefined : adminPage}
						onselect={() => leavesCall() && window.open(adminPage, '_blank', 'noopener')}
						>{t('caller.person.admin_page')}</MenuItem
					>
				{/if}
			</Menu>
		{/if}
	</header>
	{#if presence || sub}
		<p class="sub">
			{#if presence}<PresenceMark
					mark={presence.mark}
					label={joinParts([t(presence.key), sub])}
				/>{:else}{sub}{/if}
		</p>
	{/if}

	{#if filling}
		<ContactForm
			{entry}
			initial={prefillContact(name, party.number || (colleague?.number ?? ''))}
			onsaved={saved}
			onadded={added}
			ondeleted={deleted}
			oncancel={() => {
				filling = false;
				if (!party.number && !party.entry && !colleague) ui.selected = null;
			}}
		/>
	{:else}
		<div class="actions">
			{#if ringsThere && !own}
				<Btn variant="lime" glyph="pickup" disabled={!canCall()} onclick={() => void pick()}
					>{t('webcaller.favourites.pickup')}</Btn
				>
			{:else if main && !own}
				<Btn variant="lime" glyph="call" disabled={talking || !canCall()} onclick={() => void ui.dial(main)}
					>{t('caller.dial.call')}</Btn
				>
			{/if}
			{#if running && takes && main && !own && !talking}
				<TransferButton call={running} number={main} {name} {takes} />
			{/if}
			{#if chatPeer}
				{@const peer = chatPeer.id}
				<Btn
					variant="plain"
					glyph="chat"
					disabled={opening}
					onclick={() => void openChat(() => openDirectChat(peer))}>{t('caller.tabs.chat')}</Btn
				>
			{/if}
			{#if smsTo}
				<Btn variant="plain" glyph="chat" disabled={opening} onclick={() => void openChat(startSMS)}
					>{t('chat.new_sms')}</Btn
				>
			{/if}
			{#if faxNumber}
				<Btn variant="plain" glyph="fax" onclick={() => startFax(faxNumber)}>{t('caller.tabs.fax')}</Btn>
			{/if}
			{#if entry?.can_edit}
				<Btn variant="plain" glyph="edit" onclick={() => (filling = true)}>{t('chat.edit')}</Btn>
			{:else if canKeep && !colleague}
				<Btn variant="plain" glyph="person_add" onclick={() => (filling = true)}
					>{t('caller.person.save')}</Btn
				>
			{/if}
		</div>

		{@render top?.()}

		{#if listed}
			<h3>{t('mobile.team.numbers')}</h3>
			<ul class="numbers">
				{#each numbers as n (n.number)}
					{@const word = n.kind ? t(WORD[n.kind]) : t('chat.sms.number')}
					<li>
						{#if n.kind === 'fax'}
							{#if faxNumber}
								<button type="button" onclick={() => startFax(n.number)}
									><span class="kind">{word}</span><span class="n">{formatPhone(n.number)}</span><Glyph
										name="fax"
										size={20}
									/></button
								>
							{:else}
								<div><span class="kind">{word}</span><span class="n">{formatPhone(n.number)}</span></div>
							{/if}
						{:else if own}
							<div><span class="kind">{word}</span><span class="n">{formatPhone(n.number)}</span></div>
						{:else}
							<button
								type="button"
								disabled={onTheLine([n.number]) || !canCall()}
								onclick={() => void ui.dial(n.number)}
								><span class="sr-only">{t('caller.dial.call')}</span><span class="kind">{word}</span><span
									class="n">{formatPhone(n.number)}</span
								><Glyph name="call" size={20} /></button
							>
						{/if}
					</li>
				{/each}
				{#if entry?.email}
					<li>
						<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -->
						<a href={`mailto:${entry.email}`}
							><span class="kind">{t('webcaller.contacts.email')}</span><span class="n">{entry.email}</span
							></a
						>
					</li>
				{/if}
			</ul>
		{/if}

		{#if contact && (hasDetails(contact) || contact.open_url)}
			<div class="provider"><ContactPanel {contact} /></div>
		{/if}

		{#if !own}
			<PersonHistory
				numbers={party.number || entry || colleague
					? numbers.filter((n) => n.kind !== 'extension').map((n) => n.number)
					: []}
				extensionId={colleague?.extension_id ?? ''}
				calls={party.calls ?? []}
				{without}
			/>
		{/if}
	{/if}
</article>

<style>
	.np-person {
		max-width: 864px;
		padding: 34px 44px var(--np-space-7);
	}
	header {
		display: flex;
		align-items: center;
		gap: var(--np-space-2);
		min-height: var(--np-touch);
	}
	.back {
		margin-inline-start: calc(var(--np-space-3) * -1);
	}
	h2 {
		min-width: 0;
		margin: 0;
		font: 600 30px/36px var(--np-font-display);
		letter-spacing: -0.01em;
		overflow-wrap: anywhere;
		text-align: var(--np-start);
		unicode-bidi: plaintext;
	}
	.sub {
		margin: 2px 0 0;
		color: var(--np-ink-2);
		font-size: var(--np-size-3);
		font-variant-numeric: var(--np-numbers);
		line-height: var(--np-line-3);
		unicode-bidi: plaintext;
		text-align: var(--np-start);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: 10px;
		margin: 20px 0 var(--np-space-2);
	}
	.actions > :global(.np-btn) {
		border-radius: var(--np-radius-round);
		font-weight: 600;
	}
	h3 {
		margin: 30px 0 6px;
		font-size: 15px;
		font-weight: 600;
		line-height: 20px;
	}
	.numbers {
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.numbers li {
		border-bottom: 1px solid var(--np-line);
	}
	.numbers li > * {
		display: flex;
		align-items: center;
		gap: var(--np-space-3);
		width: 100%;
		min-height: 48px;
		padding: 0;
		border: 0;
		background: none;
		color: var(--np-ink);
		font: inherit;
		font-size: 15px;
		text-align: start;
		text-decoration: none;
	}
	.numbers button {
		cursor: pointer;
	}
	.numbers button:disabled {
		cursor: default;
	}
	.kind,
	.numbers :global(.np-glyph) {
		color: var(--np-ink-2);
	}
	.n {
		margin-inline-start: auto;
		overflow-wrap: anywhere;
		font-variant-numeric: var(--np-numbers);
		text-align: var(--np-start);
		unicode-bidi: plaintext;
	}
	.provider {
		margin-top: var(--np-space-5);
	}
	.numbers :is(button, a):focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	@media (hover: hover) {
		.numbers :is(button:not(:disabled), a):hover {
			background: var(--np-hover);
		}
	}
	@media (max-width: 1099px) {
		.np-person {
			padding: var(--np-space-4) var(--np-space-5) var(--np-space-6);
		}
	}
	@media (max-width: 719px) {
		.np-person {
			padding: var(--np-space-2) var(--np-space-4) var(--np-space-5);
		}
		h2 {
			font-size: var(--np-size-4);
			line-height: var(--np-line-4);
		}
	}
</style>
