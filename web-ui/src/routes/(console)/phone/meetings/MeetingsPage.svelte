<!--
  Meetings (/meetings): the signed-in person's personal room and meetings,
  with New meeting and, from the row menu, open, share the link, show it as a QR code, change,
  mail the invitations, download the calendar file and delete. meeting.view
  adds the meetings of the departments it reaches. server.config sees the
  state of the SFU and the meeting settings at the end. The view is in the
  address (?view=upcoming|mine|department).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import {
		deleteMeeting,
		getPersonalRoom,
		invitationFileURL,
		listMeetings,
		meetingSettings,
		meetingsStatus,
		saveMeetingSettings,
		sendInvitations,
		setUpPersonalRoom,
		type Meeting,
		type Status as SFUStatus
	} from '#lib/api/meetings.ts';
	import { formatDateTime, formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { KIND_KEY, meetingTitle } from '#lib/meetings/meetings.ts';
	import { appPath, link } from '#lib/nav.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import LinkQR from '#lib/meetings/LinkQR.svelte';
	import { canShare, shareLink } from '#lib/meetings/share.ts';
	import Button from '#lib/ui/Button.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import SegmentedFilter from '#lib/ui/SegmentedFilter.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import ValueCopy from '#lib/ui/ValueCopy.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import MeetingSheet from './MeetingSheet.svelte';

	type View = 'upcoming' | 'mine' | 'department';

	const seesDepartment = can('meeting.view');
	const admin = can('server.config');

	const view = $derived.by<View>(() => {
		const v = page.url.searchParams.get('view');
		return v === 'mine' || (v === 'department' && seesDepartment) ? v : 'upcoming';
	});

	let rows = $state.raw<Meeting[]>([]);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const r = await listMeetings({
				scope: view === 'department' ? 'all' : 'mine',
				upcoming: view === 'upcoming',
				limit: 100
			});
			if (gen !== generation) return;
			rows = r.items.filter((m) => m.kind !== 'personal');
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('meetings.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		void view;
		untrack(() => void load());
	});

	let personal = $state.raw<Meeting | null>(null);
	let personalState = $state<'loading' | 'none' | 'ready' | 'error'>('loading');
	async function loadPersonal() {
		try {
			personal = await getPersonalRoom();
			personalState = 'ready';
		} catch (err) {
			personalState = err instanceof ApiError && err.status === 404 ? 'none' : 'error';
		}
	}
	let settingUp = $state(false);
	async function setUp() {
		settingUp = true;
		try {
			personal = await setUpPersonalRoom();
			personalState = 'ready';
			toast.success(t('meetings.personal_ready'));
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('meetings.action_failed'));
		} finally {
			settingUp = false;
		}
	}

	let status = $state.raw<SFUStatus | null>(null);
	$effect(() => {
		untrack(() => {
			void loadPersonal();
			void meetingsStatus()
				.then((s) => (status = s))
				.catch(() => undefined);
		});
	});

	function show(v: View) {
		const base = appPath(page.url.pathname);
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(v === 'upcoming' ? base : `${base}?view=${v}`), { replace: true, reset: false });
	}

	let editing = $state<{ meeting: Meeting | null } | null>(null);

	function saved(m: Meeting) {
		if (m.kind === 'personal') personal = m;
		void load();
	}

	async function share(m: Meeting) {
		const how = await shareLink(meetingTitle(m, t), m.url);
		if (how === 'copied') toast.success(t('meetings.link_copied'));
		if (how === 'failed') toast.error(t('meetings.link_copy_failed'));
	}
	let qr = $state.raw<Meeting | null>(null);

	async function invite(m: Meeting) {
		try {
			const r = await sendInvitations(m.id);
			toast.success(t('meetings.invited_done', { count: r.sent }));
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('meetings.action_failed'));
		}
	}

	async function remove(m: Meeting) {
		const ok = await confirm({
			title: t('meetings.delete_title'),
			message: t('meetings.delete_confirm', { name: m.title }),
			confirmLabel: t('meetings.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteMeeting(m.id);
			toast.success(t('meetings.deleted_done', { name: m.title }));
			void load();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('meetings.action_failed'));
		}
	}

	function when(m: Meeting): string {
		if (m.kind === 'scheduled' && m.starts_at) return formatDateTime(m.starts_at);
		if (m.live_since) return t('meetings.live_since', { time: formatDateTime(m.live_since) });
		return t('meetings.started_now', { time: formatDateTime(m.created_at) });
	}

	const columns = $derived<Column<Meeting>[]>([
		{ id: 'title', label: t('meetings.col_title'), cell: titleCell, primary: true, minWidth: '12rem' },
		{ id: 'when', label: t('meetings.col_when'), cell: whenCell },
		{ id: 'number', label: t('meetings.col_number'), cell: numberCell, class: 'col-nowrap' },
		{ id: 'kind', label: t('meetings.col_kind'), cell: kindCell },
		{ id: 'actions', label: t('meetings.actions'), labelHidden: true, cell: actionsCell, align: 'actions' }
	]);

	/* The settings, for server.config */
	let maxParticipants = $state('');
	let retention = $state('');
	let dialIn = $state('');
	let settingsMsg = $state<{ text: string; tone: 'ok' | 'error' } | null>(null);
	let savingSettings = $state(false);
	/** The settings are read; before that the empty fields are not marked */
	let settingsRead = $state(false);
	const rangeError = (text: string, min: number, max: number) =>
		/^\d+$/.test(text.trim()) && Number(text) >= min && Number(text) <= max
			? ''
			: t('logs.retention_range', { min: formatNumber(min), max: formatNumber(max) });
	const maxError = $derived(rangeError(maxParticipants, 2, 1000));
	const retentionError = $derived(rangeError(retention, 0, 3650));
	$effect(() => {
		if (!admin) return;
		untrack(() => {
			void meetingSettings()
				.then((s) => {
					maxParticipants = String(s.max_participants);
					retention = String(s.recording_retention_days);
					dialIn = s.dial_in_number;
				})
				.catch(() => (settingsMsg = { text: t('meetings.settings_load_failed'), tone: 'error' }))
				.finally(() => (settingsRead = true));
		});
	});
	async function saveSettings(e: SubmitEvent) {
		e.preventDefault();
		if (maxError || retentionError) {
			settingsMsg = { text: t('certs.fix_fields'), tone: 'error' };
			return;
		}
		savingSettings = true;
		settingsMsg = null;
		try {
			await withStepUp(() =>
				saveMeetingSettings({
					max_participants: Number(maxParticipants),
					recording_retention_days: Number(retention),
					dial_in_number: dialIn.trim()
				})
			);
			settingsMsg = { text: t('meetings.settings_saved'), tone: 'ok' };
		} catch (err) {
			const text = failureText(err, t('meetings.action_failed'));
			settingsMsg = text ? { text, tone: 'error' } : null;
		} finally {
			savingSettings = false;
		}
	}

	const sfuTone = $derived(
		status?.sfu === 'ok' ? 'good' : status?.sfu === 'unreachable' ? 'danger' : 'neutral'
	);
	const sfuKey = $derived(
		status?.sfu === 'ok'
			? 'meetings.sfu_ok'
			: status?.sfu === 'unreachable'
				? 'meetings.sfu_unreachable'
				: 'meetings.sfu_off'
	);
</script>

{#snippet titleCell(m: Meeting)}{meetingTitle(m, t)}{#if m.live_since}<span class="cell-sub"
			><Status tone="good" label={t('meetings.live')} /></span
		>{/if}{/snippet}
{#snippet whenCell(m: Meeting)}{when(m)}{/snippet}
{#snippet numberCell(m: Meeting)}<span class="number">{m.number}</span>{/snippet}
{#snippet kindCell(m: Meeting)}{t(KIND_KEY[m.kind])}{/snippet}
{#snippet actionsCell(m: Meeting)}
	<MenuButton kebab label={t('meetings.actions_for', { name: meetingTitle(m, t) })}>
		<MenuItem icon={ICONS.open} onselect={() => window.open(link(`/meet/${m.link}`), '_blank', 'noopener')}
			>{t('meetings.open')}</MenuItem
		>
		<MenuItem icon={canShare() ? 'share' : ICONS.copy} onselect={() => void share(m)}
			>{canShare() ? t('meet.share') : t('meetings.copy_link')}</MenuItem
		>
		<MenuItem icon="qr_code_2" haspopup="dialog" onselect={() => (qr = m)}>{t('meet.show_qr')}</MenuItem>
		<MenuItem class="act-edit" icon={ICONS.edit} onselect={() => (editing = { meeting: m })}
			>{t('meetings.edit_menu')}</MenuItem
		>
		{#if m.kind === 'scheduled'}
			{#if m.invitees.length}
				<MenuItem icon={ICONS.send} onselect={() => void invite(m)}>{t('meetings.invite')}</MenuItem>
			{/if}
			<MenuItem icon={ICONS.download} onselect={() => window.open(invitationFileURL(m.id), '_self')}
				>{t('meetings.download_ics')}</MenuItem
			>
		{/if}
		<MenuDivider />
		<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(m)}
			>{t('meetings.delete_menu')}</MenuItem
		>
	</MenuButton>
{/snippet}

<div class="page page-wide meetings-page">
	<div class="page-head">
		<h1>{t('server.nav.meetings')}</h1>
		<div class="page-actions">
			<Button
				class="new-meeting"
				variant="primary"
				icon={ICONS.add}
				onclick={() => (editing = { meeting: null })}>{t('meetings.new')}</Button
			>
		</div>
	</div>

	{#if status && !status.on}
		<Notice tone="info" message={t('meetings.off_notice')} />
	{:else if status?.sfu === 'unreachable'}
		<Notice tone="warning" message={t('meetings.sfu_unreachable_notice')} />
	{/if}

	<section class="section" aria-labelledby="personal-title">
		<h2 id="personal-title">{t('meetings.personal_heading')}</h2>
		{#if personalState === 'loading'}
			<p class="muted" role="status">{t('meetings.personal_loading')}</p>
		{:else if personalState === 'error'}
			<p class="error">{t('meetings.personal_failed')}</p>
			<Button size="sm" onclick={() => void loadPersonal()}>{t('errors.try_again')}</Button>
		{:else if personalState === 'none' || !personal}
			<p class="muted">{t('meetings.personal_none')}</p>
			<Button class="setup-personal" icon={ICONS.add} busy={settingUp} onclick={() => void setUp()}
				>{t('meetings.personal_setup')}</Button
			>
		{:else}
			<Facts
				label={t('meetings.personal_heading')}
				items={[
					{ label: t('meetings.fact_link'), value: linkFact },
					{ label: t('meetings.fact_number'), value: personal.number },
					{ label: t('meetings.fact_passcode'), value: passcodeFact }
				]}
			/>
			<div class="row-actions">
				<Button
					class="open-personal"
					icon="videocam"
					onclick={() => personal && window.open(link(`/meet/${personal.link}`), '_blank', 'noopener')}
					>{t('meetings.personal_start')}</Button
				>
				<Button icon={ICONS.edit} onclick={() => personal && (editing = { meeting: personal })}
					>{t('meetings.personal_edit')}</Button
				>
				<Button class="personal-qr" icon="qr_code_2" onclick={() => (qr = personal)}
					>{t('meet.show_qr')}</Button
				>
			</div>
		{/if}
	</section>

	<section class="section" aria-labelledby="list-title">
		<h2 id="list-title">{t('meetings.list_heading')}</h2>
		<SegmentedFilter
			class="meeting-view"
			label={t('meetings.view')}
			options={[
				{ value: 'upcoming', label: t('meetings.view_upcoming') },
				{ value: 'mine', label: t('meetings.view_mine') },
				...(seesDepartment ? [{ value: 'department' as View, label: t('meetings.view_department') }] : [])
			]}
			value={view}
			onchange={(v) => show(v)}
		/>
		<Table
			{rows}
			{columns}
			key={(m) => m.id}
			label={t('meetings.list_heading')}
			onrowclick={(m) => (editing = { meeting: m })}
			loading={loading && !rows.length}
			loadingText={t('meetings.loading')}
			error={loadError}
			onretry={() => void load()}
			emptyText={view === 'upcoming' ? t('meetings.empty_upcoming') : t('meetings.empty')}
		/>
	</section>

	{#if admin}
		<section class="section" aria-labelledby="settings-title">
			<h2 id="settings-title">{t('meetings.settings_heading')}</h2>
			{#if status}
				<Facts
					label={t('meetings.settings_heading')}
					items={[
						{ label: t('meetings.fact_sfu'), value: sfuFact },
						{
							label: t('meetings.fact_dial_in'),
							value: !status.dial_in
								? t('meetings.off')
								: status.dial_in_state === 'fence_down'
									? t('meetings.dial_in_fence_down')
									: status.dial_in_state === 'sip_unreachable'
										? t('meetings.dial_in_sip_down')
										: status.dial_in_state === 'bus_unreachable'
											? t('meetings.dial_in_bus_down')
											: t('meetings.on')
						},
						{
							label: t('meetings.fact_recording'),
							value: status.recording ? t('meetings.on') : t('meetings.off')
						},
						{ label: t('meetings.fact_live'), value: String(status.live_meetings) }
					]}
				/>
			{/if}
			<form class="settings" onsubmit={saveSettings}>
				<Field
					label={t('meetings.field_max_participants')}
					effect={t('meetings.max_effect')}
					error={settingsRead ? maxError : ''}
					width="short"
				>
					{#snippet children(f)}<Input
							{...f}
							class="set-max"
							inputmode="numeric"
							bind:value={maxParticipants}
						/>{/snippet}
				</Field>
				<Field
					label={t('meetings.field_retention')}
					hint={t('meetings.field_retention_hint')}
					effect={t('logs.retention_effect')}
					error={settingsRead ? retentionError : ''}
					width="short"
				>
					{#snippet children(f)}<Input
							{...f}
							class="set-retention"
							inputmode="numeric"
							bind:value={retention}
						/>{/snippet}
				</Field>
				<Field
					label={t('meetings.field_dial_in')}
					hint={t('meetings.field_dial_in_hint')}
					effect={t('meetings.applies_now')}
					width="medium"
				>
					{#snippet children(f)}<Input
							{...f}
							class="set-dial-in"
							inputmode="tel"
							bind:value={dialIn}
						/>{/snippet}
				</Field>
				<div class="row-actions">
					<Button class="save-settings" type="submit" busy={savingSettings}
						>{t('meetings.settings_save')}</Button
					>
					<FormStatus message={settingsMsg?.text ?? ''} tone={settingsMsg?.tone ?? 'neutral'} />
				</div>
			</form>
		</section>
	{/if}
</div>

{#snippet linkFact()}{#if personal}<ValueCopy
			value={personal.url}
			mono
			label={t('meetings.fact_link')}
		/>{/if}{/snippet}
{#snippet passcodeFact()}{#if personal?.passcode}<ValueCopy
			value={personal.passcode}
			mono
			label={t('meetings.fact_passcode')}
		/>{:else}{t('meetings.no_passcode')}{/if}{/snippet}
{#snippet sfuFact()}<Status tone={sfuTone} label={t(sfuKey)} />{/snippet}

{#if editing}
	<MeetingSheet meeting={editing.meeting} onclose={() => (editing = null)} onsaved={saved} />
{/if}
<StepUpHost />

{#if qr}<LinkQR url={qr.url} title={meetingTitle(qr, t)} onclose={() => (qr = null)} />{/if}

<style>
	.number {
		font-variant-numeric: tabular-nums;
	}
	.muted {
		color: var(--text-muted);
	}
	.error {
		color: var(--danger);
	}
	.row-actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		align-items: center;
		margin-block-start: var(--space-3);
	}
	.settings {
		margin-block-start: var(--space-3);
	}
	.meetings-page :global(td.col-nowrap) {
		white-space: nowrap;
	}
	.meetings-page :global(.cell-sub) {
		display: block;
	}
</style>
