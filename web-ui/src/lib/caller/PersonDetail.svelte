<!--
  One colleague: the name, the presence, Call (or Pick up while a call
  rings there), the extension, and the favourite switch. The phone shows
  it in place of the team list (Back); the desktop in the side column.
-->
<script lang="ts">
	import { goto } from '$app/navigation';
	import type { ChatPersonResult } from '#lib/api/chat.ts';
	import type { PresenceEntry } from '#lib/api/presence.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import { lamp } from '#lib/webcaller/lamp.ts';
	import Btn from './Btn.svelte';
	import { findChatPeer, openDirectChat } from './chat-peer.ts';
	import DetailHead from './DetailHead.svelte';
	import Facts from './Facts.svelte';
	import LineRow from './LineRow.svelte';
	import { presenceOf } from './people.ts';
	import PresenceMark from './PresenceMark.svelte';
	import { ui, upCalls } from './ui.svelte.ts';

	let { person, side }: { person: PresenceEntry; side: boolean } = $props();

	const p = $derived(presenceOf(person));
	const pickup = $derived(lamp(person).pickup);
	const busy = $derived(
		caller.phone?.snapshot.registration !== 'registered' || upCalls(caller.phone?.snapshot ?? null).length > 0
	);
	const favourite = $derived(caller.isFavourite(person.extension_id));
	let saving = $state(false);
	let chatPeer = $state.raw<ChatPersonResult | null>(null);
	let openingChat = $state(false);

	$effect(() => {
		const ext = person.number;
		chatPeer = null;
		if (!ext) return;
		const ac = new AbortController();
		findChatPeer(ext, ac.signal)
			.then((peer) => {
				if (!ac.signal.aborted) chatPeer = peer;
			})
			.catch(() => undefined);
		return () => ac.abort();
	});

	async function startChat() {
		if (!chatPeer || openingChat) return;
		openingChat = true;
		try {
			const id = await openDirectChat(chatPeer.id);
			ui.selected = null;
			// eslint-disable-next-line svelte/no-navigation-without-resolve
			void goto(link(`/phone/chat?c=${encodeURIComponent(id)}`));
		} catch {
			ui.say(t('caller.recent.chat_failed'));
		} finally {
			openingChat = false;
		}
	}

	async function toggle() {
		saving = true;
		try {
			const on = await caller.toggleFavourite(person);
			ui.say(t(on ? 'webcaller.favourites.added' : 'webcaller.favourites.removed', { name: person.name }));
		} catch {
			ui.say(t('webcaller.favourites.failed'));
		} finally {
			saving = false;
		}
	}

	async function pick() {
		try {
			await caller.pickup(person.number);
		} catch (err) {
			ui.say(ui.errorText(err));
		}
	}
</script>

<section class="np-detail">
	<DetailHead title={person.name} back={t('caller.team.back')} {side} onclose={() => (ui.selected = null)}>
		{#snippet sub()}<PresenceMark mark={p.mark} label={t(p.key)} />{/snippet}
	</DetailHead>
	<div class="actions">
		{#if pickup}
			<Btn variant={side ? 'plain' : 'lime'} glyph="call" disabled={busy} onclick={() => void pick()}
				>{t('webcaller.favourites.pickup')}</Btn
			>
		{:else}
			<Btn
				variant={side ? 'plain' : 'lime'}
				glyph="call"
				disabled={busy}
				onclick={() => void ui.dial(person.number)}>{t('caller.dial.call')}</Btn
			>
		{/if}
		{#if chatPeer}
			<Btn variant="plain" glyph="chat" disabled={openingChat} onclick={() => void startChat()}
				>{t('caller.tabs.chat')}</Btn
			>
		{/if}
	</div>
	<Facts items={[{ label: t('caller.team.extension'), value: person.number }]} />
	{#if caller.favouritesReady}
		<LineRow
			label={t('caller.team.favourite')}
			glyph="star"
			checked={favourite}
			disabled={saving}
			onclick={() => void toggle()}
		/>
	{/if}
</section>

<style>
	.np-detail {
		padding: 0 var(--np-space-5) var(--np-space-5);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--np-space-2);
		margin: var(--np-space-5) 0;
	}
</style>
