<!--
  The meeting page (/meet/<link>): what guests and colleagues open from a
  meeting's link. Before joining it shows the meeting and a device check
  (PreJoin), then the lobby while an organiser lets the person in, then
  the meeting: the participants' cameras and screens in a grid or with the
  one speaking large, or what the meeting looks at together (SharedPage), the controls (microphone, camera, screen, hand, chat,
  people, leave; a menu with one's own audio, video and view, and for
  organisers lock, recording, calling a phone and ending for everybody), the
  people and chat panels and the captions line.
  docs/meetings.md describes it.
-->
<script lang="ts">
	import { onDestroy, onMount, untrack } from 'svelte';
	import { MediaQuery } from 'svelte/reactivity';
	import { page } from '$app/state';
	import { MAX_FILE } from '#lib/api/meetings.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { browserDeps } from '#lib/meetings/browser.ts';
	import ConnectionStats from '#lib/meetings/ConnectionStats.svelte';
	import LinkQR from '#lib/meetings/LinkQR.svelte';
	import MediaSettings from '#lib/meetings/MediaSettings.svelte';
	import { readMedia, type MediaPrefs } from '#lib/meetings/media.ts';
	import { BLUR_KEY } from '#lib/meetings/meetings.ts';
	import { canShare, shareLink } from '#lib/meetings/share.ts';
	import { TILE_GAP, tileWidth } from '#lib/meetings/tiles.ts';
	import TalkPanel from '#lib/meetings/TalkPanel.svelte';
	import PeoplePanel from '#lib/meetings/PeoplePanel.svelte';
	import PreJoin from '#lib/meetings/PreJoin.svelte';
	import SharedPage from '#lib/meetings/SharedPage.svelte';
	import Tile from '#lib/meetings/Tile.svelte';
	import { MeetingSession, type MediaChoice } from '#lib/meetings/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import SegmentedFilter from '#lib/ui/SegmentedFilter.svelte';
	import Status from '#lib/ui/Status.svelte';
	import { confirm, prompt } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';

	const session = new MeetingSession(page.params.link ?? '', browserDeps());

	onMount(() => {
		void session.load();
		// The browser meeting tests read the session as the call tests read the softphone
		if (__NEOPBX_KIT__) (window as unknown as { neopbxMeeting?: unknown }).neopbxMeeting = session;
		const gone = () => session.dispose();
		window.addEventListener('pagehide', gone);
		return () => window.removeEventListener('pagehide', gone);
	});
	onDestroy(() => session.dispose());

	function join(name: string, passcode: string, media: MediaChoice) {
		void session.join(name, passcode, media);
	}

	const UNAVAILABLE_KEY = {
		not_found: 'meet.not_found',
		closed: 'meet.closed',
		off: 'meet.off',
		error: 'meet.load_failed'
	} as const;
	const ENDED_KEY = {
		left: 'meet.ended_left',
		removed: 'meet.ended_removed',
		denied: 'meet.ended_denied',
		ended: 'meet.ended_ended',
		network: 'meet.ended_network',
		other: 'meet.ended_other'
	} as const;

	const RECORDING_FAILED_KEY = {
		disk_full: 'meet.recording_failed_disk_full',
		not_writable: 'meet.recording_failed_not_writable',
		drive_away: 'meet.recording_failed_drive_away',
		callers_untold: 'meet.recording_failed_callers_untold',
		unknown: 'meet.recording_failed_unknown'
	} as const;
	const recordingProblem = $derived(session.meeting?.recording_problem || null);

	const tiles = $derived(session.tiles);
	// The document or whiteboard everybody looks at, or a shared screen: what came last is large
	const shown = $derived(session.shared.now);
	const screens = $derived(
		tiles
			.filter((p) => p.screenOn)
			.map((p) => p.identity)
			.join()
	);
	let latest = $state<'shown' | 'screen'>('shown');
	$effect(() => {
		if (shown?.id) latest = 'shown';
	});
	$effect(() => {
		if (screens) latest = 'screen';
	});
	const showsPage = $derived(!!shown && !(screens && latest === 'screen'));
	// Whom an organiser shows large; else a screen shared over a document, or the speaker layout's
	// first tile: a shared screen, or who spoke last
	const big = $derived(
		showsPage
			? null
			: session.layout === 'speaker' || tiles[0]?.spotlight
				? (tiles[0] ?? null)
				: shown
					? (tiles.find((p) => p.screenOn) ?? null)
					: null
	);
	const rest = $derived(big ? tiles.filter((p) => p.identity !== big.identity) : tiles);

	// The room the tiles have, which they fill
	let width = $state(0);
	let height = $state(0);
	const tile = $derived(tileWidth(rest.length, width, height));
	// On a phone an open panel takes the stage's place, and one tile stays above it
	const narrow = new MediaQuery('(max-width: 899px)');
	const strip = $derived(narrow.current && session.panel !== 'none' ? session.speaker : null);

	async function share() {
		const how = await shareLink(session.meeting?.title ?? '', session.meeting?.url ?? '');
		if (how === 'copied') toast.success(t('meet.link_copied'));
		if (how === 'failed') toast.error(t('meet.link_copy_failed'));
	}

	let dialog = $state<'' | 'media' | 'stats' | 'qr'>('');
	let hideNames = $state(false);
	let media = $state.raw<MediaPrefs>(readMedia());
	async function setMedia(prefs: MediaPrefs) {
		media = prefs;
		await session.setMedia(prefs);
		if (session.error) toast.error(t('meet.device_failed'));
	}

	$effect(() => {
		if (session.blur === 'slow') media = { ...untrack(() => media), blur: false };
	});

	// The whole page, so that menus, dialogs and messages show too
	let fullscreen = $state(false);
	// Safari on an iPhone has none
	const mayFill = typeof document !== 'undefined' && document.fullscreenEnabled;
	async function fill() {
		try {
			if (document.fullscreenElement) await document.exitFullscreen();
			else await document.documentElement.requestFullscreen();
		} catch {
			toast.error(t('wallboard.fullscreen_failed'));
		}
	}

	async function answerCamera(on: boolean) {
		await session.answerCamera(on);
		if (session.error) toast.error(t('meet.device_failed'));
	}

	async function meetingAct(action: 'lock' | 'unlock' | 'start_recording' | 'stop_recording') {
		const done = {
			lock: 'meet.done_lock',
			unlock: 'meet.done_unlock',
			// Said to everybody in the meeting, below
			start_recording: '',
			stop_recording: 'meet.done_stop_recording'
		}[action];
		if (await session.meetingAct(action)) {
			if (done) toast.success(t(done));
		} else toast.error(session.error ?? t('meet.action_failed'));
	}

	const recorded = $derived(session.phase === 'live' && !!session.meeting?.recording);
	$effect(() => {
		if (recorded) toast.info(t('meet.recording_notice'));
	});

	let picker = $state<HTMLInputElement | null>(null);
	let sending = $state('');
	async function showFile(file: File | undefined) {
		if (!file) return;
		if (file.size > MAX_FILE) return void toast.error(t('api_errors.chat_file_too_large'));
		sending = file.name;
		if (!(await session.share((v) => v.showFile(file))))
			toast.error(session.error ?? t('meet.action_failed'));
		sending = '';
	}
	async function showBoard() {
		if (!(await session.share((v) => v.showBoard()))) toast.error(session.error ?? t('meet.action_failed'));
	}

	async function endForAll() {
		const ok = await confirm({
			title: t('meet.end_title'),
			message: t('meet.end_confirm'),
			confirmLabel: t('meet.end_for_all'),
			confirmIcon: 'call_end',
			danger: true
		});
		if (ok && !(await session.meetingAct('end'))) toast.error(session.error ?? t('meet.action_failed'));
	}

	async function callPhone() {
		const number = await prompt({
			title: t('meet.dial_out_title'),
			message: t('meet.dial_out_message'),
			label: t('meet.dial_out_number'),
			confirmLabel: t('meet.dial_out_call')
		});
		if (number === null || !number.trim()) return;
		if (await session.dialOut(number.trim()))
			toast.success(t('meet.done_dial_out', { number: number.trim() }));
		else toast.error(session.error ?? t('meet.action_failed'));
	}

	async function hand() {
		const raised = !session.me?.hand_raised;
		if (!(await session.raiseHand(raised))) toast.error(session.error ?? t('meet.action_failed'));
	}

	async function toggle(source: 'microphone' | 'camera' | 'screen_share') {
		await session.toggle(source);
		if (session.error) toast.error(t('meet.device_failed'));
	}
