<!--
  Add or edit a phonebook entry in the Quiet design: uses the caller's one
  Sheet (bottom sheet on a phone, popover beside its opener on a desktop).
  Supports prefilling from an unknown call (`initial`) and choosing where a
  new contact goes: the personal book, the company's when allowed, and with
  `onadded` a lookup provider that takes contacts (docs/lookup.md).
-->
<script lang="ts">
	import { ApiError } from '#lib/api/client.ts';
	import { createLookupContact, type LookupContact } from '#lib/api/lookup.ts';
	import {
		createPhonebookEntry,
		NUMBER_KINDS,
		updatePhonebookEntry,
		type NumberKind,
		type PhonebookEntry,
		type PhonebookScope
	} from '#lib/api/phonebook.ts';
	import { formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { KIND_KEY } from '#lib/webcaller/contacts.ts';
	import { lookupProviders } from '#lib/webcaller/lookupsearch.svelte.ts';
	import Btn from './Btn.svelte';
	import Chips from './Chips.svelte';
	import type { ContactPrefill } from './chat-peer.ts';
	import Sheet from './Sheet.svelte';
	import { viewport } from './viewport.svelte.ts';

	interface Props {
		open?: boolean;
		scope: PhonebookScope;
		/** When true on a new entry, lets the person pick personal or company */
		chooseScope?: boolean;
		entry?: PhonebookEntry | null;
		initial?: ContactPrefill | null;
		anchor?: HTMLElement | null;
		onsaved: (e: PhonebookEntry, created: boolean) => void;
		/** Offers the lookup providers that take contacts; called when one took it */
		onadded?: (c: LookupContact) => void;
	}

	let {
		open = $bindable(false),
		scope,
		chooseScope = false,
		entry = null,
		initial = null,
		anchor = null,
		onsaved,
		onadded
	}: Props = $props();

	const uid = `np-contact-${Math.random().toString(36).slice(2, 8)}`;

	/** A phonebook, or `at:` and the id of a provider */
	let target = $state<string>('personal');
	const providerId = $derived(target.startsWith('at:') ? target.slice(3) : '');
	const targets = $derived([
		{ value: 'personal', label: t('webcaller.contacts.personal') },
		...(chooseScope ? [{ value: 'company', label: t('webcaller.contacts.company') }] : []),
		...(onadded ? lookupProviders.writable.map((p) => ({ value: 'at:' + p.id, label: p.name })) : [])
	]);
	/** The kinds of number the target keeps: a provider takes one */
	const kinds = $derived<readonly NumberKind[]>(providerId ? ['work'] : NUMBER_KINDS);
	let first = $state('');
	let last = $state('');
	let company = $state('');
	let email = $state('');
	let numbers = $state<Record<NumberKind, string>>({ work: '', mobile: '', home: '', fax: '', other: '' });
	let busy = $state(false);
	let error = $state('');

	$effect(() => {
		if (!open) return;
		target = scope;
		first = entry?.first_name ?? initial?.first_name ?? '';
		last = entry?.last_name ?? initial?.last_name ?? '';
		company = entry?.company ?? initial?.company ?? '';
		email = entry?.email ?? initial?.email ?? '';
		const n: Record<NumberKind, string> = { work: '', mobile: '', home: '', fax: '', other: '' };
		if (entry) {
			for (const x of entry.numbers) n[x.kind] = formatPhone(x.number);
		} else if (initial?.numbers) {
			for (const k of NUMBER_KINDS) n[k] = initial.numbers[k] ? formatPhone(initial.numbers[k]) : '';
		}
		numbers = n;
		error = '';
	});

	$effect(() => {
		if (open && onadded) lookupProviders.load();
	});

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
				open = false;
				onadded?.(added);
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
			open = false;
			onsaved(saved, !entry);
		} catch (err) {
			error = err instanceof ApiError && err.message ? err.message : t('webcaller.contacts.save_failed');
		} finally {
			busy = false;
		}
	}
</script>

{#snippet foot()}
	<Btn onclick={() => (open = false)}>{t('actions.cancel')}</Btn>
	<Btn variant="primary" type="submit" form="{uid}-form" disabled={busy}
		>{entry ? t('webcaller.contacts.save') : t('webcaller.contacts.add')}</Btn
	>
{/snippet}

<Sheet
	{open}
	title={entry ? t('webcaller.contacts.edit_title') : t('webcaller.contacts.add')}
	kind="contact"
	mode={viewport.sheetMode}
	{anchor}
	onclose={() => (open = false)}
	{foot}
>
	<form
		id="{uid}-form"
		class="form"
		onsubmit={(e) => {
			e.preventDefault();
			void save();
		}}
	>
		{#if !entry && (chooseScope || onadded) && targets.length > 1}
			<Chips
				label={t('webcaller.contacts.add_to')}
				options={targets}
				value={target}
				onchange={(v) => (target = v)}
			/>
		{/if}
		<div class="field">
			<label for="{uid}-first">{t('webcaller.contacts.first_name')}</label>
			<input id="{uid}-first" type="text" bind:value={first} autocomplete="off" />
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
		{#each kinds as k (k)}
			<div class="field">
				<label for="{uid}-{k}">{providerId ? t('live_chat.prechat_phone') : t(KIND_KEY[k])}</label>
				<input id="{uid}-{k}" type="tel" inputmode="tel" bind:value={numbers[k]} autocomplete="off" />
			</div>
		{/each}
		{#if error}<p class="error" role="alert">{error}</p>{/if}
	</form>
</Sheet>

<style>
	.form {
		display: flex;
		flex-direction: column;
		gap: var(--np-space-3);
		padding: 4px 4px var(--np-space-1);
	}
	.field {
		display: grid;
		gap: var(--np-space-1);
	}
	label {
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
		font-weight: 500;
		line-height: var(--np-line-1);
	}
	input {
		width: 100%;
		min-height: var(--np-touch);
		padding: 0 var(--np-space-3);
		border: 1px solid var(--np-line-strong);
		border-radius: var(--np-radius-m);
		background: var(--np-bg);
		color: var(--np-ink);
		font: inherit;
		font-variant-numeric: var(--np-numbers);
	}
	input:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	.error {
		margin: 0;
		color: var(--np-red);
		font-size: var(--np-size-2);
		line-height: var(--np-line-2);
	}
</style>
