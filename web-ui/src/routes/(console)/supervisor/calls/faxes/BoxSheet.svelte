<!--
  Add a fax box or change one (fax.edit). It asks for a name and who reads
  it: a department, a person, or chosen people. Everything else has a
  default and sits under More, closed: the internal number, the fax number
  senders see, the station ID and page header of sent faxes, and the mail
  addresses received faxes go to. Each field's placeholder is the default
  it uses when left empty (docs/fax.md, "What the fax goes out as").

  A box the server made for a person or a department (`automatic`) goes
  with them: who reads it cannot change, and in place of Delete the sheet
  says so. The server refuses what the account may not reach.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import type { Department } from '#lib/api/departments.ts';
	import {
		createBox,
		deleteBox,
		listPrinters,
		updateBox,
		type BoxFields,
		type FaxBox,
		type FaxPrinter
	} from '#lib/api/fax.ts';
	import type { ExtensionChoice } from '#lib/api/ringgroups.ts';
	import type { User } from '#lib/api/users.ts';
	import { KIND_HINT_KEY, KIND_KEY, mailList } from '#lib/fax/fax.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { startDepartments } from '#lib/people/start-department.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import Button from '#lib/ui/Button.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import ShowWhen from '#lib/ui/ShowWhen.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';

	interface Props {
		/** null adds one */
		box: FaxBox | null;
		departments: readonly Department[];
		extensions: readonly ExtensionChoice[];
		people: readonly User[];
		/** The entered numbers whose faxes arrive in the box, E.164: the default fax number */
		numbers?: readonly string[];
		onclose: () => void;
		onsaved: (b: FaxBox) => void;
		ondeleted?: (b: FaxBox) => void;
	}

	let { box, departments, extensions, people, numbers = [], onclose, onsaved, ondeleted }: Props = $props();

	const adding = untrack(() => box === null);
	const automatic = untrack(() => box?.automatic ?? false);
	const mine = $derived(startDepartments('fax.edit', departments));
	const ownerDepartments = $derived(adding ? mine.list : departments);
	const defaultDepartment = $derived(ownerDepartments[0]);

	const kindChoices = $derived(
		(['department', 'user', 'shared'] as const).map((k) => ({
			value: k,
			title: t(KIND_KEY[k]),
			description: t(KIND_HINT_KEY[k]),
			controls: `fax-box-${k}`
		}))
	);

	const form = createForm({
		initial: untrack(() => ({
			name: box?.name ?? '',
			department_id: box?.department_id ?? '',
			kind: (box?.kind ?? 'department') as FaxBox['kind'],
			extension_id: box?.extension_id ?? '',
			members: [...(box?.member_ids ?? [])],
			number: box?.number ?? '',
			fax_number: box?.fax_number ?? '',
			station_id: box?.station_id ?? '',
			header: box?.header ?? '',
			mail_to: (box?.mail_to ?? []).join('\n'),
			mail_members: box?.mail_members ?? true,
			printer_id: box?.printer_id ?? ''
		})),
		validate: (v) => ({
			name: v.name.trim() || automatic ? undefined : t('fax.box_name_required'),
			extension_id: v.kind === 'user' && !v.extension_id ? t('fax.box_person_required') : undefined,
			number:
				v.number.trim() === '' || /^[1-9]\d{1,7}$/.test(v.number.trim())
					? undefined
					: t('api_errors.number_invalid'),
			fax_number:
				v.fax_number.trim() === '' || /^\+[1-9]\d{6,14}$/.test(v.fax_number.trim())
					? undefined
					: t('api_errors.fax_number_invalid'),
			station_id: /^[0-9+ ]{0,20}$/.test(v.station_id) ? undefined : t('api_errors.fax_station_id_invalid')
		}),
		submit: async (v) => {
			const common = {
				name: v.name.trim(),
				number: v.number.trim(),
				fax_number: v.fax_number.trim(),
				station_id: v.station_id.trim(),
				header: v.header.trim(),
				mail_to: mailList(v.mail_to),
				mail_members: v.mail_members,
				printer_id: v.printer_id
			};
			// A person's box goes into their extension's department, any other
			// into the one chosen or the department the person may edit (the server's rule)
			const ext = extensions.find((x) => x.id === v.extension_id);
			const dept = v.department_id || (adding ? mine.start || mine.list[0]?.id || '' : '');
			const body: BoxFields = {
				...common,
				kind: v.kind,
				department_id: v.kind === 'user' ? (ext?.department_id ?? '') : dept,
				extension_id: v.kind === 'user' ? v.extension_id : '',
				member_ids: v.kind === 'shared' ? v.members : []
			};
			const saved = box ? await updateBox(box.id, automatic ? common : body) : await createBox(body);
			toast.success(t(adding ? 'fax.box_added' : 'fax.box_saved', { name: saved.name }));
			onsaved(saved);
			onclose();
		}
	});
	const effectiveDepartment = $derived(
		form.values.department_id || (adding ? mine.start || mine.list[0]?.id || '' : '')
	);

	const departmentOptions = $derived(ownerDepartments.map((d) => ({ value: d.id, label: d.name })));
	const extensionOptions = $derived([
		{ value: '', label: t('fax.box_person_pick') },
		...extensions
			.filter((x) => x.account_id)
			.map((x) => ({ value: x.id, label: `${x.account_name || x.name} (${x.number})` }))
	]);
	const memberChoices = $derived(
		people.map((p) => ({
			value: p.id,
			title: [p.first_name, p.last_name].filter(Boolean).join(' ') || p.username
		}))
	);

	function toggleMember(id: string, on: boolean) {
		const rest = form.values.members.filter((m) => m !== id);
		form.values.members = on ? [...rest, id] : rest;
	}

	/** What the box goes out as when the fields stay empty */
	const faxNumberDefault = $derived(numbers[0] ? phoneText(numbers[0]) : t('fax.box_fax_number_default'));
	const stationDefault = $derived(
		form.values.fax_number.trim() || numbers[0] || t('fax.box_fax_number_default')
	);
	const headerDefault = $derived(
		(ownerDepartments.find((d) => d.id === effectiveDepartment) ?? defaultDepartment)?.name ?? ''
	);

	/** Fields under More that hold a value: More opens by itself for them */
	const moreSet = untrack(
		() =>
			!!(
				box &&
				(box.number ||
					box.fax_number ||
					box.station_id ||
					box.header ||
					box.mail_to.length ||
					!box.mail_members)
			)
	);

	/** The printers an administrator set up in the fax settings, of the box's department or of all */
	let printers = $state.raw<FaxPrinter[]>([]);
	$effect(() => {
		untrack(() => {
			listPrinters()
				.then((list) => (printers = list))
				.catch(() => undefined);
		});
	});
	const printerOptions = $derived([
		{ value: '', label: t('fax.box_printer_none') },
		...printers.map((p) => ({ value: p.id, label: p.name })),
		// Until the list is here, and for a printer out of reach
		...(box?.printer_id && !printers.some((p) => p.id === box.printer_id)
			? [{ value: box.printer_id, label: box.printer_name ?? '' }]
			: [])
	]);
	const setsUpPrinters = can('server.config');

	let deleting = $state(false);

	async function remove() {
		const b = box;
		if (!b || automatic) return;
		const ok = await confirm({
			title: t('fax.delete_box_title'),
			message: t('fax.delete_box_confirm', { name: b.name }),
			confirmLabel: t('fax.delete_button'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		deleting = true;
		try {
			await deleteBox(b.id);
			toast.success(t('fax.box_deleted', { name: b.name }));
			ondeleted?.(b);
			onclose();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('fax.action_failed'));
		} finally {
			deleting = false;
		}
	}
</script>

<Sheet
	class="fax-box-sheet"
	title={adding ? t('fax.box_title_new') : t('fax.box_title_edit', { name: box?.name ?? '' })}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy && !deleting}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field
			label={t('fax.box_name')}
			hint={automatic ? t('fax.box_name_follows') : undefined}
			error={form.errors.name}
			required={!automatic}
		>
			{#snippet children(f)}<Input
					{...f}
					class="fax-box-name"
					maxlength={80}
					placeholder={automatic ? (box?.name ?? '') : t('fax.box_name_placeholder')}
					data-autofocus
					bind:value={form.values.name}
				/>{/snippet}
		</Field>

		{#if automatic && box}
			<div class="who">
				<p class="who-label">{t('fax.box_kind')}</p>
				<p class="fax-box-own">
					{box.kind === 'user' ? t('fax.box_own_user') : t('fax.box_own_department')}
				</p>
			</div>
		{:else}
			<p class="who-label" id="fax-box-kind-label">{t('fax.box_kind')}</p>
			<ChoiceList
				class="fax-box-kind"
				labelledby="fax-box-kind-label"
				name="fax-box-kind"
				choices={kindChoices}
				bind:value={form.values.kind}
			/>
			<ShowWhen id="fax-box-department" when={form.values.kind === 'department' && departmentOptions.length > 1}>
				<Field label={t('fax.box_department')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							class="fax-box-department"
							options={departmentOptions}
							bind:value={() => effectiveDepartment, (id) => (form.values.department_id = id)}
						/>{/snippet}
				</Field>
			</ShowWhen>
			<ShowWhen id="fax-box-user" when={form.values.kind === 'user'}>
				<Field label={t('fax.box_person')} error={form.errors.extension_id} width="medium">
					{#snippet children(f)}<Select
							{...f}
							class="fax-box-ext"
							options={extensionOptions}
							bind:value={form.values.extension_id}
						/>{/snippet}
				</Field>
			</ShowWhen>
			<ShowWhen id="fax-box-shared" when={form.values.kind === 'shared'}>
				{#if memberChoices.length}
					<ChoiceList
						class="fax-box-member-list"
						type="checkbox"
						label={t('fax.box_members')}
						choices={memberChoices}
						selected={form.values.members}
						onchange={(id, on) => toggleMember(id, on)}
					/>
				{:else}
					<p class="note">{t('fax.box_members_none')}</p>
				{/if}
			</ShowWhen>
		{/if}

		{#if printerOptions.length > 1 || setsUpPrinters}
			<Field label={t('fax.box_printer')} width="medium">
				{#snippet children(f)}<Select
						{...f}
						class="fax-box-printer"
						options={printerOptions}
						bind:value={form.values.printer_id}
					/>{/snippet}
			</Field>
			{#if setsUpPrinters && printerOptions.length === 1}
				<a class="note" href={link('/admin/settings/mail#fax-printers')}>{t('fax.box_printer_setup')}</a>
			{/if}
		{/if}

		<Disclosure id="fax-box-more" class="fax-box-more" title={t('fax.box_more')} level={3} open={moreSet}>
			<div class="more">
				<Field
					label={t('fax.box_fax_number')}
					hint={t('fax.box_fax_number_hint')}
					error={form.errors.fax_number}
					width="medium"
				>
					{#snippet children(f)}<Input
							{...f}
							class="fax-box-fax-number"
							type="tel"
							placeholder={faxNumberDefault}
							bind:value={form.values.fax_number}
						/>{/snippet}
				</Field>
				<Field label={t('fax.box_mail_to')} hint={t('fax.box_mail_to_hint')}>
					{#snippet children(f)}<Textarea
							{...f}
							class="fax-box-mail"
							rows={2}
							placeholder={t('common.none')}
							bind:value={form.values.mail_to}
						/>{/snippet}
				</Field>
				<Switch
					class="fax-box-mail-members"
					label={t('fax.box_mail_members')}
					bind:checked={form.values.mail_members}
				/>
				<Field
					label={t('fax.box_number')}
					hint={t('fax.box_number_hint')}
					error={form.errors.number}
					width="short"
				>
					{#snippet children(f)}<Input
							{...f}
							class="fax-box-number"
							inputmode="numeric"
							placeholder={t('common.none')}
							bind:value={form.values.number}
						/>{/snippet}
				</Field>
				<Field
					label={t('fax.box_station_id')}
					hint={t('fax.box_station_id_hint')}
					error={form.errors.station_id}
					width="medium"
				>
					{#snippet children(f)}<Input
							{...f}
							class="fax-box-station"
							maxlength={20}
							placeholder={stationDefault}
							bind:value={form.values.station_id}
						/>{/snippet}
				</Field>
				<Field label={t('fax.box_header')} hint={t('fax.box_header_hint')}>
					{#snippet children(f)}<Input
							{...f}
							class="fax-box-header"
							maxlength={50}
							placeholder={headerDefault}
							bind:value={form.values.header}
						/>{/snippet}
				</Field>
			</div>
		</Disclosure>

		{#if automatic && box}
			<p class="note fax-box-stays">
				{box.kind === 'user' ? t('fax.box_stays_user') : t('fax.box_stays_department')}
			</p>
		{/if}
	</form>
	{#snippet footer()}
		{#if box && !automatic}
			<Button
				class="sheet-footer-start fax-box-delete"
				variant="danger-quiet"
				icon={ICONS.delete}
				busy={deleting}
				onclick={() => void remove()}>{t('fax.delete_box_button')}</Button
			>
		{:else}
			<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		{/if}
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{adding ? t('fax.box_add') : t('fax.save')}</Button
		>
	{/snippet}
</Sheet>

<style>
	form {
		display: grid;
		gap: var(--space-4);
	}
	.more {
		display: grid;
		gap: var(--space-4);
		padding-block: var(--space-3);
	}
	.who {
		display: grid;
		gap: 2px;
	}
	.who p {
		margin: 0;
	}
	.who-label {
		margin: 0 0 calc(-1 * var(--space-3));
		font-weight: var(--strong, 500);
	}
	.note {
		margin: 0;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
