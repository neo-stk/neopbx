<!--
  The start of a Recent row: the call's arrow; for a colleague with a
  profile picture, the picture with the arrow on its lower corner once it
  has loaded (#1102), the layout the phone app has. Decorative: the row
  says the kind of call.
-->
<script lang="ts">
	import AvatarPicture from '#lib/people/AvatarPicture.svelte';
	import { pictureUrl, refreshAvatarDirectory } from '#lib/state/avatars.svelte.ts';
	import type { HistoryKind } from '#lib/webcaller/history.ts';
	import Glyph from './Glyph.svelte';

	interface Props {
		kind: HistoryKind;
		/** A colleague's extension number; '' for anyone else */
		number: string;
	}

	let { kind, number }: Props = $props();

	$effect(() => {
		if (number) refreshAvatarDirectory();
	});
	const src = $derived(number ? pictureUrl({ number }, true) : '');
	let shown = $state(false);
</script>

<span class={['np-recent-mark', shown && 'shown']} aria-hidden="true">
	{#if !shown}<Glyph name={kind} />{/if}
	{#if src}<span class="picture"><AvatarPicture {src} onshown={(v) => (shown = v)} /></span>{/if}
	{#if shown}<span class="corner"><Glyph name={kind} size={14} /></span>{/if}
</span>

<style>
	.np-recent-mark {
		position: relative;
		display: grid;
		place-items: center;
		width: var(--np-avatar-row);
		height: var(--np-avatar-row);
	}
	.picture {
		position: absolute;
		inset: 0;
		overflow: hidden;
		border-radius: 50%;
		visibility: hidden;
	}
	.shown .picture {
		visibility: visible;
		border: 1px solid var(--np-line-strong);
	}
	.corner {
		position: absolute;
		inset-block-end: -4px;
		inset-inline-end: -4px;
		display: grid;
		place-items: center;
		width: 20px;
		height: 20px;
		border: 1px solid var(--np-line-strong);
		border-radius: 50%;
		background: var(--np-bg);
		color: var(--np-ink);
	}
</style>
