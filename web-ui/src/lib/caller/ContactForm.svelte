<!--
  A contact to fill in, in place on the page of its person: an entry of a
  phonebook (`entry`), or a new one, prefilled with what is known
  (`initial`). A new one goes into the personal book, into the company's
  where that is allowed, or to a lookup provider that takes contacts
  (docs/lookup.md). Delete stands at the end of an entry's form.
-->
<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import { createLookupContact, type LookupContact } from '#lib/api/lookup.ts';
	import {
		createPhonebookEntry,
		deletePhonebookEntry,
		NUMBER_KINDS,
		updatePhonebookEntry,
		type NumberKind,
		type PhonebookEntry,
		type PhonebookScope
	} from '#lib/api/phonebook.ts';
	import { formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { keepPage } from '#lib/state/keep-page.ts';
	import { KIND_KEY } from '#lib/webcaller/contacts.ts';
	import { lookupProviders } from '#lib/webcaller/lookupsearch.svelte.ts';
	import Btn from './Btn.svelte';
	import Chips from './Chips.svelte';
	import type { ContactPrefill } from './chat-peer.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { ui } from './ui.svelte.ts';

	interface Props {
		entry?: PhonebookEntry | null;
		initial?: ContactPrefill | null;
		/** The book a new contact starts in */
		scope?: PhonebookScope;
		onsaved: (e: PhonebookEntry, created: boolean) => void;
		/** A lookup provider took the contact */
		onadded: (c: LookupContact) => void;
		ondeleted?: () => void;
		oncancel: () => void;
	}

	let {
		entry = null,
		initial = null,
		scope = 'personal',
		onsaved,
		onadded,
		ondeleted,
		oncancel
	}: Props = $props();

	const uid = $props.id();

	/** A phonebook, or `at:` and the id of a provider */
	let target = $state<string>(untrack(() => scope));
	const providerId = $derived(target.startsWith('at:') ? target.slice(3) : '');
	const targets = $derived([
		{ value: 'personal', label: t('webcaller.contacts.personal') },
		...(can('phonebook.edit') ? [{ value: 'company', label: t('webcaller.contacts.company') }] : []),
		...lookupProviders.writable.map((p) => ({ value: 'at:' + p.id, label: p.name }))
	]);
	/** The kinds of number the target keeps: a provider takes one */
	const kinds = $derived<readonly NumberKind[]>(providerId ? ['work'] : NUMBER_KINDS);
	/** The kinds a new contact shows at once; the others come with "More numbers" */
	const FIRST: readonly NumberKind[] = ['work', 'mobile'];
	const start = untrack(() => {
		const n: Record<NumberKind, string> = { work: '', mobile: '', home: '', fax: '', other: '' };
		if (entry) for (const x of entry.numbers) n[x.kind] = formatPhone(x.number);
		else for (const k of NUMBER_KINDS) n[k] = initial?.numbers[k] ? formatPhone(initial.numbers[k]) : '';
		return {
			first: entry?.first_name ?? initial?.first_name ?? '',
			last: entry?.last_name ?? initial?.last_name ?? '',
			company: entry?.company ?? initial?.company ?? '',
			email: entry?.email ?? initial?.email ?? '',
			numbers: n
		};
	});
	let first = $state(start.first);
	let last = $state(start.last);
	let company = $state(start.company);
	let email = $state(start.email);
	let numbers = $state(start.numbers);
	let all = $state(false);
	let busy = $state(false);
	let error = $state('');
	const shown = $derived(
		all || providerId ? kinds : kinds.filter((k) => FIRST.includes(k) || !!start.numbers[k])
	);
	let firstField = $state<HTMLInputElement | null>(null);

	onMount(() => {
		lookupProviders.load();
		firstField?.focus({ preventScroll: true });
	});
	const dirty = $derived(
		first !== start.first ||
			last !== start.last ||
			company !== start.company ||
			email !== start.email ||
			NUMBER_KINDS.some((k) => numbers[k] !== start.numbers[k])
	);
	// A reload of the page by itself would lose what is typed here
	$effect(() => {
		if (dirty) return keepPage();
	});

	async function remove() {
		if (!entry) return;
		const yes = await confirm({
			title: t('webcaller.contacts.delete_title', { name: entry.display_name }),
			message: t('webcaller.contacts.delete_message'),
			confirmLabel: t('webcaller.contacts.delete'),
			danger: true
		});
		if (!yes) return;
		try {
			await deletePhonebookEntry(entry.id);
			ui.say(t('webcaller.contacts.deleted', { name: entry.display_name }));
			ondeleted?.();
		} catch (err) {
			error = err instanceof ApiError && err.message ? err.message : t('webcaller.contacts.delete_failed');
		}
	}

	async function save() {
		busy = true;
		error = '';
		if (providerId) {
			try {
				const added = await createLookupContact(providerId, {
					number: numbers.work.trim(),
					first_name: first,
					last_name: last,
					company,
					email
				});
				onadded(added);
			} catch (err) {
				error = err instanceof ApiError && err.message ? err.message : t('webcaller.contacts.save_failed');
			} finally {
				busy = false;
			}
			return;
		}
		const body = {
			first_name: first,
			last_name: last,
			company,
			email,
			numbers: NUMBER_KINDS.filter((k) => numbers[k].trim()).map((k) => ({
				kind: k,
				number: numbers[k].trim()
			}))
		};
		try {
			const saved = entry
				? await updatePhonebookEntry(entry.id, body)
				: await createPhonebookEntry(target === 'company' ? 'company' : 'personal', body);
			onsaved(saved, !entry);
		} catch (err) {
			error = err instanceof ApiError && err.message ? err.message : t('webcaller.contacts.save_failed');
		} finally {
			busy = false;
		}
	}
</script>

<form
	class="np-contact-form"
	aria-label={entry ? t('webcaller.contacts.edit_title') : t('webcaller.contacts.add')}
	onsubmit={(e) => {
		e.preventDefault();
		void save();
	}}
>
	{#if !entry && targets.length > 1}
		<Chips
			label={t('webcaller.contacts.add_to')}
			options={targets}
			value={target}
			onchange={(v) => (target = v)}
		/>
	{/if}
	<div class="fields">
		<div class="field">
			<label for="{uid}-first">{t('webcaller.contacts.first_name')}</label>
			<input bind:this={firstField} id="{uid}-first" type="text" bind:value={first} autocomplete="off" />
		</div>
		<div class="field">
			<label for="{uid}-last">{t('webcaller.contacts.last_name')}</label>
			<input id="{uid}-last" type="text" bind:value={last} autocomplete="off" />
		</div>
		<div class="field">
			<label for="{uid}-company">{t('webcaller.contacts.company')}</label>
			<input id="{uid}-company" type="text" bind:value={company} autocomplete="off" />
		</div>
		<div class="field">
			<label for="{uid}-email">{t('webcaller.contacts.email')}</label>
			<input id="{uid}-email" type="email" bind:value={email} autocomplete="off" />
		</div>
		{#each shown as k (k)}
			<div class="field">
				<label for="{uid}-{k}">{providerId ? t('live_chat.prechat_phone') : t(KIND_KEY[k])}</label>
				<input id="{uid}-{k}" type="tel" inputmode="tel" bind:value={numbers[k]} autocomplete="off" />
			</div>
		{/each}
	</div>
	{#if shown.length < kinds.length}
		<div class="more">
			<Btn variant="text" glyph="plus" onclick={() => (all = true)}>{t('caller.person.more_numbers')}</Btn>
		</div>
	{/if}
	{#if error}<p class="error" role="alert">{error}</p>{/if}
	<div class="actions">
		<Btn variant="primary" type="submit" disabled={busy}
			>{entry ? t('webcaller.contacts.save') : t('webcaller.contacts.add')}</Btn
		>
		<Btn onclick={oncancel}>{t('actions.cancel')}</Btn>
		{#if entry && ondeleted}
			<span class="apart"
				><Btn variant="text" glyph="trash" onclick={() => void remove()}
					>{t('webcaller.contacts.delete_ask')}</Btn
				></span
			>
		{/if}
	</div>
</form>

<style>
	.np-contact-form {
		margin-top: var(--np-space-4);
	}
	.fields {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(min(100%, 240px), 1fr));
		gap: var(--np-space-4);
		padding-top: var(--np-space-2);
	}
	.field {
		display: grid;
		gap: var(--np-space-1);
	}
	label {
		color: var(--np-ink-2);
	}
	input {
		width: 100%;
		min-height: 48px;
		padding: 0 var(--np-space-3);
		border: 1px solid var(--np-line-strong);
		border-radius: 10px;
		background: var(--np-bg);
		color: var(--np-ink);
		font: inherit;
		font-size: var(--np-size-3);
		font-variant-numeric: var(--np-numbers);
	}
	input:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 1px;
	}
	.more {
		margin: var(--np-space-2) calc(var(--np-space-3) * -1) 0;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--np-space-2);
		margin-top: var(--np-space-5);
	}
	.apart {
		margin-inline-start: auto;
	}
	.error {
		margin: var(--np-space-3) 0 0;
		color: var(--np-red-ink);
	}
</style>
