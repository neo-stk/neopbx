<!--
  The status of one extension: what it is now (busy while a call goes on),
  its message and its end, and the form that sets a new one for a while
  or without an end. The dial codes that set each status stand below.
-->
<script lang="ts">
	import {
		STATUSES,
		setStatus,
		type ExtensionStatus,
		type StatusNames,
		type StatusValue
	} from '#lib/api/forwarding.ts';
	import { formatDateTime, formatDuration } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Radio from '#lib/ui/Radio.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Status from '#lib/ui/Status.svelte';
	import { DURATIONS, statusLabel, statusMark } from './forwarding.ts';

	interface Props {
		extensionId: string;
		/** null for somebody who may set it and not see it: only the form shows */
		status: ExtensionStatus | null;
		names: StatusNames;
		/** Dial codes by status, from the feature code table */
		codes: Map<string, string>;
		writable: boolean;
		onchanged: (s: ExtensionStatus) => void;
	}

	let { extensionId, status, names, codes, writable, onchanged }: Props = $props();

	const uid = $props.id();
	// The form starts from the status as it was loaded
	// svelte-ignore state_referenced_locally
	let next = $state<StatusValue>(status?.status ?? 'available');
	// svelte-ignore state_referenced_locally
	let message = $state(status?.message ?? '');
	let duration = $state(0);
	let busy = $state(false);
	let result = $state<{ tone: 'ok' | 'error'; text: string } | null>(null);

	const label = (s: StatusValue) => statusLabel(s, names, t);
	const mark = $derived(status && statusMark(status));
	const durationOptions = $derived(
		DURATIONS.map((d) => ({ value: d, label: d === 0 ? t('forwarding.duration_none') : formatDuration(d) }))
	);

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (busy) return;
		busy = true;
		result = null;
		try {
			const saved = await setStatus(extensionId, {
				status: next,
				message: message.trim(),
				...(duration ? { duration_seconds: duration } : {})
			});
			result = {
				tone: 'ok',
				text: t('forwarding.status_set', { status: statusLabel(saved.status, saved.names, t) })
			};
			onchanged(saved);
		} catch (err) {
			result = {
				tone: 'error',
				text: err instanceof Error && err.message ? err.message : t('forwarding.action_failed')
			};
		} finally {
			busy = false;
		}
	}
</script>

<section class="section status-section" aria-labelledby="{uid}-title">
	<h2 id="{uid}-title">{t('forwarding.status_title')}</h2>
	{#if status && mark}
		<p class="now">
			<Status tone={mark.tone} label={mark.busy ? t('forwarding.busy_now') : label(status.status)} />
			{#if mark.busy}<span class="muted">{t('forwarding.busy_note', { status: label(status.status) })}</span
				>{/if}
		</p>
		{#if status.message}<p class="message">{status.message}</p>{/if}
	{/if}
	{#if status?.until}
		<p class="muted until">
			{t('forwarding.until_line', {
				at: formatDateTime(status.until),
				status: label(status.revert_to as StatusValue)
			})}
		</p>
	{/if}

	{#if writable}
		<form class="status-form" onsubmit={save} novalidate>
			<fieldset class="choices" role="radiogroup" aria-labelledby="{uid}-choices">
				<legend id="{uid}-choices">{t('forwarding.new_status')}</legend>
				{#each STATUSES as s (s)}
					<Radio
						name="{uid}-status"
						value={s}
						bind:group={next}
						label={label(s)}
						noTranslateLabel={s === 'custom_1' || s === 'custom_2'}
						hint={codes.get(s) ? t('forwarding.dial_code_hint', { code: codes.get(s) ?? '' }) : undefined}
					/>
				{/each}
			</fieldset>
			<Field label={t('forwarding.message')} hint={t('forwarding.message_hint')}>
				{#snippet children(f)}<Input
						{...f}
						class="status-message"
						maxlength={120}
						bind:value={message}
					/>{/snippet}
			</Field>
			<Field label={t('forwarding.duration')} hint={t('forwarding.duration_hint')} width="medium">
				{#snippet children(f)}<Select
						{...f}
						class="status-duration"
						options={durationOptions}
						bind:value={duration}
					/>{/snippet}
			</Field>
			<div class="actions">
				<Button type="submit" class="set-status" icon="check" {busy}>{t('forwarding.set_status')}</Button>
				<FormStatus message={result?.text ?? ''} tone={result?.tone ?? 'neutral'} />
			</div>
		</form>
	{/if}
</section>

<style>
	.status-section h2 {
		margin: 0 0 var(--space-3);
		font-size: var(--text-md);
	}
	.now {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
		margin: 0 0 var(--space-2);
	}
	.message {
		margin: 0 0 var(--space-2);
		max-width: var(--measure);
		overflow-wrap: anywhere;
	}
	.muted {
		color: var(--text-muted);
	}
	.until {
		margin: 0 0 var(--space-3);
	}
	.status-form {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		max-width: var(--measure);
		margin-block-start: var(--space-4);
	}
	.choices {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		margin: 0;
		padding: 0;
		border: 0;
	}
	.choices legend {
		padding: 0;
		margin-block-end: var(--space-2);
		font-weight: var(--strong);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
	}
</style>
