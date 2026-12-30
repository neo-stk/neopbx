<!--
  Add an extension or change one (the extension list, its page and an
  account's page). The number comes filled in with the next free one of the
  department (GET /api/numbers/free); the person is picked from the
  accounts of the department that have no extension yet; the outbound
  caller ID is one of the department's DIDs or the trunk's main number;
  the DIDs that lead to the extension are ticked here (number.edit), and
  each change of a DID is a PATCH /api/dids/{id} after the extension was
  saved. Outside calls (barring), the emergency caller ID, the ring time
  and whether it is on close the form.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import { getDepartment, type Department, type NamedLine } from '#lib/api/departments.ts';
	import LinesThatCannotHide from '#lib/callrules/LinesThatCannotHide.svelte';
	import {
		OUTBOUND_CALLS,
		SHOW_NUMBER,
		type ShowNumber,
		allDIDs,
		allExtensions,
		createExtension,
		freeNumbers,
		getExtension,
		setDIDDestination,
		updateExtension,
		type DID,
		type Extension,
		type OutboundCalls
	} from '#lib/api/extensions.ts';
	import type { User } from '#lib/api/users.ts';
	import { allUsers, linkable } from '#lib/extensions/accounts.ts';
	import { OUTBOUND_KEY, SHOW_NUMBER_KEY } from '#lib/extensions/labels.ts';
	import { formatNumber, formatWords } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import type { RecordingTranscripts } from '#lib/api/speech.ts';
	import RecordingTranscriptsField from '#lib/speech/RecordingTranscriptsField.svelte';
	import { startDepartments } from '#lib/people/start-department.ts';
	import { StepUpCancelled, withStepUp } from '#lib/people/step-up.svelte.ts';
	import PromptSetField from '#lib/prompts/PromptSetField.svelte';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import { FormError, createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		/** null adds an extension */
		extension: Extension | null;
		departments: readonly Department[];
		/** For a new extension: the account it belongs to (an account's page) */
		account?: Pick<User, 'id' | 'display_name'> | null;
		onclose: () => void;
		onsaved: (x: Extension) => void;
	}

	let { extension, departments, account = null, onclose, onsaved }: Props = $props();

	const adding = untrack(() => extension === null);
	const canPickAccount = can('account.view');
	const canSeeDIDs = can('number.view');
	const canSetDIDs = canWrite('number.edit');

	const mine = $derived(startDepartments('extension.edit', departments));
	const ownerDepartments = $derived(adding ? mine.list : departments);

	const form = createForm({
		initial: untrack(() => ({
			number: extension?.number ?? '',
			name: extension?.name ?? account?.display_name ?? '',
			department_id: extension?.department_id ?? '',
			account_id: extension?.account_id ?? account?.id ?? '',
			outbound_caller_id: extension?.outbound_caller_id ?? '',
			emergency_caller_id: extension?.emergency_caller_id ?? '',
			outbound_calls: (extension?.outbound_calls ?? 'all') as OutboundCalls,
			show_number: (extension?.show_number ?? 'department') as ShowNumber,
			ring_seconds: String(extension?.ring_seconds ?? 0),
			hide_in_phonebook: extension?.hide_in_phonebook ?? false,
			recording_mail: extension?.recording_mail ?? false,
			recording_transcripts: extension?.recording_transcripts ?? ('server' as RecordingTranscripts),
			voicemail_transcripts: extension?.voicemail_transcripts ?? ('server' as RecordingTranscripts),
			prompt_set_id: extension?.prompt_set_id ?? '',
			enabled: extension?.enabled ?? true,
			dids: [] as string[]
		})),
		validate: (v) => ({
			number: /^[1-9]\d{1,7}$/.test(v.number.trim()) ? undefined : t('extensions.number_invalid'),
			name: v.name.trim() ? undefined : t('extensions.name_required'),
			emergency_caller_id:
				!v.emergency_caller_id.trim() || /^\+[1-9]\d{4,14}$/.test(v.emergency_caller_id.trim())
					? undefined
					: t('extensions.e164_invalid'),
			ring_seconds:
				/^\d{1,3}$/.test(v.ring_seconds.trim()) && Number(v.ring_seconds) <= 600
					? undefined
					: t('extensions.ring_invalid')
		}),
		submit: async (v) => {
			const fields = {
				number: v.number.trim(),
				name: v.name.trim(),
				department_id: (v.department_id || (adding ? mine.start || mine.list[0]?.id || '' : '')) || undefined,
				account_id: canPickAccount || adding ? v.account_id : undefined,
				outbound_caller_id: v.outbound_caller_id,
				emergency_caller_id: v.emergency_caller_id.trim(),
				outbound_calls: v.outbound_calls,
				show_number: v.show_number,
				ring_seconds: Number(v.ring_seconds),
				hide_in_phonebook: v.hide_in_phonebook,
				recording_mail: v.recording_mail,
				recording_transcripts: v.recording_transcripts,
				voicemail_transcripts: v.voicemail_transcripts,
				prompt_set_id: v.prompt_set_id,
				enabled: v.enabled
			};
			let saved: Extension;
			try {
				saved = await withStepUp(() =>
					extension ? updateExtension(extension.id, fields) : createExtension(fields)
				);
			} catch (err) {
				if (err instanceof StepUpCancelled) return;
				throw fieldError(err);
			}
			onsaved(saved);
			const failedDIDs = canSetDIDs ? await saveDIDs(saved.id, v.dids) : 0;
			if (failedDIDs) toast.error(t('extensions.dids_failed', { count: formatNumber(failedDIDs) }));
			toast.success(t(adding ? 'extensions.added_done' : 'extensions.saved_done', { number: saved.number }));
			onclose();
		}
	});

	/** The server's refusal on the field it is about */
	function fieldError(err: unknown): unknown {
		if (!(err instanceof ApiError)) return err;
		const field: Record<string, string> = {
			number_invalid: 'number',
			number_taken: 'number',
			number_outside_range: 'number',
			name_invalid: 'name',
			account_has_extension: 'account_id',
			account_not_in_department: 'account_id',
			prompt_set_invalid: 'prompt_set_id'
		};
		const at = err.code ? field[err.code] : undefined;
		return at ? new FormError(err.message, at) : err;
	}

	/* ── What the pickers offer ── */

	let free = $state.raw<string[]>([]);
	let users = $state.raw<User[]>([]);
	let linked = $state.raw<Extension[]>([]);
	let dids = $state.raw<DID[]>([]);

	const effectiveDepartment = $derived(
		form.values.department_id || (adding ? mine.start || mine.list[0]?.id || '' : '')
	);

	// Free numbers of the chosen department; a new extension takes the
	// first one until the person types a number of their own
	let suggested = '';
	$effect(() => {
		const dept = effectiveDepartment;
		if (!dept) return;
		const ctrl = new AbortController();
		freeNumbers(dept, 6, ctrl.signal).then(
			(list) => {
				free = list;
				untrack(() => {
					if (adding && (form.values.number === '' || form.values.number === suggested)) {
						form.values.number = list[0] ?? '';
						suggested = form.values.number;
					}
				});
			},
			() => (free = [])
		);
		return () => ctrl.abort();
	});

	$effect(() => {
		if (!canPickAccount) return;
		const ctrl = new AbortController();
		Promise.all([allUsers('', ctrl.signal), allExtensions({ linked: 'true' }, ctrl.signal)]).then(
			([u, x]) => {
				users = u;
				linked = x;
			},
			() => (users = [])
		);
		return () => ctrl.abort();
	});

	$effect(() => {
		if (!canSeeDIDs) return;
		const ctrl = new AbortController();
		allDIDs(ctrl.signal).then(
			(list) => {
				dids = list;
				const mine = extension ? list.filter((d) => leadsHere(d)).map((d) => d.id) : [];
				untrack(() => form.reset({ ...$state.snapshot(form.values), dids: mine }));
			},
			() => (dids = [])
		);
		return () => ctrl.abort();
	});

	const leadsHere = (d: DID) =>
		!!extension && d.destination?.kind === 'extension' && d.destination.id === extension.id;

	/** Points the ticked DIDs here and the unticked ones that led here at nothing; answers how many failed */
	async function saveDIDs(id: string, ticked: string[]): Promise<number> {
		const changes = departmentDIDs
			.map((d) => ({
				d,
				want: ticked.includes(d.id),
				has: d.destination?.kind === 'extension' && d.destination.id === id
			}))
			.filter((c) => c.want !== c.has && (c.want || c.has));
		const results = await Promise.allSettled(
			changes.map((c) => setDIDDestination(c.d.id, c.want ? id : null))
		);
		return results.filter((r) => r.status === 'rejected').length;
	}

	const departmentDIDs = $derived(dids.filter((d) => d.department_id === effectiveDepartment));

	const departmentOptions = $derived(ownerDepartments.map((d) => ({ value: d.id, label: d.name })));
	const accountOptions = $derived([
		{ value: '', label: t('extensions.no_person') },
		...linkable(users, effectiveDepartment, linked, extension?.id ?? null).map((u) => ({
			value: u.id,
			label: u.display_name === u.username ? u.username : `${u.display_name} (${u.username})`
		})),
		// The linked account stays offered when the list does not have it (another department, no account.view)
		...(extension?.account_id && !users.some((u) => u.id === extension.account_id)
			? [{ value: extension.account_id, label: extension.account_name }]
			: [])
	]);
	const callerOptions = $derived([
		{ value: '', label: t('extensions.caller_id_main') },
		...departmentDIDs.map((d) => ({ value: d.number, label: d.name ? `${d.number} (${d.name})` : d.number })),
		...(form.values.outbound_caller_id &&
		!departmentDIDs.some((d) => d.number === form.values.outbound_caller_id)
			? [{ value: form.values.outbound_caller_id, label: form.values.outbound_caller_id }]
			: [])
	]);
	const outboundOptions = $derived(OUTBOUND_CALLS.map((o) => ({ value: o, label: t(OUTBOUND_KEY[o]) })));
	// The department's default names what it does for the department picked
	const departmentHides = $derived(
		departments.find((d) => d.id === effectiveDepartment)?.hide_number ?? false
	);
	// While the extension hides its number, the lines a hidden call never
	// uses (P161a (5)): its own once saved in this department, else the
	// department's
	let linesThatCannotHide = $state<NamedLine[]>([]);
	$effect(() => {
		const hides =
			form.values.show_number === 'never' || (form.values.show_number === 'department' && departmentHides);
		const department = effectiveDepartment;
		if (!hides || !department) {
			linesThatCannotHide = [];
			return;
		}
		const own = extension && extension.department_id === department;
		const read = own ? getExtension(extension.id) : getDepartment(department);
		let current = true;
		read.then(
			(answer) => {
				if (current) linesThatCannotHide = answer.lines_that_cannot_hide ?? [];
			},
			() => {
				if (current) linesThatCannotHide = [];
			}
		);
		return () => {
			current = false;
		};
	});
	const showNumberOptions = $derived(
		SHOW_NUMBER.map((o) => ({
			value: o,
			label: t(
				o === 'department'
					? departmentHides
						? 'extensions.show_number_department_hidden'
						: 'extensions.show_number_department_shown'
					: SHOW_NUMBER_KEY[o]
			)
		}))
	);
	const didChoices = $derived(
		departmentDIDs.map((d) => ({
			value: d.id,
			title: d.number,
			description: didWhere(d)
		}))
	);

	/** Where a DID leads now, in words */
	function didWhere(d: DID): string {
		if (!d.destination) return t('extensions.did_unassigned');
		if (leadsHere(d)) return t('extensions.did_here');
		return t('extensions.did_elsewhere');
	}

	// Picking a person gives the name the person's name when it is empty or
	// was the previous person's; a name that is no person's (a role) stays,
	// as on the server
	function pickAccount(id: string) {
		form.values.account_id = id;
		const u = users.find((x) => x.id === id);
		const name = form.values.name.trim();
		if (u && (!name || (extension?.account_name && name === extension.account_name.trim())))
			form.values.name = u.display_name;
	}

	// A change of person: what goes with the previous one and what stays
	const changesHands = $derived(
		!adding && !!extension?.account_id && form.values.account_id !== extension.account_id
	);

	const title = $derived(
		adding ? t('extensions.add_title') : t('extensions.edit_title', { number: extension?.number ?? '' })
	);
	const freeHint = $derived(
		free.length
			? t('extensions.number_hint_free', { numbers: formatWords(free.slice(0, 5)) })
			: t('extensions.number_hint')
	);
</script>

<Sheet
	class="extension-sheet"
	{title}
	subtitle={extension?.name}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field label={t('extensions.number')} hint={freeHint} error={form.errors.number} width="short" required>
			{#snippet children(f)}<Input
					{...f}
					inputmode="numeric"
					autocomplete="off"
					data-autofocus
					bind:value={form.values.number}
				/>{/snippet}
		</Field>
		<Field label={t('extensions.name')} hint={t('extensions.name_hint')} error={form.errors.name} required>
			{#snippet children(f)}<Input {...f} autocomplete="off" bind:value={form.values.name} />{/snippet}
		</Field>
		{#if departmentOptions.length > 1}
			<Field label={t('extensions.department')} hint={t('extensions.department_hint')}>
				{#snippet children(f)}<Select
						{...f}
						options={departmentOptions}
						bind:value={() => effectiveDepartment, (id) => (form.values.department_id = id)}
					/>{/snippet}
			</Field>
		{/if}
		{#if canPickAccount}
			<Field
				label={t('extensions.person')}
				hint={changesHands ? t('extensions.person_change_hint') : t('extensions.person_hint')}
				error={form.errors.account_id}
			>
				{#snippet children(f)}<Select
						{...f}
						options={accountOptions}
						value={form.values.account_id}
						onchange={(e) => pickAccount(e.currentTarget.value)}
					/>{/snippet}
			</Field>
		{/if}

		<FormSection title={t('extensions.section_numbers')}>
			{#if canSeeDIDs}
				<Field label={t('extensions.caller_id')} hint={t('extensions.caller_id_hint')}>
					{#snippet children(f)}<Select
							{...f}
							options={callerOptions}
							bind:value={form.values.outbound_caller_id}
						/>{/snippet}
				</Field>
				{#if canSetDIDs}
					{#if didChoices.length}
						<ChoiceList
							class="did-choices"
							type="checkbox"
							label={t('extensions.dids')}
							choices={didChoices}
							bind:selected={form.values.dids}
						/>
						<p class="form-hint">{t('extensions.dids_hint')}</p>
					{:else}
						<p class="form-hint">{t('extensions.dids_none')}</p>
					{/if}
				{/if}
			{:else}
				<Field label={t('extensions.caller_id')} hint={t('extensions.caller_id_e164_hint')}>
					{#snippet children(f)}<Input
							{...f}
							width="medium"
							bind:value={form.values.outbound_caller_id}
						/>{/snippet}
				</Field>
			{/if}
		</FormSection>

		<FormSection title={t('extensions.section_calls')}>
			<Field label={t('extensions.outbound')} hint={t('extensions.outbound_hint')}>
				{#snippet children(f)}<Select
						{...f}
						options={outboundOptions}
						bind:value={form.values.outbound_calls}
					/>{/snippet}
			</Field>
			<Field label={t('extensions.show_number')} hint={t('extensions.show_number_hint')}>
				{#snippet children(f)}<Select
						{...f}
						options={showNumberOptions}
						bind:value={form.values.show_number}
					/>{/snippet}
			</Field>
			<LinesThatCannotHide lines={linesThatCannotHide} />
			<Field
				label={t('extensions.emergency_caller_id')}
				hint={t('extensions.emergency_caller_id_hint')}
				error={form.errors.emergency_caller_id}
				width="medium"
			>
				{#snippet children(f)}<Input
						{...f}
						autocomplete="off"
						bind:value={form.values.emergency_caller_id}
					/>{/snippet}
			</Field>
			<Field
				label={t('extensions.ring_seconds')}
				hint={t('extensions.ring_seconds_hint')}
				error={form.errors.ring_seconds}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						inputmode="numeric"
						bind:value={form.values.ring_seconds}
					/>{/snippet}
			</Field>
			<PromptSetField
				inherits
				department={form.values.department_id}
				error={form.errors.prompt_set_id}
				bind:value={form.values.prompt_set_id}
			/>
			<Switch
				label={t('extensions.hide_in_phonebook')}
				hint={t('extensions.hide_in_phonebook_hint')}
				bind:checked={form.values.hide_in_phonebook}
			/>
			<Switch
				label={t('extensions.recording_mail')}
				hint={t('extensions.recording_mail_hint')}
				bind:checked={form.values.recording_mail}
			/>
			<RecordingTranscriptsField
				bind:value={form.values.recording_transcripts}
				saved={extension?.recording_transcripts ?? null}
			/>
			<RecordingTranscriptsField
				voicemail
				bind:value={form.values.voicemail_transcripts}
				saved={extension?.voicemail_transcripts ?? null}
			/>
			<Switch
				label={t('extensions.enabled')}
				hint={t('extensions.enabled_hint')}
				bind:checked={form.values.enabled}
			/>
		</FormSection>
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{adding ? t('extensions.add') : t('extensions.save')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.form-hint {
		margin: 0;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
