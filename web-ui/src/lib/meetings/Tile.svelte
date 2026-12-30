<!--
  One participant on the meeting's stage: their camera or shared screen,
  else their initials, with their name, a mark for a muted microphone, a
  raised hand and whether they call in by phone. The one speaking gets an
  outline. The video element is muted: audio plays through the room's own
  audio elements.
-->
<script lang="ts">
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import AvatarPicture from '#lib/people/AvatarPicture.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import { pictureAccountOf, type Peer } from './room.ts';
	import type { MeetingSession } from './session.svelte.ts';

	interface Props {
		session: MeetingSession;
		peer: Peer;
		large?: boolean;
		/** One's own view without the names; who speaks still shows by the outline */
		hideNames?: boolean;
	}

	let { session, peer, large = false, hideNames = false }: Props = $props();

	let video = $state<HTMLVideoElement | null>(null);
	const source = $derived(peer.screenOn ? 'screen_share' : peer.cameraOn ? 'camera' : null);

	$effect(() => {
		if (!video || !source) return;
		return session.attach(peer.identity, source, video);
	});

	const name = $derived(session.nameOf(peer));
	const initials = $derived(
		name
			.split(/\s+/)
			.filter(Boolean)
			.slice(0, 2)
			.map((w) => w[0]?.toUpperCase() ?? '')
			.join('')
	);
	const label = $derived(peer.local ? t('meet.you', { name }) : name);
	// A participant with an account shows their picture to a viewer who is signed in (#1102):
	// guests have no session to load pictures with
	const pictureId = $derived(pictureAccountOf(session.me, session.roster, peer.participantId));
</script>

<figure
	class="tile"
	class:large
	class:speaking={peer.speaking}
	data-identity={peer.identity}
	data-participant={peer.participantId}
	aria-label={label}
>
	{#if source}
		<video bind:this={video} autoplay playsinline muted class:mirror={peer.local && source === 'camera'}
		></video>
	{:else}
		<div class="initials" aria-hidden="true">
			<span class="face"
				>{initials}{#if pictureId}<AvatarPicture id={pictureId} small={!large} />{/if}</span
			>
		</div>
	{/if}
	<figcaption class:empty={hideNames && !peer.phone && !peer.hand && peer.micOn}>
		{#if peer.phone}<Icon name="call" />{/if}
		<span class={hideNames ? 'sr-only' : 'name'}>{label}</span>
		{#if peer.screenOn}<span class="sr-only">{t('meet.sharing_screen')}</span>{/if}
		{#if peer.hand}<Icon name="pan_tool" /><span class="sr-only">{t('meet.hand_raised')}</span>{/if}
		{#if !peer.micOn}<Icon name="mic_off" /><span class="sr-only">{t('meet.mic_off')}</span>{/if}
	</figcaption>
</figure>

<style>
	.tile {
		position: relative;
		margin: 0;
		min-width: 0;
		aspect-ratio: 16 / 9;
		overflow: hidden;
		border-radius: var(--radius);
		background: var(--bg-subtle);
		border: 2px solid transparent;
	}
	.tile.speaking {
		border-color: var(--accent);
	}
	.tile.large {
		aspect-ratio: auto;
		height: 100%;
	}
	video {
		width: 100%;
		height: 100%;
		object-fit: contain;
		background: var(--bg-subtle);
	}
	video.mirror {
		transform: scaleX(-1);
	}
	.initials {
		display: grid;
		place-items: center;
		width: 100%;
		height: 100%;
		font-size: var(--text-xl);
		font-weight: 600;
		color: var(--text-muted);
	}
	.face {
		position: relative;
		display: grid;
		place-items: center;
		width: 5rem;
		height: 5rem;
		overflow: hidden;
		border-radius: 50%;
	}
	.large .face {
		width: 8rem;
		height: 8rem;
	}
	figcaption {
		position: absolute;
		inset-block-end: var(--space-2);
		inset-inline-start: var(--space-2);
		display: flex;
		align-items: center;
		gap: var(--space-1);
		max-width: calc(100% - 2 * var(--space-2));
		padding: var(--space-1) var(--space-2);
		border-radius: var(--radius);
		background: var(--bg-float);
		color: var(--text);
		font-size: var(--text-sm);
	}
	figcaption.empty {
		background: none;
	}
	.name {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
</style>
