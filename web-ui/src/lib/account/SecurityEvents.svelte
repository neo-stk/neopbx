<!--
  The newest sign-ins and security changes of one's own account
  (GET /api/me/security-events): what happened, when, from which address,
  and who did it when it was somebody else. Ten show at first.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { listMySecurityEvents, type SecurityEvent } from '#lib/api/me.ts';
	import { formatDateTime } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import States from '#lib/ui/States.svelte';
	import { eventKey, FIRST_EVENTS } from './security-events.ts';

	let events = $state.raw<SecurityEvent[] | null>(null);
	let error = $state<string | null>(null);
	let more = $state(false);

	async function load() {
		try {
			events = await listMySecurityEvents();
			error = null;
		} catch (err) {
			error = err instanceof Error && err.message ? err.message : t('account.events_failed');
		}
	}
	$effect(() => {
		untrack(() => void load());
	});

	const shown = $derived(more ? (events ?? []) : (events ?? []).slice(0, FIRST_EVENTS));
</script>

<section class="section account-part" id="activity" aria-labelledby="activity-title">
	<h2 id="activity-title">{t('account.events')}</h2>
	{#if error}
		<States kind="error" message={error} onretry={() => void load()} />
	{:else if events === null}
		<States kind="loading" message={t('sessions.loading')} lines={2} />
	{:else}
		<RowList label={t('account.events')}>
			{#each shown as e (e.id)}
				{#snippet sub()}
					{#if e.by_name}{t('account.events_by', { name: e.by_name })}{:else if e.ip}{t(
							'account.events_from',
							{
								ip: e.ip
							}
						)}{/if}
				{/snippet}
				{#snippet when()}<span class="when">{formatDateTime(e.at)}</span>{/snippet}
				<ListRow title={t(eventKey(e.action))} {sub} end={when} />
			{/each}
		</RowList>
		{#if !more && events.length > FIRST_EVENTS}
			<Button size="sm" variant="ghost" onclick={() => (more = true)}>{t('account.events_more')}</Button>
		{/if}
	{/if}
</section>

<style>
	.when {
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
