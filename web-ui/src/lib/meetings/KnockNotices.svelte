<!--
  Who waits to be let into one of the person's meetings while nobody who
  runs it is there: each with Admit and Deny, and the way into the meeting.
  At the top edge beside the bell, so it covers neither the search, toasts
  nor a call's buttons. It stays
  until they were answered, gave up or somebody closes it. The console and
  the web caller mount it once; the meeting page has its own people list.
-->
<script lang="ts">
	import { onMount } from 'svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { link } from '#lib/nav.ts';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import { poll } from '#lib/state/live.ts';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import { announce } from '#lib/ui/announce.svelte.ts';
	import { portal } from '#lib/ui/portal.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import { Knocks, type Waiting } from './knocks.svelte.ts';
	import { meetingTitle } from './meetings.ts';

	/** More than these wait in one line with the way into the meeting */
	const SHOWN = 3;
	const REFRESH_MS = 30_000;

	const knocks = new Knocks();
	let busy = $state('');
	let said = new Set<string>();

	const waiting = $derived(knocks.waiting);
	const shown = $derived(waiting.slice(0, SHOWN));
	const more = $derived(waiting.length - shown.length);
	const some = $derived(waiting.length > 0);

	const title = (w: Waiting) =>
		w.meeting.kind === 'personal'
			? t('meetings.personal_heading')
			: meetingTitle({ ...w.meeting, organiser: null }, t);

	onMount(() => {
		void knocks.load().catch(() => undefined);
		return onConsoleEvents((ev) => knocks.event(ev));
	});
	$effect(() => {
		if (some) return poll(() => knocks.load(), { every: REFRESH_MS, immediate: false, essential: true });
	});
	$effect(() => {
		for (const w of waiting)
			if (!said.has(w.id)) announce(t('meetings.knock_said', { name: w.name, title: title(w) }));
		said = new Set(waiting.map((w) => w.id));
	});

	async function answer(w: Waiting, action: 'admit' | 'deny') {
		busy = w.id;
		try {
			await knocks.answer(w, action);
			toast.success(t(action === 'admit' ? 'meet.done_admit' : 'meet.done_deny', { name: w.name }));
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('meet.action_failed'));
		} finally {
			busy = '';
		}
	}
</script>

{#if some}
	<section class="knocks" aria-labelledby="knocks-title" data-layer-live {@attach portal}>
		<h2 id="knocks-title">{t('meetings.knock_title')}</h2>
		<ul>
			{#each shown as w (w.id)}
				<li class="knock" data-participant={w.id}>
					<div class="who">
						<span class="name"
							>{#if w.via === 'phone'}<Icon name="call" />{/if}{w.name}</span
						>
						<a href={link(`/meet/${w.meeting.link}`)}>{title(w)}</a>
					</div>
					<div class="answers">
						<Button
							class="knock-admit"
							size="sm"
							icon={ICONS.approve}
							busy={busy === w.id}
							onclick={() => void answer(w, 'admit')}>{t('meet.admit')}</Button
						>
						<Button
							class="knock-deny"
							size="sm"
							variant="ghost"
							icon={ICONS.reject}
							disabled={busy === w.id}
							onclick={() => void answer(w, 'deny')}>{t('meet.deny')}</Button
						>
					</div>
				</li>
			{/each}
		</ul>
		{#if more > 0}<p class="more">{t('meetings.knock_more', { count: formatNumber(more) })}</p>{/if}
		<IconButton class="knock-close" icon="close" label={t('common.close')} onclick={() => knocks.close()} />
	</section>
{/if}

<style>
	.knocks {
		position: fixed;
		inset-block-start: calc(var(--space-4) + env(safe-area-inset-top, 0px));
		inset-inline-end: calc(var(--space-4) + 56px);
		z-index: var(--layer-toast);
		box-sizing: border-box;
		width: min(440px, calc(100vw - 2 * var(--space-4)));
		padding: var(--space-3);
		padding-inline-end: var(--space-7, 3rem);
		border: 1px solid var(--float-line);
		border-radius: var(--float-radius);
		background: var(--bg-float);
		color: var(--text);
	}
	@media (max-width: 767px) {
		.knocks {
			inset-inline-end: var(--space-4);
		}
	}
	h2 {
		margin: 0 0 var(--space-2);
		font-size: var(--text-base);
	}
	.knocks > :global(.knock-close) {
		position: absolute;
		inset-block-start: var(--space-2);
		inset-inline-end: var(--space-2);
	}
	ul {
		display: grid;
		gap: var(--space-3);
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.knock {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2) var(--space-3);
	}
	.who {
		flex: 1 1 10rem;
		min-width: 0;
		display: grid;
	}
	.name {
		display: flex;
		align-items: center;
		gap: var(--space-1);
		overflow-wrap: anywhere;
	}
	.answers {
		display: flex;
		gap: var(--space-1);
	}
	.more {
		margin: var(--space-2) 0 0;
		color: var(--text-muted);
	}
</style>
