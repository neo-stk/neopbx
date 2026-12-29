<!--
  Initials (a figure for a bare number) in a hairline circle: 36 px in rows, 32 small, 48 medium,
  72 large on call screens (with `ring`, a soft pulse while a call rings,
  stopped under reduced motion). Decorative: the name is written next to it.
  With `id` (an account) or `number` (an extension) the person's profile
  picture covers the initials once it has loaded, so nothing flashes; one
  that fails to load leaves the initials. `pictureOnly` draws nothing
  without a picture (the call screens, which show the name alone).
-->
<script lang="ts">
	import { pictureUrl, refreshAvatarDirectory } from '#lib/state/avatars.svelte.ts';
	import AvatarPicture from '#lib/people/AvatarPicture.svelte';
	import Glyph from './Glyph.svelte';
	import { initials } from './people.ts';

	interface Props {
		name: string;
		size?: 's' | 'row' | 'm' | 'l';
		ring?: boolean;
		id?: string | null;
		number?: string | null;
		pictureOnly?: boolean;
	}

	let { name, size = 'row', ring = false, id, number, pictureOnly = false }: Props = $props();

	const letters = $derived(initials(name));
	const asks = $derived(!!id || !!number);
	$effect(() => {
		if (asks) refreshAvatarDirectory();
	});
	const src = $derived(asks ? pictureUrl({ id, number }, size !== 'l') : '');
	let covered = $state(false);
</script>

{#if !pictureOnly || src}
	<span class={['np-avatar', size, ring && 'ring', pictureOnly && !covered && 'waiting']} aria-hidden="true"
		>{#if !pictureOnly}{#if letters}{letters}{:else}<Glyph name="person" />{/if}{/if}{#if src}<AvatarPicture
				{src}
				onshown={(v) => (covered = v)}
			/>{/if}</span
	>
{/if}

<style>
	.np-avatar {
		position: relative;
		display: grid;
		flex: none;
		place-items: center;
		width: var(--np-avatar-row);
		height: var(--np-avatar-row);
		overflow: hidden;
		border: 1px solid var(--np-line-strong);
		border-radius: 50%;
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
		font-weight: 500;
		letter-spacing: 0.02em;
	}
	/* A call screen keeps its space free until the picture is there */
	.waiting {
		visibility: hidden;
	}
	.s {
		width: 32px;
		height: 32px;
	}
	.m {
		width: 48px;
		height: 48px;
		font-size: var(--np-size-3);
	}
	.l {
		width: var(--np-avatar-call);
		height: var(--np-avatar-call);
		font-size: var(--np-size-4);
		font-weight: 400;
	}
	.ring {
		animation: ring 1.8s var(--np-ease-out) infinite;
	}
	@keyframes ring {
		0% {
			box-shadow: 0 0 0 0 var(--np-line-strong);
		}
		100% {
			box-shadow: 0 0 0 14px transparent;
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.ring {
			animation: none;
		}
	}
	:global(:root[data-caller-layout='operator']) .np-avatar {
		border: 0;
		background: #8e969e;
		color: #ffffff;
	}
	:global(:root[data-theme='dark'][data-caller-layout='operator']) .np-avatar {
		background: #495057;
		color: #f1f3f5;
	}
</style>
