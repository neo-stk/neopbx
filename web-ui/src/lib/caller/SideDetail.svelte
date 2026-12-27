<!--
  The desktop's side column when no call is up: the open chat conversation
  on /phone/chat, the item chosen in the middle column, or the favourites
  of the team.
-->
<script lang="ts">
	import { page } from '$app/state';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import CallerChatThread from './CallerChatThread.svelte';
	import { callerChat } from './chat.svelte.ts';
	import Favourites from './Favourites.svelte';
	import PersonDetail from './PersonDetail.svelte';
	import RecentDetail from './RecentDetail.svelte';
	import { ui } from './ui.svelte.ts';
	import VoicemailDetail from './VoicemailDetail.svelte';

	const onChat = $derived(page.url.pathname.replace(/\/$/, '').endsWith('/phone/chat'));
	const s = $derived(ui.selected);
	const person = $derived(
		s?.kind === 'person' ? (caller.colleagues.find((c) => c.extension_id === s.extensionId) ?? null) : null
	);
</script>

{#if onChat && callerChat.state.selectedId}
	{#key callerChat.state.selectedId}
		<CallerChatThread side />
	{/key}
{:else if s?.kind === 'recent'}
	<RecentDetail row={s.row} side />
{:else if s?.kind === 'voicemail'}
	<VoicemailDetail message={s.message} side />
{:else if person}
	<PersonDetail {person} side />
{:else}
	<Favourites />
{/if}
