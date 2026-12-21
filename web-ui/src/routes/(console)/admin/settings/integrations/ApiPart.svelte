<!--
  API (/developer, every signed-in account): how a program reaches the
  phone system. It links the OpenAPI description, names the addresses of
  the API, the events socket and the MCP endpoint, lists the catalogue of
  events that webhooks and the socket send with an example of each, and,
  with route.view, the route points whose calls an application decides.
-->
<script lang="ts">
	import SettingsMore from '#lib/settings/SettingsMore.svelte';
	import { listEventTypes, type EventType } from '#lib/api/webhooks.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import {
		GROUP_KEY,
		apiURL,
		eventsSocketURL,
		groupEvents,
		mcpURL,
		prettyJSON
	} from '#lib/integrations/webhooks.ts';
	import { link } from '#lib/nav.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CodeBlock from '#lib/ui/CodeBlock.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import States from '#lib/ui/States.svelte';
	import ValueCopy from '#lib/ui/ValueCopy.svelte';
	import RoutePoints from './api/RoutePoints.svelte';

	const allowed = $derived(can('token.create') || can('integration.view') || can('server.config'));
	const origin = typeof location === 'undefined' ? '' : location.origin;

	let types = $state.raw<EventType[]>([]);
	let loading = $state(true);
	let loadError = $state<string | null>(null);

	async function load() {
		loading = true;
		try {
			types = await listEventTypes();
			loadError = null;
		} catch (err) {
			loadError = err instanceof Error && err.message ? err.message : t('api_page.events_failed');
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		if (!allowed) return;
		void load();
	});

	/** The header people copy into their program, in the middle of the sentence that explains it */
	const TOKEN_HEADER = 'Authorization: Bearer npt_…';
	const tokenNote = $derived(t('api_page.token_note', { header: '\n' }).split('\n'));

	const groups = $derived(groupEvents(types));
</script>

{#snippet baseValue()}<ValueCopy value={apiURL(origin)} label={t('api_page.base')} />{/snippet}
{#snippet socketValue()}<ValueCopy value={eventsSocketURL(origin)} label={t('api_page.socket')} />{/snippet}
{#snippet mcpValue()}<ValueCopy value={mcpURL(origin)} label={t('api_page.mcp')} />{/snippet}

{#if allowed}
	<section class="settings-part api-page" id="api-reference" aria-labelledby="api-reference-title">
		<div class="page-head">
			<h3 class="part-title" id="api-reference-title">{t('server.nav.api')}</h3>
			<div class="page-actions">
				<Button class="open-spec" icon="description" href={link('/api/openapi.json')}
					>{t('api_page.open_spec')}</Button
				>
			</div>
		</div>

		<section class="section" aria-labelledby="api-connect">
			<h4 id="api-connect">{t('api_page.connect')}</h4>
			<Facts
				label={t('api_page.connect')}
				items={[
					{ label: t('api_page.base'), value: baseValue },
					{ label: t('api_page.socket'), value: socketValue },
					{ label: t('api_page.mcp'), value: mcpValue }
				]}
			/>
			<p class="section-note">
				{tokenNote[0]}<code class="mono" dir="ltr">{TOKEN_HEADER}</code>{tokenNote[1]}
			</p>
			{#if can('token.create')}
				<p class="section-note">
					<a href={link('/admin/settings/integrations#api-tokens')}>{t('api_page.tokens_link')}</a>
				</p>
			{/if}
		</section>

		<SettingsMore id="api-events" title={t('api_page.events')} wide>
			<section class="section" aria-label={t('api_page.events')}>
				<p class="section-note">{t('api_page.events_note')}</p>
				{#if loading && !types.length}
					<States kind="loading" message={t('api_page.events_loading')} />
				{:else if loadError}
					<States kind="error" message={loadError} onretry={() => void load()} />
				{:else if !types.length}
					<States kind="empty" message={t('api_page.events_empty')} />
				{:else}
					{#each groups as g (g.group)}
						<p class="group-title">{t(GROUP_KEY[g.group] ?? g.group)}</p>
						{#each g.types as ev (ev.type)}
							<Disclosure level={4} title={ev.type} meta={ev.description} class="event-type">
								<CodeBlock title={t('api_page.example', { type: ev.type })} code={prettyJSON(ev.example)} />
							</Disclosure>
						{/each}
					{/each}
				{/if}
			</section>
		</SettingsMore>

		{#if can('route.view')}
			<RoutePoints />
		{/if}
	</section>
{/if}

<style>
	.mono {
		font-family: var(--font-mono);
	}
	/* What an event says stands next to its name, not at the far end of the row */
	.api-page :global(.event-type > summary) {
		flex-wrap: wrap;
		column-gap: var(--space-3);
		row-gap: 0;
	}
	.api-page :global(.event-type .summary-meta) {
		margin-inline-start: 0;
		max-width: var(--measure);
	}
	.group-title {
		margin: var(--space-5) 0 var(--space-2);
		font-size: var(--text-md);
	}
</style>
