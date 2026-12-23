<!--
  A conference room (/conference-rooms/<id>): its settings and the people
  in it now, live, with who speaks. Moderators (conference.moderate, or
  one of the room's moderator extensions) mute and remove people, mute
  everyone, lock the room, call someone in (and again when they did not
  come in), record it where its rule allows that, and end the conference.
  Those who were called and are not in the room stand below the others with
  the state of their call. People
  with conference.edit change and delete the room.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { ApiError } from '#lib/api/client.ts';
	import {
		deleteRoom,
		endRoom,
		getLive,
		getRoom,
		inviteToRoom,
		lockRoom,
		muteParticipant,
		muteRoom,
		recordRoom,
		removeParticipant,
		type Callee,
		type ConferenceLive,
		type ConferenceRoom,
		type Participant
	} from '#lib/api/conferences.ts';
	import { listDepartments } from '#lib/api/departments.ts';
	import { extensionChoices, type ExtensionChoice } from '#lib/api/hotdesk.ts';
	import {
		CALLEE_STATE,
		CALL_OUT_PROBLEM,
		participantState,
		sortParticipants
	} from '#lib/callfeatures/conferences.ts';
	import { formatDateTime, formatNumber, formatWords } from '#lib/i18n/format.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import CutText from '#lib/recordings/CutText.svelte';
	import { failureText } from '#lib/people/step-up.svelte.ts';
	import { setPageTitle } from '#lib/shell/page.svelte.ts';
	import { poll } from '#lib/state/live.ts';
	import { reloadOnPush } from '#lib/callfeatures/live.ts';
	import { canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import DangerZone from '#lib/ui/DangerZone.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import States from '#lib/ui/States.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import RoomSheet from '../RoomSheet.svelte';
	import InviteDialog from './InviteDialog.svelte';

	const id = $derived(page.params.id ?? '');
	const canEdit = canWrite('conference.edit');

	let room = $state.raw<ConferenceRoom | null>(null);
	let live = $state.raw<ConferenceLive | null>(null);
	let notFound = $state(false);
	let loadError = $state<string | null>(null);
	let liveError = $state<string | null>(null);
	let line = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({ message: '', tone: 'neutral' });
	let busy = $state(false);

	async function loadRoom() {
		try {
			room = await getRoom(id);
			loadError = null;
		} catch (err) {
			if (err instanceof ApiError && err.status === 404) notFound = true;
			else loadError = err instanceof Error && err.message ? err.message : t('conferences.room_failed');
		}
	}

	async function loadLive() {
		try {
			live = await getLive(id);
			liveError = null;
		} catch (err) {
			liveError = err instanceof ApiError && err.status === 403 ? err.message : t('conferences.live_failed');
			throw err;
		}
	}

	$effect(() => {
		void id;
		untrack(() => {
			room = null;
			live = null;
			notFound = false;
			void loadRoom();
		});
	});

	// Who is in the room and who speaks changes by itself: the server says
	// when, and the list loads again every 15 s in case a message was lost.
	$effect(() => {
		const room = id;
		return untrack(() => {
			const stop = poll(loadLive, { every: 15_000 });
			const off = reloadOnPush('conference', loadLive, room);
			return () => {
				stop();
				off();
			};
		});
	});

	$effect(() => setPageTitle(room ? room.name : null));

	const moderate = $derived(live?.can_moderate ?? false);
	const people = $derived(sortParticipants(live?.participants ?? []));
	/** Who is in the room, then who was called and is not */
	type Row = { key: string; in: Participant; out?: undefined } | { key: string; in?: undefined; out: Callee };
	const rows = $derived<Row[]>([
		...people.map((p) => ({ key: p.call_id, in: p })),
		...(live?.calling ?? []).map((c) => ({ key: c.call_id, out: c }))
	]);
	const rec = $derived(live?.recording);
	const leftOut = $derived(
		people
			.filter((p) => rec?.left_out.includes(p.call_id))
			.map((p) => p.name || phoneText(p.number))
			.join(', ')
	);

	/** Runs a moderator's action and says near the list that it worked or why not */
	async function act(run: () => Promise<ConferenceLive | unknown>, done: string, failed: string) {
		busy = true;
		try {
			const next = await run();
			if (next && typeof next === 'object' && 'participants' in next) live = next as ConferenceLive;
			line = { message: done, tone: 'ok' };
		} catch (err) {
			line = { message: failureText(err, failed) ?? '', tone: 'error' };
		} finally {
			busy = false;
		}
	}

	async function remove(p: Participant) {
		const ok = await confirm({
			title: t('conferences.remove_title'),
			message: t('conferences.remove_confirm', { name: p.name || p.number }),
			confirmLabel: t('conferences.remove'),
			confirmIcon: 'person_remove',
			danger: true
		});
		if (ok)
			await act(
				() => removeParticipant(id, p.call_id),
				t('conferences.removed_done', { name: p.name || p.number }),
				t('conferences.action_failed')
			);
	}

	function callAgain(c: Callee) {
		const name = c.name || c.number;
		return act(
			async () => {
				await inviteToRoom(
					id,
					c.extension_id ? { extension_id: c.extension_id } : { number: c.number, name: c.name },
					c.role
				);
				await loadLive();
			},
			t('conferences.invited_done', { name }),
			t('conferences.action_failed')
		);
	}

	async function end() {
		const ok = await confirm({
			title: t('conferences.end_title'),
			message: t('conferences.end_confirm'),
			confirmLabel: t('conferences.end'),
			confirmIcon: ICONS.stop,
			danger: true
		});
		if (ok) await act(() => endRoom(id), t('conferences.ended_done'), t('conferences.action_failed'));
	}

	async function removeRoom() {
		if (!room) return;
		const ok = await confirm({
			title: t('conferences.delete_title'),
			message: t('conferences.delete_confirm', { number: room.number, name: room.name }),
			confirmLabel: t('conferences.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteRoom(room.id);
			toast.success(t('conferences.deleted_done', { name: room.name }));
			// eslint-disable-next-line svelte/no-navigation-without-resolve
			void goto(link('/admin/devices/conferences'));
		} catch (err) {
			line = { message: failureText(err, t('conferences.delete_failed')) ?? '', tone: 'error' };
		}
	}

	let editing = $state(false);
	let inviting = $state(false);
	let departments = $state.raw<{ value: string; label: string }[]>([]);
	let extensions = $state.raw<ExtensionChoice[]>([]);
	$effect(() => {
		if ((!editing && !inviting && !room?.call_list.length) || extensions.length) return;
		const ctrl = new AbortController();
		extensionChoices(ctrl.signal).then(
			(list) => (extensions = list),
			() => (extensions = [])
		);
		listDepartments({ limit: 200, offset: 0 }, ctrl.signal).then(
			(p) => (departments = p.items.map((d) => ({ value: String(d.id), label: d.name }))),
			() => (departments = [])
		);
		return () => ctrl.abort();
	});

	const ANNOUNCE_KEY = {
		tones: 'conferences.announce_tones',
		names: 'conferences.announce_names',
		none: 'conferences.announce_none'
	};

	const facts = $derived(
		room
			? [
					{ label: t('conferences.number'), value: room.number },
					{
						label: t('conferences.pins_title'),
						value:
							room.has_participant_pin && room.has_moderator_pin
								? t('conferences.pins_both')
								: room.has_participant_pin
									? t('conferences.pins_participant')
									: room.has_moderator_pin
										? t('conferences.pins_moderator')
										: t('conferences.pins_none')
					},
					{ label: t('conferences.max_participants'), value: formatNumber(room.max_participants) },
					{ label: t('conferences.announce'), value: t(ANNOUNCE_KEY[room.announce]) },
					{
						label: t('conferences.open_times'),
						value:
							room.opens_at || room.closes_at
								? t('conferences.time_range', {
										from: room.opens_at ? formatDateTime(room.opens_at) : t('conferences.no_start'),
										to: room.closes_at ? formatDateTime(room.closes_at) : t('conferences.no_end')
									})
								: '',
						empty: t('conferences.always_open')
					},
					...(room.call_list.length
						? [
								{
									label: t('conferences.call_list_title'),
									value: formatWords(
										room.call_list.map(
											(e) =>
												e.name ||
												phoneText(e.number) ||
												extensions.find((x) => x.id === e.extension_id)?.name ||
												t('callrules.kind_extension')
										)
									)
								}
							]
						: [])
				]
			: []
	);

	const columns = $derived<Column<Row>[]>([
		{ id: 'name', label: t('conferences.col_person'), cell: personCell, primary: true, minWidth: '12rem' },
		{ id: 'role', label: t('conferences.role'), cell: roleCell, class: 'col-nowrap' },
		{ id: 'state', label: t('conferences.col_state'), cell: stateCell, class: 'col-nowrap' },
		{ id: 'joined', label: t('conferences.col_joined'), cell: joinedCell, class: 'col-nowrap' },
		...(moderate
			? [
					{
						id: 'actions',
						label: t('conferences.actions'),
						labelHidden: true,
						cell: actionsCell,
						align: 'actions' as const
					}
				]
			: [])
	]);
</script>

{#snippet personCell(r: Row)}{@const p = r.in ?? r.out}{p.name ||
		phoneText(p.number)}{#if p.name && p.number}<span class="cell-sub">{phoneText(p.number)}</span
		>{/if}{/snippet}
{#snippet roleCell(r: Row)}{(r.in ?? r.out).role === 'moderator'
		? t('conferences.role_moderator')
		: t('conferences.role_participant')}{/snippet}
{#snippet stateCell(r: Row)}{@const s = r.in ? participantState(r.in) : CALLEE_STATE[r.out.state]}<Status
		tone={s.tone}
		label={t(s.key)}
	/>{/snippet}
{#snippet joinedCell(r: Row)}{#if r.in}<Time value={r.in.joined_at} />{/if}{/snippet}
{#snippet actionsCell(r: Row)}
	{#if r.in}{@render personActions(r.in)}{:else}{@render calleeActions(r.out)}{/if}
{/snippet}
{#snippet calleeActions(c: Callee)}
	{#if c.state === 'ringing'}
		<Button
			size="sm"
			disabled={busy}
			onclick={() =>
				void act(
					() => removeParticipant(id, c.call_id),
					t('conferences.stopped_done', { name: c.name || c.number }),
					t('conferences.action_failed')
				)}>{t('conferences.stop_calling')}</Button
		>
	{:else}
		<Button size="sm" disabled={busy} onclick={() => void callAgain(c)}>{t('conferences.call_again')}</Button>
	{/if}
{/snippet}
{#snippet personActions(p: Participant)}
	<MenuButton kebab label={t('conferences.person_actions', { name: p.name || p.number })}>
		{#if p.muted}
			<MenuItem
				icon={ICONS.start}
				disabled={busy}
				onselect={() =>
					void act(
						() => muteParticipant(id, p.call_id, false),
						t('conferences.unmuted_done', { name: p.name || p.number }),
						t('conferences.action_failed')
					)}>{t('conferences.unmute')}</MenuItem
			>
		{:else}
			<MenuItem
				icon="volume_off"
				disabled={busy}
				onselect={() =>
					void act(
						() => muteParticipant(id, p.call_id, true),
						t('conferences.muted_done', { name: p.name || p.number }),
						t('conferences.action_failed')
					)}>{t('conferences.mute')}</MenuItem
			>
		{/if}
		<MenuItem class="act-remove" icon="person_remove" danger onselect={() => void remove(p)}
			>{t('conferences.remove_menu')}</MenuItem
		>
	</MenuButton>
{/snippet}

{#if notFound}
	<div class="page">
		<div class="page-head"><h1>{t('conferences.not_found_title')}</h1></div>
		<p>{t('conferences.not_found')}</p>
	</div>
{:else if loadError}
	<div class="page"><States kind="error" message={loadError} onretry={() => void loadRoom()} /></div>
{:else if !room}
	<div class="page"><States kind="loading" message={t('conferences.room_loading')} /></div>
{:else}
	<div class="page room-page">
		<div class="page-head">
			<h1>{room.name}</h1>
			<div class="page-actions">
				{#if moderate}
					<Button
						class="invite"
						variant="primary"
						icon="group_add"
						disabled={busy}
						onclick={() => (inviting = true)}>{t('conferences.invite_open')}</Button
					>
				{/if}
				{#if canEdit}
					<Button class="edit-room" icon={ICONS.edit} onclick={() => (editing = true)}
						>{t('conferences.edit')}</Button
					>
				{/if}
			</div>
			<p class="page-description">{t('conferences.room_description', { number: room.number })}</p>
		</div>

		<section class="section" aria-labelledby="people-title">
			<h2 id="people-title">{t('conferences.people_title')}</h2>
			{#if live}
				<div class="list-count" aria-live="polite">
					<CountLine
						text={t(pluralKey('conferences.people_one', 'conferences.people_other', people.length))}
						values={{ count: people.length }}
					/>
					{#if live.locked}<Status tone="warning" label={t('conferences.locked_status')} />{/if}
					{#if rec?.recording}<Status tone="danger" label={t('meet.recording_on')} />
					{:else if rec?.announcing}<Status tone="warning" label={t('conferences.announcing_status')} />
					{:else if rec?.halted}<Status tone="warning" label={t('conferences.recording_halted')} />{/if}
				</div>
				{#if rec?.cut}<p class="cut"><CutText cut={rec.cut} why={!rec.halted} /></p>{/if}
				{#if leftOut}<p class="cut">{t('conferences.left_out', { names: leftOut })}</p>{/if}
			{/if}
			{#if moderate && people.length}
				<div class="room-actions">
					<Button
						size="sm"
						icon="volume_off"
						disabled={busy}
						onclick={() =>
							void act(
								() => muteRoom(id, true),
								t('conferences.muted_all_done'),
								t('conferences.action_failed')
							)}>{t('conferences.mute_all')}</Button
					>
					<Button
						size="sm"
						icon={ICONS.start}
						disabled={busy}
						onclick={() =>
							void act(
								() => muteRoom(id, false),
								t('conferences.unmuted_all_done'),
								t('conferences.action_failed')
							)}>{t('conferences.unmute_all')}</Button
					>
					<Button
						size="sm"
						icon={live?.locked ? 'lock_open' : 'lock'}
						disabled={busy}
						onclick={() =>
							void act(
								() => lockRoom(id, !live?.locked),
								live?.locked ? t('conferences.unlocked_done') : t('conferences.locked_done'),
								t('conferences.action_failed')
							)}>{live?.locked ? t('conferences.unlock') : t('conferences.lock')}</Button
					>
					{#if rec?.may_stop}
						<Button
							size="sm"
							disabled={busy}
							onclick={() =>
								void act(
									() => recordRoom(id, 'stop'),
									t('conferences.recording_stopped_done'),
									t('conferences.action_failed')
								)}>{t('meet.record_stop')}</Button
						>
					{:else if rec?.may_start}
						<Button
							size="sm"
							disabled={busy || people.length < 2}
							onclick={() =>
								void act(
									() => recordRoom(id, 'start'),
									t('conferences.recording_started_done'),
									t('conferences.action_failed')
								)}>{rec.halted ? t('conferences.record_again') : t('caller.call.record')}</Button
						>
					{/if}
					<Button
						size="sm"
						variant="danger-quiet"
						icon={ICONS.stop}
						disabled={busy}
						onclick={() => void end()}>{t('conferences.end_open')}</Button
					>
				</div>
			{/if}
			<Table
				{rows}
				{columns}
				key={(r) => r.key}
				label={t('conferences.people_title')}
				loading={!live && !liveError}
				loadingText={t('conferences.live_loading')}
				error={liveError}
				onretry={() => void loadLive().catch(() => {})}
				emptyText={t('conferences.people_empty', { number: room.number })}
			/>
			{#if room.call_out_problem}
				<FormStatus message={t(CALL_OUT_PROBLEM[room.call_out_problem])} tone="error" />
			{/if}
			<FormStatus message={line.message} tone={line.tone} />
		</section>

		<section class="section" aria-labelledby="room-facts-title">
			<h2 id="room-facts-title">{t('conferences.settings_title')}</h2>
			<Facts items={facts} />
		</section>

		{#if canEdit}
			<DangerZone
				title={t('conferences.danger_title')}
				rows={[
					{
						title: t('conferences.delete_row'),
						consequence: t('conferences.delete_consequence'),
						action: t('conferences.delete_open'),
						onclick: () => void removeRoom()
					}
				]}
			/>
		{/if}
	</div>

	{#if editing}
		<RoomSheet
			{room}
			{departments}
			{extensions}
			onclose={() => (editing = false)}
			onsaved={(r) => (room = r)}
		/>
	{/if}
	{#if inviting}
		<InviteDialog
			roomId={room.id}
			{extensions}
			onclose={() => (inviting = false)}
			ondone={(name) => (line = { message: t('conferences.invited_done', { name }), tone: 'ok' })}
		/>
	{/if}
{/if}

<style>
	.list-count {
		margin: 0;
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-3);
		align-items: center;
	}
	.room-actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.cut {
		margin: var(--space-2) 0 0;
		color: var(--text-muted);
	}
	.page > p {
		margin: 0;
	}
	.room-page :global(td.col-nowrap) {
		white-space: nowrap;
	}
</style>