</script>

<svelte:document onfullscreenchange={() => (fullscreen = !!document.fullscreenElement)} />
<svelte:head>
	<title>{session.info?.title ?? t('meet.title')}</title>
</svelte:head>

{#if session.phase === 'loading'}
	<p class="status-line" role="status">{t('meet.loading')}</p>
{:else if session.phase === 'unavailable'}
	<div class="center">
		<h1>{t('meet.title')}</h1>
		<Notice
			tone={session.unavailable === 'error' ? 'danger' : 'info'}
			message={t(UNAVAILABLE_KEY[session.unavailable ?? 'error'])}
		>
			{#if session.unavailable === 'error'}<Button size="sm" onclick={() => void session.load()}
					>{t('errors.try_again')}</Button
				>{/if}
		</Notice>
	</div>
{:else if (session.phase === 'prejoin' || session.phase === 'joining') && session.info}
	<PreJoin
		link={session.link}
		info={session.info}
		busy={session.phase === 'joining'}
		error={session.error}
		onjoin={join}
	/>
{:else if session.phase === 'waiting'}
	<div class="center waiting">
		<h1>{session.info?.title}</h1>
		<p role="status">{session.info?.lobby ? t('meet.waiting_lobby') : t('meet.waiting_organiser')}</p>
		<div role="status">
			{#if session.meeting?.recording ?? session.info?.recording}<p>{t('meet.recording_notice')}</p>{/if}
		</div>
		<Button class="leave" variant="danger-quiet" icon="call_end" onclick={() => void session.leave()}
			>{t('meet.leave')}</Button
		>
	</div>
{:else if session.phase === 'connecting'}
	<p class="status-line" role="status">{t('meet.connecting')}</p>
{:else if session.phase === 'live'}
	<div class="meeting" class:with-panel={session.panel !== 'none'}>
		<header class="meeting-head">
			<h1>{session.meeting?.title ?? session.info?.title}</h1>
			{#if session.meeting?.recording}<Status tone="danger" label={t('meet.recording_on')} />{/if}
			{#if session.meeting?.locked}<Status tone="neutral" label={t('meet.locked')} />{/if}
			<div class="head-end">
				<SegmentedFilter
					class="layout-choice"
					label={t('meet.layout')}
					options={[
						{ value: 'grid', label: t('meet.layout_grid') },
						{ value: 'speaker', label: t('meet.layout_speaker') }
					]}
					value={session.layout}
					onchange={(v) => (session.layout = v)}
				/>
				{#if session.meeting?.url}
					<Button
						class="share-link"
						size="sm"
						icon={canShare() ? 'share' : ICONS.copy}
						onclick={() => void share()}>{canShare() ? t('meet.share') : t('meet.copy_link')}</Button
					>
				{/if}
				{#if mayFill}
					<IconButton
						class="fill-screen"
						icon={fullscreen ? 'fullscreen_exit' : 'fullscreen'}
						label={fullscreen ? t('wallboard.fullscreen_exit') : t('wallboard.fullscreen')}
						onclick={() => void fill()}
					/>
				{/if}
			</div>
			{#if recordingProblem}
				<Notice
					class="recording-problem"
					tone="danger"
					role="alert"
					message={`${t('meet.recording_failed')} ${t(RECORDING_FAILED_KEY[recordingProblem])}`}
				/>
			{/if}
			<div class="asked" role="status">
				{#if sending}<span class="sending">{t('meet.file_sending', { name: sending })}</span>{/if}
				{#if session.blur}<span class="blur-state">{t(BLUR_KEY[session.blur])}</span>{/if}
				{#if session.askedBy !== null}
					<span>{t('meet.camera_asked', { name: session.askedBy })}</span>
					<Button class="camera-yes" size="sm" icon="videocam" onclick={() => void answerCamera(true)}
						>{t('meet.camera_start')}</Button
					>
					<Button class="camera-no" size="sm" variant="ghost" onclick={() => void answerCamera(false)}
						>{t('meet.camera_asked_no')}</Button
					>
				{/if}
			</div>
		</header>

		<section class="stage" aria-label={t('meet.stage')}>
			{#if strip}
				<div class="row above"><div class="small"><Tile {session} peer={strip} {hideNames} /></div></div>
			{:else}
				{#if showsPage}<SharedPage view={session.shared} {recorded} />{/if}
				{#if big}
					<div class="featured"><Tile {session} peer={big} large {hideNames} /></div>
				{/if}
				{#if big || showsPage}
					{#if rest.length}
						<div class="row">
							{#each rest as peer (peer.identity)}
								<div class="small"><Tile {session} {peer} {hideNames} /></div>
							{/each}
						</div>
					{/if}
				{:else}
					<div
						class="grid"
						class:scroll={tile.scroll}
						style:--gap="{TILE_GAP}px"
						style:--tile="{tile.width}px"
						bind:clientWidth={width}
						bind:clientHeight={height}
					>
						{#each rest as peer (peer.identity)}
							<div class="cell"><Tile {session} {peer} {hideNames} /></div>
						{/each}
					</div>
				{/if}
			{/if}
		</section>

		{#if session.panel !== 'none'}
			<aside class="panel">
				{#if session.panel === 'people'}<PeoplePanel {session} />{:else}<TalkPanel {session} />{/if}
			</aside>
		{/if}

		<div class="captions" role="log" aria-live="polite" aria-label={t('meet.captions')}>
			{#each session.captions as c (c.at)}
				<p><span class="speaker">{c.speaker}</span> {c.text}</p>
			{/each}
		</div>

		<div class="controls" role="toolbar" aria-label={t('meet.controls')}>
			{#if session.mayUse('microphone')}
				<Button
					class="ctl-mic"
					aria-pressed={session.mic}
					icon={session.mic ? 'mic' : 'mic_off'}
					onclick={() => void toggle('microphone')}
					>{session.mic ? t('meet.mute_me') : t('meet.unmute_me')}</Button
				>
			{/if}
			{#if session.mayUse('camera')}
				<Button
					class="ctl-camera"
					aria-pressed={session.camera}
					icon={session.camera ? 'videocam' : 'videocam_off'}
					onclick={() => void toggle('camera')}
					>{session.camera ? t('meet.camera_stop') : t('meet.camera_start')}</Button
				>
			{/if}
			{#if session.mayUse('screen_share')}
				<Button
					class="ctl-screen"
					aria-pressed={session.screen}
					icon="present_to_all"
					onclick={() => void toggle('screen_share')}
					>{session.screen ? t('meet.screen_stop') : t('meet.screen_start')}</Button
				>
			{/if}
			<Button
				class="ctl-hand"
				aria-pressed={!!session.me?.hand_raised}
				icon="pan_tool"
				onclick={() => void hand()}
				>{session.me?.hand_raised ? t('meet.hand_lower') : t('meet.hand_raise')}</Button
			>
			<Button
				class="ctl-chat"
				aria-pressed={session.panel === 'chat'}
				icon="chat"
				onclick={() => session.openPanel('chat')}
				>{session.unread
					? t('meet.chat_unread', { count: formatNumber(session.unread) })
					: t('meet.chat')}</Button
			>
			<Button
				class="ctl-people"
				aria-pressed={session.panel === 'people'}
				icon="group"
				onclick={() => session.openPanel('people')}
				>{session.organises && session.lobby.length
					? t('meet.people_waiting', { count: formatNumber(session.lobby.length) })
					: t('meet.people')}</Button
			>
			<MenuButton label={t('meet.more')} icon="settings">
				{#if session.mayUse('screen_share')}
					<MenuItem class="show-file" icon="description" onselect={() => picker?.click()}
						>{t('meet.show_file')}</MenuItem
					>
					<MenuItem class="show-board" icon="edit" onselect={() => void showBoard()}
						>{t('meet.show_board')}</MenuItem
					>
					<MenuDivider />
				{/if}
				<MenuItem icon="tune" haspopup="dialog" onselect={() => (dialog = 'media')}
					>{t('meet.media')}</MenuItem
				>
				<MenuItem icon="network_ping" haspopup="dialog" onselect={() => (dialog = 'stats')}
					>{t('meet.stats')}</MenuItem
				>
				<MenuItem type="checkbox" bind:checked={hideNames}>{t('meet.hide_names')}</MenuItem>
				{#if session.meeting?.url}
					<MenuItem icon="qr_code_2" haspopup="dialog" onselect={() => (dialog = 'qr')}
						>{t('meet.show_qr')}</MenuItem
					>
				{/if}
				{#if session.organises}
					<MenuDivider />
					{#if session.meeting?.locked}
						<MenuItem icon="lock_open" onselect={() => void meetingAct('unlock')}>{t('meet.unlock')}</MenuItem
						>
					{:else}
						<MenuItem icon="lock" onselect={() => void meetingAct('lock')}>{t('meet.lock')}</MenuItem>
					{/if}
					{#if session.meeting?.features.recording}
						{#if session.meeting.recording}
							<MenuItem icon="stop_circle" onselect={() => void meetingAct('stop_recording')}
								>{t('meet.record_stop')}</MenuItem
							>
						{:else}
							<MenuItem icon="fiber_manual_record" onselect={() => void meetingAct('start_recording')}
								>{t('meet.record_start')}</MenuItem
							>
						{/if}
					{/if}
					{#if session.meeting?.features.dial_out}
						<MenuItem icon="dialpad" onselect={() => void callPhone()}>{t('meet.dial_out')}</MenuItem>
					{/if}
					<MenuDivider />
					<MenuItem class="act-end" icon="call_end" danger onselect={() => void endForAll()}
						>{t('meet.end_for_all_menu')}</MenuItem
					>
				{/if}
			</MenuButton>
			<Button class="ctl-leave" variant="danger-quiet" icon="call_end" onclick={() => void session.leave()}
				>{t('meet.leave')}</Button
			>
		</div>
	</div>
	<input
		bind:this={picker}
		class="show-picker"
		type="file"
		hidden
		accept="{session.shared.pdf ? 'application/pdf,' : ''}image/png,image/jpeg,image/gif,image/webp"
		aria-label={t('meet.show_file')}
		onchange={(e) => {
			const file = e.currentTarget.files?.[0];
			e.currentTarget.value = '';
			void showFile(file);
		}}
	/>
	{#if dialog === 'media'}<MediaSettings
			{media}
			onchange={(m) => void setMedia(m)}
			onclose={() => (dialog = '')}
		/>{/if}
	{#if dialog === 'stats'}<ConnectionStats {session} onclose={() => (dialog = '')} />{/if}
	{#if dialog === 'qr' && session.meeting}<LinkQR
			url={session.meeting.url}
			title={session.meeting.title}
			onclose={() => (dialog = '')}
		/>{/if}
{:else if session.phase === 'ended'}
	<div class="center">
		<h1>{session.info?.title ?? t('meet.title')}</h1>
		<p role="status">{t(ENDED_KEY[session.ended ?? 'other'])}</p>
		{#if session.ended !== 'removed' && session.ended !== 'denied'}
			<Button variant="primary" onclick={() => location.reload()}>{t('meet.join_again')}</Button>
		{/if}
	</div>
{/if}

<style>
	.center {
		max-width: var(--measure);
		margin: 10vh auto 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		align-items: flex-start;
	}
	.center h1 {
		margin: 0;
	}
	.status-line {
		text-align: center;
		color: var(--text-muted);
		margin-block-start: 20vh;
	}
	.meeting {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		grid-template-rows: auto minmax(0, 1fr) auto auto;
		grid-template-areas: 'head' 'stage' 'captions' 'controls';
		gap: var(--space-3);
		height: calc(100dvh - 2 * var(--space-4));
	}
	@media (min-width: 900px) {
		.meeting.with-panel {
			grid-template-columns: minmax(0, 1fr) var(--side-w);
			grid-template-areas: 'head head' 'stage panel' 'captions panel' 'controls controls';
		}
	}
	.meeting-head {
		grid-area: head;
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
	}
	.meeting-head h1 {
		margin: 0;
		font-size: var(--text-lg);
	}
	.meeting-head :global(.recording-problem) {
		flex-basis: 100%;
	}
	.asked:not(:empty) {
		flex-basis: 100%;
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.head-end {
		margin-inline-start: auto;
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		align-items: center;
	}
	.stage {
		grid-area: stage;
		min-height: 0;
		overflow: auto;
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.sending {
		color: var(--text-muted);
	}
	.featured {
		flex: 1;
		min-height: 12rem;
	}
	/* The tiles fill it; it takes no size from them */
	.grid {
		flex: 1;
		min-height: 0;
		overflow: hidden;
		display: flex;
		flex-wrap: wrap;
		justify-content: center;
		align-content: center;
		gap: var(--gap);
	}
	.grid.scroll {
		overflow: auto;
		align-content: start;
	}
	.cell {
		width: var(--tile);
	}
	/* One line of small ones beside something large */
	.row {
		flex: none;
		display: flex;
		gap: var(--space-2);
		overflow-x: auto;
	}
	.row.above {
		justify-content: center;
	}
	.small {
		flex: none;
		width: 10rem;
	}
	.above .small {
		width: 13rem;
	}
	.panel {
		grid-area: panel;
		min-height: 0;
		overflow: auto;
		padding-inline-start: var(--space-3);
		border-inline-start: 1px solid var(--rule);
	}
	@media (max-width: 899px) {
		.meeting.with-panel {
			grid-template-rows: auto auto minmax(0, 1fr) auto auto;
			grid-template-areas: 'head' 'stage' 'panel' 'captions' 'controls';
		}
		.panel {
			padding-inline-start: 0;
			border-inline-start: 0;
		}
	}
	.captions {
		grid-area: captions;
		min-height: 0;
	}
	.captions p {
		margin: 0;
	}
	.captions .speaker {
		font-weight: 600;
	}
	.controls {
		grid-area: controls;
		display: flex;
		flex-wrap: wrap;
		justify-content: center;
		gap: var(--space-2);
	}
</style>
