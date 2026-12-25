<!--
  Conference rooms (/conference-rooms, conference.view): the rooms with
  their numbers, whether they ask for a PIN, and how many people are in
  each now. A click opens the room with the people in it. People with
  conference.edit add rooms. docs/conferences.md describes the feature.
-->
<script lang="ts">
	import EntryTabs from '#lib/shell/EntryTabs.svelte';
	import { entryTitle } from '#lib/shell/nav-model.ts';
	import { untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import {
		getConferenceSettings,
		listRooms,
		type ConferenceRoom,
		type ConferenceSettings
	} from '#lib/api/conferences.ts';
	import { allDepartments } from '#lib/api/departments.ts';
	import { extensionChoices, type ExtensionChoice } from '#lib/api/hotdesk.ts';
	import { allItems } from '#lib/api/pages.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { poll } from '#lib/state/live.ts';
	import { reloadOnPush } from '#lib/callfeatures/live.ts';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import ReadOnlyHint from '#lib/ui/ReadOnlyHint.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import { ICONS } from '#lib/util/display.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import LimitsDialog from './LimitsDialog.svelte';
	import RoomSheet from './RoomSheet.svelte';

	const allowed = can('conference.view');
	const canEdit = canWrite('conference.edit');

	let rows = $state.raw<ConferenceRoom[]>([]);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		try {
			const list = await allItems((limit, offset) => listRooms({ limit, offset }));
			if (gen !== generation) return;
			rows = list;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('conferences.list_failed');
			throw err;
		} finally {
			if (gen === generation) loading = false;
		}
	}

	// How many people are in each room changes by itself: the server says
	// when, and the list loads again every 30 s in case a message was lost.
	$effect(() => {
		if (!allowed) return;
		return untrack(() => {
			const stop = poll(load, { every: 30_000 });
			const off = reloadOnPush('conference', load);
			return () => {
				stop();
				off();
			};
		});
	});

	const canLimit = canWrite('server.config');
	let limits = $state.raw<ConferenceSettings | null>(null);
	async function openLimits() {
		try {
			limits = await getConferenceSettings();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('conferences.action_failed'));
		}
	}

	let adding = $state(false);
	let departments = $state.raw<{ value: string; label: string }[]>([]);
	let extensions = $state.raw<ExtensionChoice[]>([]);
	$effect(() => {
		if (!adding) return;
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

	function openRow(r: ConferenceRoom) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`/admin/devices/conferences/${encodeURIComponent(r.id)}`));
	}

	const columns = $derived<Column<ConferenceRoom>[]>([
		{ id: 'number', label: t('conferences.number'), cell: numberCell, class: 'col-nowrap' },
		{ id: 'name', label: t('conferences.name'), cell: nameCell, primary: true, minWidth: '12rem' },
		{ id: 'pin', label: t('conferences.access_col'), cell: pinCell, class: 'col-nowrap' },
		{ id: 'people', label: t('conferences.people_col'), cell: peopleCell, class: 'col-nowrap' }
	]);
</script>

{#snippet numberCell(r: ConferenceRoom)}{r.number}{/snippet}
{#snippet nameCell(r: ConferenceRoom)}{r.name}{/snippet}
{#snippet pinCell(r: ConferenceRoom)}<Status
		tone={r.has_participant_pin ? 'good' : 'neutral'}
		label={r.has_participant_pin ? t('conferences.asks_pin') : t('conferences.open_to_all')}
	/>{/snippet}
{#snippet peopleCell(r: ConferenceRoom)}{#if r.participants}{t(
			pluralKey('conferences.people_one', 'conferences.people_other', r.participants),
			{ count: formatNumber(r.participants) }
		)}{#if r.locked}, {t('conferences.locked_word')}{/if}{:else}<Empty
			word={t('conferences.nobody')}
		/>{/if}{/snippet}

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page page-wide rooms-page">
		<div class="page-head">
			<h1>{entryTitle(session.nav, 'admin', 'devices', t('server.nav.conference_rooms'))}</h1>
			{#if canEdit || canLimit}
				<div class="page-actions">
					{#if canLimit}
						<Button class="room-limits" onclick={() => void openLimits()}
							>{t('settings.fax.limits_title')}</Button
						>
					{/if}
					{#if canEdit}
						<Button class="add-room" variant="primary" icon={ICONS.add} onclick={() => (adding = true)}
							>{t('conferences.add')}</Button
						>
					{/if}
				</div>
			{/if}
		</div>
		<EntryTabs area="admin" entry="devices" />
		<ReadOnlyHint writes={['conference.edit']} />
		<section class="section" aria-labelledby="rooms-title">
			<h2 id="rooms-title" class="sr-only">{t('server.nav.conference_rooms')}</h2>
			<Table
				{rows}
				{columns}
				key={(r) => r.id}
				label={t('server.nav.conference_rooms')}
				onrowclick={openRow}
				loading={loading && !rows.length}
				loadingText={t('conferences.loading')}
				error={loadError}
				onretry={() => void load().catch(() => {})}
				emptyText={canEdit ? t('conferences.empty') : t('conferences.empty_read')}
			/>
		</section>
	</div>

	<StepUpHost />
	{#if limits}
		<LimitsDialog settings={limits} onclose={() => (limits = null)} />
	{/if}
	{#if adding}
		<RoomSheet
			room={null}
			{departments}
			{extensions}
			onclose={() => (adding = false)}
			onsaved={(r) => openRow(r)}
		/>
	{/if}
{/if}

<style>
	.rooms-page :global(td.col-nowrap) {
		white-space: nowrap;
	}
</style>
