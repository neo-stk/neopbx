<!--
  Add a printer for faxes or change one. Adding looks for printers in the
  server's network and lists them to pick; else the name or IP address is
  enough, and the server finds the rest. Name, sides, copies and the login
  sit under More, each with a default that works.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { getAccountSettings } from '#lib/api/accountSettings.ts';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import {
		createPrinter,
		findPrinters,
		updatePrinter,
		type FaxPrinter,
		type FaxPrinterFound,
		type PrinterFields
	} from '#lib/api/fax.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import States from '#lib/ui/States.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import { FormError, createForm } from '#lib/ui/form.svelte.ts';

	interface Props {
		/** null adds one */
		printer: FaxPrinter | null;
		onclose: () => void;
		onsaved: (p: FaxPrinter) => void;
	}

	let { printer, onclose, onsaved }: Props = $props();
	const editing = untrack(() => printer);
	/** A computer's printer has no address and no login here */
	const onComputer = !!editing?.computer;

	const form = createForm({
		initial: {
			address: editing?.address ?? '',
			name: editing?.name ?? '',
			username: editing?.username ?? '',
			password: '',
			department_id: editing?.department_id ?? '',
			two_sided: editing?.two_sided ?? false,
			copies: editing?.copies ?? 1
		},
		validate: (v) => ({
			address: onComputer || v.address.trim() ? undefined : t('api_errors.fax_printer_address_invalid'),
			copies:
				Number.isInteger(Number(v.copies)) && Number(v.copies) >= 1 && Number(v.copies) <= 10
					? undefined
					: t('settings.fax.range', { min: '1', max: '10' })
		}),
		submit: async (v) => {
			const body: PrinterFields = {
				address: v.address.trim(),
				name: v.name.trim(),
				username: v.username.trim(),
				department_id: v.department_id,
				two_sided: v.two_sided,
				copies: Number(v.copies)
			};
			if (v.password) body.password = v.password;
			if (onComputer) {
				delete body.address;
				delete body.username;
			}
			if (editing && !body.name) delete body.name;
			try {
				onsaved(await withStepUp(() => (editing ? updatePrinter(editing.id, body) : createPrinter(body))));
				onclose();
			} catch (err) {
				const code = err instanceof ApiError ? (err.code ?? '') : '';
				const message = failureText(err, t('fax.action_failed')) ?? '';
				if (code === 'fax_printer_login_refused' || code === 'fax_printer_password_required') {
					more = true;
					throw new FormError(message, 'password');
				}
				throw new FormError(message, code.startsWith('fax_printer_') ? 'address' : undefined);
			}
		}
	});

	let more = $state(!!editing);
	let looking = $state(!editing);
	let found = $state.raw<FaxPrinterFound[]>([]);
	let departments = $state.raw<Department[]>([]);

	$effect(() => {
		untrack(() => {
			if (!editing)
				findPrinters()
					.then((list) => (found = list.filter((p) => !p.added)))
					.catch(() => (found = []))
					.finally(() => (looking = false));
			// A printer belongs to one company only where there are several
			getAccountSettings()
				.then((a) => (a.multi_company ? allDepartments() : []))
				.then((list) => (departments = list))
				.catch(() => undefined);
		});
	});

	const departmentOptions = $derived([
		{ value: '', label: t('calls.department_any') },
		...departments.map((d) => ({ value: d.id, label: d.name }))
	]);

	function pick(p: FaxPrinterFound) {
		form.values.address = p.address;
		form.values.name = p.name;
	}
</script>

{#snippet fields()}
	<div class="more">
		<Field label={t('fax.box_name')} width="medium">
			{#snippet children(f)}<Input
					{...f}
					class="fax-printer-name"
					maxlength={80}
					placeholder={editing?.model ?? ''}
					bind:value={form.values.name}
				/>{/snippet}
		</Field>
		{#if departments.length > 1}
			<Field label={t('fax.box_department')} width="medium">
				{#snippet children(f)}<Select
						{...f}
						options={departmentOptions}
						bind:value={form.values.department_id}
					/>{/snippet}
			</Field>
		{/if}
		<Switch label={t('settings.fax.printer_two_sided')} bind:checked={form.values.two_sided} />
		<Field label={t('settings.fax.printer_copies')} error={form.errors.copies} width="short">
			{#snippet children(f)}<Input
					{...f}
					type="number"
					min={1}
					max={10}
					bind:value={form.values.copies}
				/>{/snippet}
		</Field>
		{#if !onComputer}
			<Field
				label={t('settings.fax.mail_username')}
				hint={t('settings.fax.printer_login_hint')}
				width="medium"
			>
				{#snippet children(f)}<Input
						{...f}
						autocomplete="off"
						spellcheck={false}
						bind:value={form.values.username}
					/>{/snippet}
			</Field>
			<Field
				label={t('settings.fax.mail_password')}
				hint={editing?.password_set ? t('settings.fax.mail_password_stored') : undefined}
				error={form.errors.password}
				width="medium"
			>
				{#snippet children(f)}<Input
						{...f}
						type="password"
						autocomplete="new-password"
						bind:value={form.values.password}
					/>{/snippet}
			</Field>
		{/if}
	</div>
{/snippet}

<Sheet
	class="fax-printer-sheet"
	title={editing ? t('fax.box_title_edit', { name: editing.name }) : t('settings.fax.printers_add')}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		{#if !editing}
			{#if looking}
				<States kind="loading" message={t('settings.fax.printers_finding')} />
			{:else if found.length}
				<div class="found">
					<h3>{t('settings.fax.printers_found')}</h3>
					<RowList label={t('settings.fax.printers_found')}>
						{#each found as p (p.address)}
							<ListRow
								title={p.name || p.model}
								sub={p.name ? p.model : ''}
								current={form.values.address === p.address}
								onclick={() => pick(p)}
							/>
						{/each}
					</RowList>
				</div>
			{:else}
				<p class="note">{t('settings.fax.printers_found_none')}</p>
			{/if}
		{/if}

		{#if !onComputer}
			<Field label={t('settings.fax.printer_address')} error={form.errors.address} required>
				{#snippet children(f)}<Input
						{...f}
						class="fax-printer-address mono"
						autocomplete="off"
						spellcheck={false}
						placeholder={t('settings.fax.printer_address_example')}
						data-autofocus
						bind:value={form.values.address}
					/>{/snippet}
			</Field>
		{/if}

		{#if onComputer}
			{@render fields()}
		{:else}
			<Disclosure id="fax-printer-more" title={t('fax.box_more')} level={3} bind:open={more}>
				{@render fields()}
			</Disclosure>
		{/if}
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{editing ? t('fax.save') : t('settings.fax.printers_add')}</Button
		>
	{/snippet}
</Sheet>

<style>
	form,
	.more,
	.found {
		display: grid;
		gap: var(--space-4);
	}
	.found {
		gap: var(--space-2);
	}
	.found h3 {
		margin: 0;
	}
	.more {
		padding-block: var(--space-3);
	}
	.note {
		margin: 0;
		color: var(--text-muted);
	}
</style>
