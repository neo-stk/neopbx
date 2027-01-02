<!--
  Voicemail: the filter (All, New, Heard) and the messages, new ones marked
  with a dot and in bold. A row opens the message on the page of whoever
  left it; its second button calls them back.
-->
<script lang="ts">
	import { onMount } from 'svelte';
	import { formatClock, formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import type { Message } from '#lib/api/voicemail.ts';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import { emergencyUp } from './emergency-call.ts';
	import { canCall } from './handover.ts';
	import ListState from './ListState.svelte';
	import ListTabs from './ListTabs.svelte';
	import MorePages from './MorePages.svelte';
	import Row from './Row.svelte';
	import StateScreen from './StateScreen.svelte';
	import { ui } from './ui.svelte.ts';
	import { voicemail, type VoicemailFilter } from './voicemail.svelte.ts';
	import { whenText } from './when.ts';

	onMount(() => {
		void voicemail.load();
		let soon: ReturnType<typeof setTimeout> | null = null;
		const stop = onConsoleEvents((ev) => {
			if (!ev.type.startsWith('voicemail.') && ev.type !== 'resync') return;
			if (soon) clearTimeout(soon);
			soon = setTimeout(() => void voicemail.load(), 400);
		});
		return () => {
			stop();
			if (soon) clearTimeout(soon);
		};
	});

	const selectedId = $derived(ui.selected?.kind === 'voicemail' ? ui.selected.message.id : null);

	function name(m: Message) {
		return (
			m.caller_name || (m.caller_number ? formatPhone(m.caller_number) : t('webcaller.history.hidden_number'))
		);
	}
</script>

{#if voicemail.state === 'none'}
	<StateScreen
		glyph="voicemail"
		title={t('caller.voicemail.no_box_title')}
		text={t('caller.voicemail.no_box_text')}
	/>
{:else}
	<ListTabs
		label={t('caller.voicemail.filter')}
		options={[
			{ value: '' as VoicemailFilter, label: t('webcaller.history.all') },
			{ value: 'new' as VoicemailFilter, label: t('caller.voicemail.new') },
			{ value: 'heard' as VoicemailFilter, label: t('caller.voicemail.heard') }
		]}
		value={voicemail.filter}
		onchange={(v) => voicemail.show(v)}
	>
		{#snippet end()}<MorePages ids={['phone-voicemail']} />{/snippet}
	</ListTabs>
	{#if voicemail.state === 'loading'}
		<ListState state="loading" />
	{:else if voicemail.state === 'error'}
		<ListState state="error" message={voicemail.error} onretry={() => void voicemail.load()} />
	{:else}
		{#each voicemail.messages as m (m.id)}
			<Row
				title={name(m)}
				detail={whenText(m.received_at)}
				strong={!m.heard}
				selected={selectedId === m.id}
				action={m.caller_number && !emergencyUp()
					? {
							word: t('caller.dial.call'),
							label: t('webcaller.favourites.call_name', { name: name(m) }),
							glyph: 'call',
							disabled: !canCall(),
							onclick: () => void ui.dial(m.caller_number)
						}
					: null}
				onclick={() => (ui.selected = { kind: 'voicemail', message: m })}
			>
				{#snippet start()}{#if !m.heard}<span class="new" role="img" aria-label={t('caller.voicemail.new')}
						></span>{/if}{/snippet}
				{#snippet end()}{formatClock(Math.round(m.duration_ms / 1000), { pad: true })}{/snippet}
			</Row>
		{:else}
			<p class="quiet">
				{t(
					voicemail.filter === 'new'
						? 'caller.voicemail.none_new'
						: voicemail.filter === 'heard'
							? 'caller.voicemail.none_heard'
							: 'caller.voicemail.none'
				)}
			</p>
		{/each}
	{/if}
{/if}

<style>
	.new {
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: var(--np-ink);
	}
	.quiet {
		margin: 0;
		padding: var(--np-space-4) var(--np-space-3);
		color: var(--np-ink-2);
	}
</style>
