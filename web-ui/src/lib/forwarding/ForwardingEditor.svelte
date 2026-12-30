<!--
  Status and forwarding of one extension: the status, the rules per
  status, the exceptions and the status schedule. Both pages use it: My
  status (/status) for one's own extension, and /statuses/<id> for an
  admin. writable comes from the page: one's own extension always, another
  one with forwarding.edit or extension.edit; statusWritable is the same for
  the status alone, with status.edit. The server decides anyway, and a 403 is
  said where it happened.
-->
<script lang="ts">
	import { ApiError } from '#lib/api/client.ts';
	import {
		STATUSES,
		createScheduleEntry,
		deleteException,
		deleteScheduleEntry,
		getForwarding,
		getStatus,
		getStatusNames,
		listExceptions,
		listFeatureCodes,
		listSchedule,
		type ExtensionStatus,
		type FeatureCode,
		type ForwardException,
		type Forwarding,
		type StatusNames,
		type StatusScheduleEntry,
		type StatusValue
	} from '#lib/api/forwarding.ts';
	import type { DestinationOption } from '#lib/api/trunks.ts';
	import { KIND_KEY } from '#lib/callrules/callrules.ts';
	import { formatWeekday } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { forwardingChanged } from '#lib/webcaller/forwards.svelte.ts';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import Table from '#lib/ui/Table.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import CallForwards from './CallForwards.svelte';
	import ExceptionSheet from './ExceptionSheet.svelte';
	import ForwardingForm from './ForwardingForm.svelte';
	import StatusSection from './StatusSection.svelte';
	import {
		TARGET_KEY,
		WEEKDAYS,
		WHEN_KEY,
		daysText,
		statusCodes,
		statusLabel,
		validClock
	} from './forwarding.ts';
	import { placeKinds, ruleTargets } from '#lib/forwarding/targets.ts';

	interface Props {
		extensionId: string;
		writable: boolean;
		/** Whether the status itself may be set, when that differs from the rest */
		statusWritable?: boolean;
		/** Called with the status once it is loaded, for the page's heading */
		onstatus?: (s: ExtensionStatus) => void;
	}

	let { extensionId, writable, statusWritable = writable, onstatus }: Props = $props();

	let status = $state.raw<ExtensionStatus | null>(null);
	let forwarding = $state.raw<Forwarding | null>(null);
	let exceptions = $state.raw<ForwardException[]>([]);
	let schedule = $state.raw<StatusScheduleEntry[]>([]);
	let codes = $state.raw<FeatureCode[]>([]);
	let serverNames = $state.raw<StatusNames>({ custom_1: '', custom_2: '' });
	/** The kinds of places a rule may name, and the ones the exceptions do name */
	let places = $state.raw<string[]>([]);
	let placeNames = $state.raw(new Map<string, DestinationOption>());
	const source = $derived(ruleTargets(extensionId));
	let loadError = $state<string | null>(null);
	let listsError = $state<string | null>(null);
	let listsLoading = $state(true);

	const message = (err: unknown, fallback: string) =>
		err instanceof Error && err.message ? err.message : fallback;

	async function load() {
		loadError = null;
		try {
			const [s, f] = await Promise.all([
				// Whoever may not see what the person does still manages the rules
				getStatus(extensionId).catch((err: unknown) => {
					if (err instanceof ApiError && err.status === 403) return null;
					throw err;
				}),
				getForwarding(extensionId)
			]);
			status = s;
			forwarding = f;
			if (s) onstatus?.(s);
		} catch (err) {
			loadError = message(err, t('forwarding.load_failed'));
		}
		void loadLists();
		getStatusNames().then(
			(n) => (serverNames = n),
			() => {}
		);
		listFeatureCodes().then(
			(c) => (codes = c),
			() => (codes = [])
		);
		if (writable)
			placeKinds(source).then(
				(kinds) => (places = kinds),
				() => {}
			);
	}

	/** The names of the places the exceptions send calls to */
	async function loadNames(list: readonly ForwardException[]) {
		const refs = [
			...new Set(
				list
					.map((x) => x.destination)
					.filter((d) => d.id && d.kind !== 'external_number')
					.map((d) => `${d.kind}:${d.id}`)
			)
		];
		const found: DestinationOption[] = [];
		for (let i = 0; i < refs.length; i += 50)
			found.push(...(await source({ ref: refs.slice(i, i + 50), limit: 50, offset: 0 })).items);
		placeNames = new Map(found.map((o) => [`${o.kind}:${o.id}`, o]));
	}

	async function loadLists() {
		listsLoading = true;
		try {
			[exceptions, schedule] = await Promise.all([listExceptions(extensionId), listSchedule(extensionId)]);
			listsError = null;
			loadNames(exceptions).catch(() => {});
		} catch (err) {
			listsError = message(err, t('forwarding.load_failed'));
		} finally {
			listsLoading = false;
		}
	}

	$effect(() => {
		void extensionId;
		void load();
	});

	// The call forwards alone: the form below keeps the version it was loaded at
	function takeForwards(f: Forwarding) {
		if (forwarding) forwarding = { ...forwarding, forwards: f.forwards };
	}
	// Saved on the version the page has, so the form goes on from the new one
	function takeSaved(f: Forwarding) {
		if (forwarding)
			forwarding = {
				...forwarding,
				forwards: f.forwards,
				forwarded_caller: f.forwarded_caller,
				phone_forwards_outside: f.phone_forwards_outside,
				phones_forward_outside: f.phones_forward_outside,
				lines_with_own_number: f.lines_with_own_number,
				updated_at: f.updated_at
			};
	}
	// Changed by dial code or on another device
	$effect(() =>
		onConsoleEvents((ev) => {
			if (forwardingChanged(ev, extensionId)) getForwarding(extensionId).then(takeForwards, () => {});
		})
	);

	const names = $derived<StatusNames>({
		custom_1: forwarding?.custom_1_name || serverNames.custom_1,
		custom_2: forwarding?.custom_2_name || serverNames.custom_2
	});
	const label = (s: StatusValue) => statusLabel(s, names, t);
	const byCode = $derived(statusCodes(codes));
	function destinationText({ destination: d }: ForwardException): string {
		if (d.kind === 'external_number') return d.id;
		if (d.kind === 'my_mobile') return t(TARGET_KEY.my_mobile);
		const p = placeNames.get(`${d.kind}:${d.id}`);
		if (d.kind === 'extension' || d.kind === 'voicemail') {
			if (p) return t('forwarding.extension_option', { number: p.number, name: p.name });
			return d.kind === 'extension' ? d.id : t('forwarding.box_unknown');
		}
		if (!p) return t(KIND_KEY[d.kind] ?? 'ivr.target_unknown');
		const kind = t(KIND_KEY[p.kind] ?? 'ivr.target_unknown');
		return p.number
			? t('callrules.dest_option', { kind, number: p.number, name: p.name })
			: `${kind} ${p.name}`;
	}
	const dayName = (iso: number) => formatWeekday(iso % 7, { short: true, words: true });

	/* ── Exceptions ── */

	let editing = $state<{ exception: ForwardException | null } | null>(null);

	async function removeException(x: ForwardException) {
		const ok = await confirm({
			title: t('forwarding.exception_delete_title'),
			message: t('forwarding.exception_delete_confirm', { name: x.name || x.caller_pattern || '*' }),
			confirmLabel: t('forwarding.exception_delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteException(extensionId, x.id);
			toast.success(t('forwarding.exception_deleted'));
			void loadLists();
		} catch (err) {
			toast.error(message(err, t('forwarding.action_failed')));
		}
	}

	const exceptionColumns = $derived<Column<ForwardException>[]>([
		{
			id: 'name',
			label: t('forwarding.col_exception'),
			cell: exceptionName,
			primary: true,
			minWidth: '10rem'
		},
		{ id: 'when', label: t('forwarding.col_when'), cell: exceptionWhen },
		{ id: 'to', label: t('forwarding.col_to'), cell: exceptionTo },
		...(writable
			? [
					{
						id: 'actions',
						label: t('forwarding.actions'),
						labelHidden: true,
						cell: exceptionActions,
						align: 'actions' as const
					}
				]
			: [])
	]);

	/* ── Schedule ── */

	let adding = $state(false);
	let entryDays = $state<number[]>([1, 2, 3, 4, 5]);
	let entryTime = $state('12:00');
	let entryStatus = $state<StatusValue>('custom_1');
	let entryError = $state('');
	let entryBusy = $state(false);

	async function addEntry() {
		if (!validClock(entryTime)) {
			entryError = t('forwarding.time_invalid');
			return;
		}
		entryBusy = true;
		try {
			await createScheduleEntry(extensionId, { days: entryDays, time: entryTime, status: entryStatus });
			adding = false;
			toast.success(t('forwarding.schedule_added'));
			void loadLists();
		} catch (err) {
			entryError = message(err, t('forwarding.action_failed'));
		} finally {
			entryBusy = false;
		}
	}

	async function removeEntry(e: StatusScheduleEntry) {
		const ok = await confirm({
			title: t('forwarding.schedule_delete_title'),
			message: t('forwarding.schedule_delete_confirm', { time: e.time, status: label(e.status) }),
			confirmLabel: t('forwarding.schedule_delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteScheduleEntry(extensionId, e.id);
			toast.success(t('forwarding.schedule_deleted'));
			void loadLists();
		} catch (err) {
			toast.error(message(err, t('forwarding.action_failed')));
		}
	}

	const scheduleColumns = $derived<Column<StatusScheduleEntry>[]>([
		{ id: 'time', label: t('forwarding.col_time'), cell: entryTimeCell, primary: true },
		{ id: 'days', label: t('forwarding.col_days'), cell: entryDaysCell },
		{ id: 'status', label: t('forwarding.col_status'), cell: entryStatusCell },
		...(writable
			? [
					{
						id: 'actions',
						label: t('forwarding.actions'),
						labelHidden: true,
						cell: entryActions,
						align: 'actions' as const
					}
				]
			: [])
	]);
	const statusOptions = $derived(STATUSES.map((s) => ({ value: s, label: label(s) })));
	const uid = $props.id();
</script>

{#snippet exceptionName(x: ForwardException)}{x.name || t('forwarding.exception_unnamed')}
	<span class="cell-sub"
		>{x.caller_pattern
			? t('forwarding.callers_line', { pattern: x.caller_pattern })
			: t('forwarding.all_callers_short')}</span
	>{/snippet}
{#snippet exceptionWhen(x: ForwardException)}{#if x.hours.when}{t(
			WHEN_KEY[x.hours.when]
		)}{:else if x.hours.from}{t('forwarding.days_hours', {
			days: daysText(x.hours.days, t, dayName),
			from: x.hours.from,
			to: x.hours.to
		})}{:else}{daysText(x.hours.days, t, dayName)}{/if}{#if x.hours.skip_holidays}<span class="cell-sub"
			>{t('forwarding.skip_holidays')}</span
		>{/if}{#if x.did}<span class="cell-sub">{t('forwarding.did_line', { number: x.did })}</span
		>{/if}{/snippet}
{#snippet exceptionTo(x: ForwardException)}{destinationText(x)}{#if x.rebound}<span class="cell-sub"
			>{t('forwarding.rebound')}</span
		>{/if}{/snippet}
{#snippet exceptionActions(x: ForwardException)}
	<MenuButton kebab label={t('forwarding.actions_for', { name: x.name || x.caller_pattern || '*' })}>
		<MenuItem icon={ICONS.edit} onselect={() => (editing = { exception: x })}
			>{t('forwarding.exception_edit')}</MenuItem
		>
		<MenuItem icon={ICONS.delete} danger onselect={() => void removeException(x)}
			>{t('forwarding.exception_delete_menu')}</MenuItem
		>
	</MenuButton>
{/snippet}
{#snippet entryTimeCell(e: StatusScheduleEntry)}{e.time}{/snippet}
{#snippet entryDaysCell(e: StatusScheduleEntry)}{daysText(e.days, t, dayName)}{/snippet}
{#snippet entryStatusCell(e: StatusScheduleEntry)}{label(e.status)}{/snippet}
{#snippet entryActions(e: StatusScheduleEntry)}
	<MenuButton kebab label={t('forwarding.actions_for', { name: e.time })}>
		<MenuItem icon={ICONS.delete} danger onselect={() => void removeEntry(e)}
			>{t('forwarding.schedule_delete_menu')}</MenuItem
		>
	</MenuButton>
{/snippet}

{#if loadError}
	<States kind="error" message={loadError} onretry={() => void load()} />
{:else if !forwarding}
	<States kind="loading" message={t('forwarding.loading')} />
{:else}
	{#if status || statusWritable}
		<StatusSection
			{extensionId}
			{status}
			{names}
			codes={byCode}
			writable={statusWritable}
			onchanged={(s) => {
				if (!status) return;
				status = s;
				onstatus?.(s);
			}}
		/>
	{/if}

	{#key forwarding.extension_id}
		<CallForwards {forwarding} {codes} {writable} onchanged={takeSaved} />
		<ForwardingForm
			{forwarding}
			{serverNames}
			{source}
			{places}
			{writable}
			onsaved={(f) => (forwarding = f)}
		/>
	{/key}

	<section class="section lists" aria-labelledby="{uid}-exc">
		<div class="section-head">
			<h2 id="{uid}-exc">{t('forwarding.exceptions_title')}</h2>
			{#if writable}
				<Button class="add-exception" icon={ICONS.add} onclick={() => (editing = { exception: null })}
					>{t('forwarding.exception_add')}</Button
				>
			{/if}
		</div>
		<p class="section-note">{t('forwarding.exceptions_note')}</p>
		<Table
			rows={exceptions}
			columns={exceptionColumns}
			key={(x) => x.id}
			label={t('forwarding.exceptions_title')}
			loading={listsLoading && !exceptions.length}
			loadingText={t('forwarding.loading')}
			error={listsError}
			onretry={() => void loadLists()}
			emptyText={t('forwarding.exceptions_empty')}
		/>
	</section>

	<section class="section" aria-labelledby="{uid}-sch">
		<div class="section-head">
			<h2 id="{uid}-sch">{t('forwarding.schedule_title')}</h2>
			{#if writable}
				<Button
					class="add-schedule"
					icon={ICONS.add}
					onclick={() => {
						entryError = '';
						adding = true;
					}}>{t('forwarding.schedule_add')}</Button
				>
			{/if}
		</div>
		<p class="section-note">{t('forwarding.schedule_note')}</p>
		<Table
			rows={schedule}
			columns={scheduleColumns}
			key={(e) => e.id}
			label={t('forwarding.schedule_title')}
			loading={listsLoading && !schedule.length}
			loadingText={t('forwarding.loading')}
			error={listsError}
			onretry={() => void loadLists()}
			emptyText={t('forwarding.schedule_empty')}
		/>
	</section>

	{#if editing}
		<ExceptionSheet
			{extensionId}
			exception={editing.exception}
			officeHours={forwarding.has_office_hours}
			{source}
			{places}
			onclose={() => (editing = null)}
			onsaved={() => {
				toast.success(t('forwarding.exception_saved'));
				void loadLists();
			}}
		/>
	{/if}

	{#if adding}
		<Dialog title={t('forwarding.schedule_add_title')} onclose={() => (adding = false)}>
			<form
				id="{uid}-entry"
				class="entry-form"
				onsubmit={(e) => (e.preventDefault(), void addEntry())}
				novalidate
			>
				<fieldset class="days">
					<legend>{t('forwarding.col_days')}</legend>
					{#each WEEKDAYS as d (d)}
						<Checkbox
							inline
							label={dayName(d)}
							checked={entryDays.includes(d)}
							onchange={(e) =>
								(entryDays = e.currentTarget.checked
									? [...entryDays, d].sort((a, b) => a - b)
									: entryDays.filter((x) => x !== d))}
						/>
					{/each}
				</fieldset>
				<Field label={t('forwarding.col_time')} error={entryError} width="short">
					{#snippet children(f)}<Input
							{...f}
							class="entry-time"
							type="time"
							bind:value={entryTime}
						/>{/snippet}
				</Field>
				<Field label={t('forwarding.col_status')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							class="entry-status"
							options={statusOptions}
							bind:value={entryStatus}
						/>{/snippet}
				</Field>
			</form>
			{#snippet footer()}
				<Button onclick={() => (adding = false)}>{t('common.cancel')}</Button>
				<Button variant="primary" type="submit" form="{uid}-entry" busy={entryBusy}
					>{t('forwarding.schedule_add')}</Button
				>
			{/snippet}
		</Dialog>
	{/if}
{/if}

<style>
	.section-head {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-3);
		margin-block-end: var(--space-2);
	}
	.section-head h2 {
		margin: 0;
		font-size: var(--text-md);
	}
	.section-note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		max-width: var(--measure);
	}
	.lists :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.entry-form {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	.days {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2) var(--space-4);
		margin: 0;
		padding: 0;
		border: 0;
	}
	.days legend {
		padding: 0;
		margin-block-end: var(--space-2);
		font-weight: var(--strong);
	}
</style>
