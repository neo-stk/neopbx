<!--
  /phone/settings/<topic>: the settings of the web caller, one topic at a
  time beside the list of them; each change applies right away. Without a
  topic it is the first one where list and topic stand side by side, else
  the list. Links from before name a part by its hash (#fax).
-->
<script lang="ts">
	import type { Component } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { callerFax, faxByMail } from '#lib/caller/fax.svelte.ts';
	import FaxSettings from '#lib/caller/FaxSettings.svelte';
	import IconBtn from '#lib/caller/IconBtn.svelte';
	import Appearance from '#lib/caller/settings/Appearance.svelte';
	import Devices from '#lib/caller/settings/Devices.svelte';
	import Notifications from '#lib/caller/settings/Notifications.svelte';
	import Sound from '#lib/caller/settings/Sound.svelte';
	import Status from '#lib/caller/settings/Status.svelte';
	import Split from '#lib/caller/Split.svelte';
	import { viewport } from '#lib/caller/viewport.svelte.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';

	const TOPICS: readonly { id: string; key: string; part: Component }[] = [
		{ id: 'sound', key: 'caller.settings.sound', part: Sound },
		{ id: 'notifications', key: 'webcaller.settings.notifications', part: Notifications },
		{ id: 'status', key: 'caller.settings.status_forwarding', part: Status },
		{ id: 'devices', key: 'extensions.devices_title', part: Devices },
		{ id: 'fax', key: 'caller.tabs.fax', part: FaxSettings },
		{ id: 'appearance', key: 'mobile.settings.appearance', part: Appearance }
	];
	/** Where a part stands now that was reached by a hash */
	const HASH: Record<string, string> = { '#fax': 'fax', '#phone-app': 'devices' };

	$effect(() => {
		void callerFax.loadBoxes();
		void faxByMail.load();
	});
	$effect(() => {
		const topic = HASH[page.url.hash];
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		if (topic && !page.params.topic) void goto(link('/phone/settings/' + topic), { replace: true });
	});

	/** Fax for everybody who receives faxes or can send them */
	const topics = $derived(TOPICS.filter((x) => x.id !== 'fax' || callerFax.available || faxByMail.usable));
	const asked = $derived(topics.find((x) => x.id === page.params.topic) ?? null);
	const topic = $derived(asked ?? (viewport.panes ? topics[0] : null));
	const Part = $derived(topic?.part);
</script>

<Split small label={t('caller.settings.title')} open={!!topic}>
	{#snippet list()}
		<nav aria-label={t('caller.settings.title')}>
			{#if !viewport.panes}<h1 tabindex="-1">{t('caller.settings.title')}</h1>{/if}
			{#each topics as x (x.id)}
				<a href={link('/phone/settings/' + x.id)} aria-current={topic?.id === x.id ? 'page' : undefined}
					>{t(x.key)}</a
				>
			{/each}
		</nav>
	{/snippet}
	{#snippet side()}
		<div class="topic">
			<header>
				{#if !viewport.panes}
					<IconBtn
						label={t('caller.back')}
						glyph="back"
						onclick={() =>
							// eslint-disable-next-line svelte/no-navigation-without-resolve
							void goto(link('/phone/settings'))}
					/>
				{/if}
				{#if topic}<h1 tabindex="-1">{t(topic.key)}</h1>{/if}
			</header>
			{#if Part}<Part />{/if}
		</div>
	{/snippet}
</Split>

<style>
	nav {
		display: grid;
	}
	a {
		display: flex;
		align-items: center;
		min-height: 48px;
		padding: 0 var(--np-space-3);
		border-radius: 10px;
		color: var(--np-ink);
		font-size: 15px;
		font-weight: 500;
		text-decoration: none;
	}
	a[aria-current='page'] {
		background: var(--np-hover);
	}
	a:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	.topic {
		max-width: 820px;
		/* The title on the line of the first topic beside it */
		padding: 10px 44px var(--np-space-7);
	}
	header {
		display: flex;
		align-items: center;
		gap: var(--np-space-2);
		min-height: var(--np-touch);
		margin-bottom: var(--np-space-3);
	}
	h1 {
		margin: 0;
		font: 600 30px/36px var(--np-font-display);
		letter-spacing: -0.01em;
		outline: none;
	}
	nav h1 {
		padding: var(--np-space-3);
		font-size: var(--np-size-4);
		line-height: var(--np-line-4);
	}
	@media (hover: hover) {
		a:hover {
			background: var(--np-hover);
		}
	}
	@media (max-width: 1099px) {
		.topic {
			padding: 10px var(--np-space-5) var(--np-space-6);
		}
	}
	@media (max-width: 719px) {
		.topic {
			padding: var(--np-space-2) var(--np-space-4) var(--np-space-5);
		}
		h1 {
			font-size: var(--np-size-4);
			line-height: var(--np-line-4);
		}
	}
</style>
