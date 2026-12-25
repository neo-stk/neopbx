<!--
  Add or change a webhook (integration.edit): a name, the address, the
  events by group from the catalogue (GET /api/event-types), the
  department whose events it gets, private networks it may reach, and
  whether it is on. Saving may ask for the password again (step-up). A new
  webhook, and a new secret from the page, show the signing secret once:
  pass `secret` to open the sheet on it.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import type { Department } from '#lib/api/departments.ts';
	import {
		createWebhook,
		listEventTypes,
		updateWebhook,
		type EventType,
		type Webhook,
		type WebhookWithSecret
	} from '#lib/api/webhooks.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { GROUP_KEY, formatNetworks, groupEvents, parseNetworks } from '#lib/integrations/webhooks.ts';
	import { withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import ValueField from '#lib/ui/ValueField.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';

	interface Props {
		webhook?: Webhook | null;
		/** Open on a secret to show it once */
		secret?: WebhookWithSecret | null;
		departments: readonly Department[];
		onclose: () => void;
		onsaved: (result: { webhook: Webhook; secret: string }) => void;
	}

	let { webhook = null, secret = null, departments, onclose, onsaved }: Props = $props();

	let types = $state.raw<EventType[]>([]);
	let typesFailed = $state(false);

	$effect(() => {
		if (secret) return;
		const ctrl = new AbortController();
		listEventTypes(ctrl.signal).then(
			(list) => (types = list),
			(err: unknown) => {
				if (!(err instanceof DOMException)) typesFailed = true;
			}
		);
		return () => ctrl.abort();
	});

	const groups = $derived(groupEvents(types, true));

	const form = createForm({
		initial: untrack(() => ({
			name: webhook?.name ?? '',
			url: webhook?.url ?? '',
			events: [...(webhook?.events ?? [])],
			department_id: webhook?.department_id ?? '',
			networks: formatNetworks(webhook?.allowed_networks ?? []),
			enabled: webhook?.enabled ?? true,
			send_sentiment: webhook?.send_sentiment ?? false
		})),
		validate: (v) => ({
			name: v.name.trim() ? undefined : t('webhooks.name_required'),
			url: /^https?:\/\/\S+$/i.test(v.url.trim()) ? undefined : t('webhooks.url_required'),
			events: v.events.length ? undefined : t('webhooks.events_required')
		}),
		submit: async (v) => {
			const body = {
				name: v.name.trim(),
				url: v.url.trim(),
				events: v.events,
				department_id: v.department_id,
				allowed_networks: parseNetworks(v.networks),
				enabled: v.enabled,
				send_sentiment: v.send_sentiment
			};
			if (webhook) {
				const saved = await withStepUp(() => updateWebhook(webhook.id, body));
				onsaved({ webhook: saved, secret: '' });
			} else {
				onsaved(await withStepUp(() => createWebhook(body)));
			}
		}
	});

	const deptOptions = $derived([
		{ value: '', label: t('webhooks.all_departments') },
		...departments.map((d) => ({ value: d.id, label: d.name }))
	]);

	function toggle(type: string, on: boolean) {
		const rest = form.values.events.filter((x) => x !== type);
		form.values.events = on ? [...rest, type] : rest;
	}

	function toggleGroup(list: EventType[], on: boolean) {
		const names = list.map((x) => x.type);
		const rest = form.values.events.filter((x) => !names.includes(x));
		form.values.events = on ? [...rest, ...names] : rest;
	}
</script>

<Sheet
	class="webhook-sheet"
	title={secret ? t('webhooks.secret_title') : webhook ? t('webhooks.edit_title') : t('webhooks.add_title')}
	subtitle={secret ? secret.webhook.name : webhook?.name}
	status={secret ? undefined : form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	{#if secret}
		<div class="secret">
			<Notice tone="warning" role="status" message={t('webhooks.secret_once')} />
			<ValueField value={secret.secret} label={t('webhooks.secret_label')} />
			<p class="note">{t('webhooks.secret_use')}</p>
		</div>
	{:else}
		<form id={form.id} onsubmit={form.onsubmit} novalidate>
			{#if webhook?.presence_stopped}
				<Notice tone="warning" message={t('webhooks.presence_stopped_hint')} />
			{/if}
			<Field label={t('webhooks.name')} error={form.errors.name} required>
				{#snippet children(f)}<Input
						{...f}
						data-autofocus
						maxlength={80}
						bind:value={form.values.name}
					/>{/snippet}
			</Field>
			<Field label={t('webhooks.url')} hint={t('webhooks.url_hint')} error={form.errors.url} required>
				{#snippet children(f)}<Input
						{...f}
						type="url"
						inputmode="url"
						spellcheck="false"
						bind:value={form.values.url}
					/>{/snippet}
			</Field>
			<Field label={t('webhooks.department')} hint={t('webhooks.department_hint')} width="medium">
				{#snippet children(f)}<Select
						{...f}
						options={deptOptions}
						bind:value={form.values.department_id}
					/>{/snippet}
			</Field>
			<FormSection title={t('webhooks.events')}>
				<p class="note">{t('webhooks.events_chosen', { count: formatNumber(form.values.events.length) })}</p>
				{#if form.errors.events}<p class="error" role="alert">{form.errors.events}</p>{/if}
				{#if typesFailed}<p class="error" role="alert">{t('webhooks.types_failed')}</p>{/if}
				{#each groups as g (g.group)}
					{@const all = g.types.every((x) => form.values.events.includes(x.type))}
					<fieldset class="area">
						<legend>{t(GROUP_KEY[g.group] ?? g.group)}</legend>
						<Checkbox
							label={t('webhooks.all_of_group')}
							checked={all}
							onchange={(e) => toggleGroup(g.types, e.currentTarget.checked)}
						/>
						{#each g.types as ev (ev.type)}
							<Checkbox
								label={ev.type}
								hint={ev.description}
								checked={form.values.events.includes(ev.type)}
								onchange={(e) => toggle(ev.type, e.currentTarget.checked)}
							/>
						{/each}
					</fieldset>
				{/each}
			</FormSection>
			<FormSection title={t('webhooks.delivery')}>
				{#if form.values.events.includes('call.record') || form.values.send_sentiment}
					<Checkbox
						label={t('speech.send_sentiment')}
						hint={t('webhooks.send_sentiment_hint')}
						bind:checked={form.values.send_sentiment}
					/>
				{/if}
				<Field label={t('webhooks.networks')} hint={t('webhooks.networks_hint')}>
					{#snippet children(f)}<Textarea
							{...f}
							rows={3}
							spellcheck="false"
							bind:value={form.values.networks}
						/>{/snippet}
				</Field>
				<Checkbox
					label={t('webhooks.enabled')}
					hint={t('webhooks.enabled_hint')}
					bind:checked={form.values.enabled}
				/>
			</FormSection>
		</form>
	{/if}
	{#snippet footer()}
		{#if secret}
			<Button variant="primary" onclick={onclose}>{t('common.close')}</Button>
		{:else}
			<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
			<Button variant="primary" type="submit" form={form.id} busy={form.busy}
				>{webhook ? t('webhooks.save') : t('webhooks.create')}</Button
			>
		{/if}
	{/snippet}
</Sheet>

<style>
	.secret {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		max-width: var(--measure);
	}
	.note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.secret .note {
		margin: 0;
	}
	.error {
		margin: 0 0 var(--space-3);
		color: var(--danger);
	}
	.area {
		min-width: 0;
		margin: 0 0 var(--space-4);
		padding: 0;
		border: 0;
	}
	.area legend {
		margin-bottom: var(--space-1);
		padding: 0;
		font-weight: var(--strong);
	}
</style>
