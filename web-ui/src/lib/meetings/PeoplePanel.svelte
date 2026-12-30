<!--
  The participants of the meeting. Organisers see the lobby first, with
  Admit and Deny for each and Admit everyone, then everybody in the meeting
  with a menu: mute the microphone, stop the camera or ask for it, stop the
  screen, show them large to everybody, lower the hand, make a co-organiser or a participant again, and remove (last,
  asks first). Somebody removed whom the room still holds can only be removed
  again. Everybody else sees who is there.
-->
<script lang="ts">
	import type { Participant, ParticipantAction } from '#lib/api/meetings.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import { ROLE_KEY } from './meetings.ts';
	import type { MeetingSession } from './session.svelte.ts';

	let { session }: { session: MeetingSession } = $props();

	const DONE_KEY: Record<ParticipantAction, string> = {
		admit: 'meet.done_admit',
		deny: 'meet.done_deny',
		remove: 'meet.done_remove',
		mute_audio: 'meet.done_mute_audio',
		mute_video: 'meet.done_mute_video',
		stop_screen_share: 'meet.done_stop_screen_share',
		make_co_organiser: 'meet.done_make_co_organiser',
		make_participant: 'meet.done_make_participant',
		lower_hand: 'meet.done_lower_hand',
		ask_camera: 'meet.done_ask_camera',
		spotlight: 'meet.done_spotlight',
		end_spotlight: 'meet.done_end_spotlight'
	};

	async function act(p: Participant, action: ParticipantAction) {
		if (action === 'remove') {
			const ok = await confirm({
				title: t('meet.remove_title', { name: p.name }),
				message: t('meet.remove_confirm'),
				confirmLabel: t('meet.remove'),
				confirmIcon: 'person_remove',
				danger: true
			});
			if (!ok) return;
		}
		if (await session.act(p.id, action)) toast.success(t(DONE_KEY[action], { name: p.name }));
		else toast.error(session.error ?? t('meet.action_failed'));
	}

	async function admitAll() {
		if (await session.meetingAct('admit_all')) toast.success(t('meet.done_admit_all'));
		else toast.error(session.error ?? t('meet.action_failed'));
	}

	const peers = $derived(new Map(session.peers.map((x) => [x.participantId, x])));
	const others = $derived(session.present.filter((p) => p.id !== session.me?.id));
</script>

{#snippet large(p: Participant)}
	{#if peers.get(p.id)?.spotlight}
		<MenuItem icon="star" onselect={() => void act(p, 'end_spotlight')}>{t('meet.spotlight_end')}</MenuItem>
	{:else}
		<MenuItem icon="star" onselect={() => void act(p, 'spotlight')}>{t('meet.spotlight')}</MenuItem>
	{/if}
{/snippet}

<section class="people" aria-labelledby="people-title">
	<h2 id="people-title">{t('meet.people')}</h2>
	{#if session.organises && session.lobby.length}
		<div class="lobby" aria-labelledby="lobby-title">
			<div class="lobby-head">
				<h3 id="lobby-title">{t('meet.lobby_count', { count: formatNumber(session.lobby.length) })}</h3>
				{#if session.lobby.length > 1}
					<Button class="admit-all" size="sm" onclick={() => void admitAll()}>{t('meet.admit_all')}</Button>
				{/if}
			</div>
			<ul class="rows">
				{#each session.lobby as p (p.id)}
					<li class="row lobby-row" data-participant={p.id}>
						<span class="who"
							>{#if p.via === 'phone'}<Icon name="call" />{/if}{p.name}</span
						>
						<span class="row-actions">
							<Button class="admit" size="sm" icon={ICONS.approve} onclick={() => void act(p, 'admit')}
								>{t('meet.admit')}</Button
							>
							<Button
								class="deny"
								size="sm"
								variant="ghost"
								icon={ICONS.reject}
								onclick={() => void act(p, 'deny')}>{t('meet.deny')}</Button
							>
						</span>
					</li>
				{/each}
			</ul>
		</div>
	{/if}
	<h3>{t('meet.in_meeting_count', { count: formatNumber(session.present.length) })}</h3>
	<ul class="rows">
		{#if session.me && session.me.state === 'admitted'}
			<li class="row">
				<span class="who">{t('meet.you', { name: session.me.name })}</span><span class="role"
					>{t(ROLE_KEY[session.me.role])}</span
				>
				{#if session.organises}
					<MenuButton kebab label={t('meet.actions_for', { name: session.me.name })}>
						{@render large(session.me)}
					</MenuButton>
				{/if}
			</li>
		{/if}
		{#each others as p (p.id)}
			<li class="row" data-participant={p.id}>
				<span class="who"
					>{#if p.via === 'phone'}<Icon name="call" />{/if}{p.name}{#if p.hand_raised}<Icon
							name="pan_tool"
						/><span class="sr-only">{t('meet.hand_raised')}</span>{/if}</span
				>
				<span class="role">{t(p.recording_unheard ? 'meet.recording_unheard' : ROLE_KEY[p.role])}</span>
				{#if session.organises}
					<MenuButton kebab label={t('meet.actions_for', { name: p.name })}>
						{#if p.state === 'admitted'}
							<MenuItem icon="mic_off" onselect={() => void act(p, 'mute_audio')}>{t('meet.mute')}</MenuItem>
							{#if p.via === 'browser'}
								{#if peers.get(p.id)?.cameraOn}
									<MenuItem icon="videocam_off" onselect={() => void act(p, 'mute_video')}
										>{t('meet.stop_camera')}</MenuItem
									>
								{:else if p.role !== 'participant' || session.meeting?.rights.video}
									<MenuItem icon="videocam" onselect={() => void act(p, 'ask_camera')}
										>{t('meet.ask_camera')}</MenuItem
									>
								{/if}
								{#if peers.get(p.id)?.screenOn}
									<MenuItem icon="present_to_all" onselect={() => void act(p, 'stop_screen_share')}
										>{t('meet.stop_screen')}</MenuItem
									>
								{/if}
							{/if}
							{@render large(p)}
							{#if p.hand_raised}
								<MenuItem icon="pan_tool" onselect={() => void act(p, 'lower_hand')}
									>{t('meet.lower_hand')}</MenuItem
								>
							{/if}
							{#if p.via === 'browser' && p.role === 'participant'}
								<MenuItem icon="person" onselect={() => void act(p, 'make_co_organiser')}
									>{t('meet.make_co_organiser')}</MenuItem
								>
							{:else if p.role === 'co_organiser'}
								<MenuItem icon="person" onselect={() => void act(p, 'make_participant')}
									>{t('meet.make_participant')}</MenuItem
								>
							{/if}
						{/if}
						{#if p.role !== 'organiser'}
							{#if p.state === 'admitted'}<MenuDivider />{/if}
							<MenuItem class="act-remove" icon="person_remove" danger onselect={() => void act(p, 'remove')}
								>{t('meet.remove_menu')}</MenuItem
							>
						{/if}
					</MenuButton>
				{/if}
			</li>
		{/each}
	</ul>
</section>

<style>
	.people {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	h2,
	h3 {
		margin: 0;
	}
	h3 {
		font-size: var(--text-base);
		color: var(--text-muted);
	}
	.lobby-head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2);
	}
	.rows {
		list-style: none;
		margin: 0;
		padding: 0;
	}
	.row {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		min-height: 44px;
		border-block-end: 1px solid var(--rule);
	}
	.who {
		flex: 1;
		display: flex;
		align-items: center;
		gap: var(--space-1);
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.role {
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.row-actions {
		display: flex;
		gap: var(--space-1);
	}
</style>
