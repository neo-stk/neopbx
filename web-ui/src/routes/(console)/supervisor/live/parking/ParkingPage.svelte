<!--
  Parking (/parking, parking.view): the calls that wait on the shared
  parking slots, live, and the slots. A person takes a waiting call to
  their own extension (the server checks who may); people with
  parking.edit add, change and delete slots; people with server.config
  change the dial codes and the limit. docs/parking.md describes the
  feature.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments } from '#lib/api/departments.ts';
	import { extensionChoices, type ExtensionChoice } from '#lib/api/hotdesk.ts';
	import { allItems } from '#lib/api/pages.ts';
	import {
		deleteSlot,
		getParkingSettings,
		listSlots,
		retrieveCall,
		type ParkingSettings,
		type ParkSlot
	} from '#lib/api/parking.ts';
	import { partyText, waitingCalls, type Waiting } from '#lib/callfeatures/parking.ts';
	import { formatDuration, formatNumber } from '#lib/i18n/format.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText } from '#lib/people/step-up.svelte.ts';
	import EntryTabs from '#lib/shell/EntryTabs.svelte';
	import { entryTitle } from '#lib/shell/nav-model.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import ReadOnlyHint from '#lib/ui/ReadOnlyHint.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { poll } from '#lib/state/live.ts';
	import { reloadOnPush } from '#lib/callfeatures/live.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { ICONS } from '#lib/util/display.ts';
	import SettingsDialog from './SettingsDialog.svelte';
	import SlotSheet from './SlotSheet.svelte';

	let {
		area,
		entry,
		tabTitleKey = 'server.nav.parking',
		requireEdit = false
	}: { area?: string; entry?: string; tabTitleKey?: string; requireEdit?: boolean } = $props();

	const allowed = $derived(requireEdit ? can('parking.edit') : can('parking.view'));
	const canEdit = canWrite('parking.edit');
	const canConfig = canWrite('server.config');

	let slots = $state.raw<ParkSlot[]>([]);
	let total = $state(0);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let settings = $state.raw<ParkingSettings | null>(null);
	let line = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({ message: '', tone: 'neutral' });
	let generation = 0;

	async function load() {
		const gen = ++generation;
		try {
			const list = await allItems((limit, offset) => listSlots({ limit, offset }));
			if (gen !== generation) return;
			slots = list;
			total = list.length;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('parking.list_failed');
			throw err;
		} finally {
			if (gen === generation) loading = false;
		}
	}

	// The calls that wait change by themselves: the server says when, and
	// the list loads again every 30 s in case a message was lost.
	$effect(() => {
		if (!allowed) return;
		return untrack(() => {
			const stop = poll(load, { every: 30_000 });
			const off = reloadOnPush('parking', load);
			return () => {
				stop();
				off();
			};
		});
	});

	$effect(() => {
		if (!allowed) return;
		const ctrl = new AbortController();
		getParkingSettings(ctrl.signal).then(
			(s) => (settings = s),
			() => (settings = null)
		);
		return () => ctrl.abort();
	});

	// The sheet's choices load once the sheet first opens.
	let editing = $state<ParkSlot | null | undefined>(undefined);
	let departments = $state.raw<{ value: string; label: string }[]>([]);
	let extensions = $state.raw<ExtensionChoice[]>([]);
	$effect(() => {
		if (editing === undefined || extensions.length) return;
		const ctrl = new AbortController();
		extensionChoices(ctrl.signal).then(
			(list) => (extensions = list),
			() => (extensions = [])
		);
		if (can('department.view')) {
			allDepartments(ctrl.signal).then(
				(list) => (departments = list.map((d) => ({ value: String(d.id), label: d.name }))),
				() => (departments = [])
			);
		}
		return () => ctrl.abort();
	});

	let changingSettings = $state(false);

	const waiting = $derived(waitingCalls(slots));

	async function take(w: Waiting) {
		try {
			await retrieveCall(w.slot.id, w.call_id);
			line = { message: t('parking.take_done', { name: partyText(w.party) }), tone: 'ok' };
		} catch (err) {
			line = { message: failureText(err, t('parking.take_failed')) ?? '', tone: 'error' };
		}
	}

	async function remove(s: ParkSlot) {
		const ok = await confirm({
			title: t('parking.delete_title'),
			message: t('parking.delete_confirm', { number: s.number, name: s.name }),
			confirmLabel: t('parking.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteSlot(s.id);
			toast.success(t('parking.deleted_done', { name: s.name }));
			void load().catch(() => {});
		} catch (err) {
			line = { message: failureText(err, t('parking.delete_failed')) ?? '', tone: 'error' };
		}
	}

	const waitingColumns = $derived<Column<Waiting>[]>([
		{ id: 'party', label: t('parking.col_party'), cell: partyCell, primary: true, minWidth: '12rem' },
		{ id: 'slot', label: t('parking.col_slot'), cell: slotCell, class: 'col-nowrap' },
		{ id: 'parker', label: t('parking.col_parker'), cell: parkerCell, minWidth: '10rem' },
		{ id: 'since', label: t('parking.col_since'), cell: sinceCell, class: 'col-nowrap' },
		{ id: 'back', label: t('parking.col_back'), cell: backCell, class: 'col-nowrap' },
		{ id: 'take', label: t('parking.col_take'), labelHidden: true, cell: takeCell, align: 'actions' }
	]);

	const slotColumns = $derived<Column<ParkSlot>[]>([
		{ id: 'number', label: t('parking.number'), cell: numberCell, primary: true, class: 'col-nowrap' },
		{ id: 'name', label: t('parking.name'), cell: nameCell, minWidth: '10rem' },
		{ id: 'timeout', label: t('parking.timeout_col'), cell: timeoutCell, class: 'col-nowrap' },
		{ id: 'capacity', label: t('parking.capacity_col'), cell: capacityCell, align: 'num' },
		{ id: 'calls', label: t('parking.calls_col'), cell: callsCell, class: 'col-nowrap' },
		...(canEdit
			? [
					{
						id: 'actions',
						label: t('parking.actions'),
						labelHidden: true,
						cell: actionsCell,
						align: 'actions' as const
					}
				]
			: [])
	]);

	const settingFacts = $derived(
		settings
			? [
					{ label: t('parking.park_code'), value: settings.park_code, empty: t('parking.code_off') },
					{ label: t('parking.retrieve_code'), value: settings.retrieve_code, empty: t('parking.code_off') },
					{
						label: t('parking.max_parked'),
						value: settings.max_parked_calls ? formatNumber(settings.max_parked_calls) : t('parking.no_limit')
					}
				]
			: []
	);
</script>

{#snippet partyCell(w: Waiting)}{partyText(w.party)}{/snippet}
{#snippet slotCell(w: Waiting)}{t('parking.slot_text', {
		number: w.slot.number,
		name: w.slot.name
	})}{/snippet}
{#snippet parkerCell(w: Waiting)}{#if partyText(w.parker)}{partyText(w.parker)}{:else}<Empty />{/if}{/snippet}
{#snippet sinceCell(w: Waiting)}<Time value={w.parked_at} />{/snippet}
{#snippet backCell(w: Waiting)}<Time value={w.returns_at} kind="time" relative={false} />{/snippet}
{#snippet takeCell(w: Waiting)}
	<Button
		size="sm"
		icon={ICONS.open}
		onclick={() => void take(w)}
		aria-label={t('parking.take_label', { name: partyText(w.party) })}>{t('parking.take')}</Button
	>
{/snippet}
{#snippet numberCell(s: ParkSlot)}{s.number}{/snippet}
{#snippet nameCell(s: ParkSlot)}{s.name}{/snippet}
{#snippet timeoutCell(s: ParkSlot)}{formatDuration(s.timeout_seconds)}{/snippet}
{#snippet capacityCell(s: ParkSlot)}{formatNumber(s.capacity)}{/snippet}
{#snippet callsCell(s: ParkSlot)}{#if s.calls.length}{t(
			pluralKey('parking.waiting_one', 'parking.waiting_other', s.calls.length),
			{ count: formatNumber(s.calls.length) }
		)}{:else}<Empty word={t('parking.free')} />{/if}{/snippet}
{#snippet actionsCell(s: ParkSlot)}
	<MenuButton kebab label={t('parking.slot_actions', { name: s.name })}>
		<MenuItem icon={ICONS.edit} onselect={() => (editing = s)}>{t('parking.edit')}</MenuItem>
		<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(s)}
			>{t('parking.delete_menu')}</MenuItem
		>
	</MenuButton>
{/snippet}

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide parking-page">
		<div class="page-head">
			<h1>{area && entry ? entryTitle(session.nav, area, entry, t(tabTitleKey)) : t(tabTitleKey)}</h1>
			{#if canEdit}
				<div class="page-actions">
					<Button class="add-slot" variant="primary" icon={ICONS.add} onclick={() => (editing = null)}
						>{t('parking.add')}</Button
					>
				</div>
			{/if}
		</div>
		{#if area && entry}<EntryTabs {area} {entry} />{/if}
		<ReadOnlyHint writes={['parking.edit']} />

		<section class="section" aria-labelledby="waiting-title">
			<h2 id="waiting-title">{t('parking.waiting_title')}</h2>
			<Table
				rows={waiting}
				columns={waitingColumns}
				key={(w) => w.call_id}
				label={t('parking.waiting_title')}
				loading={loading && !slots.length}
				loadingText={t('parking.loading')}
				error={loadError}
				onretry={() => void load().catch(() => {})}
				emptyText={t('parking.waiting_empty')}
			/>
			<FormStatus message={line.message} tone={line.tone} />
		</section>

		<section class="section" aria-labelledby="slots-title">
			<h2 id="slots-title">{t('parking.slots_title')}</h2>
			{#if !loading && !loadError}
				<div class="list-count" aria-live="polite">
					<CountLine
						text={t(pluralKey('parking.count_one', 'parking.count_other', total))}
						values={{ count: total }}
					/>
				</div>
			{/if}
			<Table
				rows={slots}
				columns={slotColumns}
				key={(s) => s.id}
				label={t('parking.slots_title')}
				loading={loading && !slots.length}
				loadingText={t('parking.loading')}
				error={loadError}
				onretry={() => void load().catch(() => {})}
				emptyText={canEdit ? t('parking.empty') : t('parking.empty_read')}
			/>
		</section>

		{#if settings}
			<section class="section" aria-labelledby="codes-title">
				<div class="section-head">
					<h2 id="codes-title">{t('parking.settings_title')}</h2>
					{#if canConfig}
						<Button class="change-settings" icon={ICONS.edit} onclick={() => (changingSettings = true)}
							>{t('parking.settings_change')}</Button
						>
					{/if}
				</div>
				<p class="note">{t('parking.settings_note')}</p>
				<Facts items={settingFacts} />
			</section>
		{/if}
	</div>

	{#if editing !== undefined}
		<SlotSheet
			slot={editing}
			{departments}
			{extensions}
			onclose={() => (editing = undefined)}
			onsaved={() => void load().catch(() => {})}
		/>
	{/if}
	{#if changingSettings && settings}
		<SettingsDialog {settings} onclose={() => (changingSettings = false)} onsaved={(s) => (settings = s)} />
	{/if}
	<StepUpHost />
{/if}

<style>
	.list-count,
	.note {
		margin: 0;
	}
	.note {
		color: var(--text-muted);
		max-width: var(--measure);
	}
	.parking-page :global(td.col-nowrap),
	.parking-page :global(th.col-nowrap) {
		white-space: nowrap;
	}
</style>
