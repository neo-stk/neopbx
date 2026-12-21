<!--
  Add or change a forwarding exception: a name, the callers it takes, the
  number they called, days and hours, and where the calls go.
-->
<script lang="ts">
	import {
		createException,
		updateException,
		type ExceptionFields,
		type ForwardException
	} from '#lib/api/forwarding.ts';
	import { formatWeekday } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import {
		WEEKDAYS,
		hoursProblem,
		targetForm,
		targetIncomplete,
		targetOf,
		type TargetForm
	} from './forwarding.ts';
	import TargetPicker, { type BoxChoice, type ExtensionChoice } from './TargetPicker.svelte';

	interface Props {
		extensionId: string;
		exception: ForwardException | null;
		extensions: readonly ExtensionChoice[];
		/** The mailboxes the exception may name */
		boxes?: readonly BoxChoice[];
		onclose: () => void;
		onsaved: () => void;
	}

	let { extensionId, exception, extensions, boxes = [], onclose, onsaved }: Props = $props();

	interface Values {
		name: string;
		caller_pattern: string;
		did: string;
		days: number[];
		from: string;
		to: string;
		target: TargetForm;
	}

	/* svelte-ignore state_referenced_locally */
	const start = exception;
	const form = createForm<Values>({
		initial: {
			name: start?.name ?? '',
			caller_pattern: start?.caller_pattern ?? '',
			did: start?.did ?? '',
			days: start?.hours.days ?? [],
			from: start?.hours.from ?? '',
			to: start?.hours.to ?? '',
			target: start ? targetForm(start.destination) : { kind: 'extension', extension: '', number: '' }
		},
		validate: (v) => {
			const hours = hoursProblem({ days: v.days, from: v.from, to: v.to });
			return {
				from: hours ? t(hours) : '',
				target: targetIncomplete(v.target) ? t('forwarding.target_missing') : ''
			};
		},
		submit: async (v) => {
			const body: ExceptionFields = {
				name: v.name.trim(),
				caller_pattern: v.caller_pattern.trim(),
				did: v.did.trim(),
				hours: { days: v.days, from: v.from, to: v.to },
				destination: targetOf(v.target) ?? { kind: 'my_mobile', id: '' }
			};
			if (start) await updateException(extensionId, start.id, { ...body, position: start.position });
			else await createException(extensionId, body);
			onsaved();
			onclose();
		}
	});

	function toggleDay(day: number, on: boolean) {
		const rest = form.values.days.filter((d) => d !== day);
		form.values.days = (on ? [...rest, day] : rest).sort((a, b) => a - b);
	}
</script>

<Sheet
	class="exception-sheet"
	title={start ? t('forwarding.exception_edit_title') : t('forwarding.exception_add_title')}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field label={t('forwarding.exception_name')} hint={t('forwarding.exception_name_hint')}>
			{#snippet children(f)}<Input
					{...f}
					data-autofocus
					maxlength={80}
					bind:value={form.values.name}
				/>{/snippet}
		</Field>
		<Field label={t('forwarding.caller_pattern')} hint={t('forwarding.caller_pattern_hint')} width="medium">
			{#snippet children(f)}<Input
					{...f}
					class="caller-pattern"
					autocomplete="off"
					bind:value={form.values.caller_pattern}
				/>{/snippet}
		</Field>
		<Field label={t('forwarding.did')} hint={t('forwarding.did_hint')} width="medium">
			{#snippet children(f)}<Input
					{...f}
					type="tel"
					autocomplete="off"
					bind:value={form.values.did}
				/>{/snippet}
		</Field>
		<FormSection title={t('forwarding.hours_title')}>
			<p class="note">{t('forwarding.hours_note')}</p>
			<div class="days">
				{#each WEEKDAYS as d (d)}
					<Checkbox
						inline
						label={formatWeekday(d % 7, { short: true, words: true })}
						checked={form.values.days.includes(d)}
						onchange={(e) => toggleDay(d, e.currentTarget.checked)}
					/>
				{/each}
			</div>
			<div class="times">
				<Field label={t('forwarding.from')} error={form.errors.from} width="short">
					{#snippet children(f)}<Input
							{...f}
							type="time"
							class="from-time"
							bind:value={form.values.from}
						/>{/snippet}
				</Field>
				<Field label={t('forwarding.to')} width="short">
					{#snippet children(f)}<Input
							{...f}
							type="time"
							class="to-time"
							bind:value={form.values.to}
						/>{/snippet}
				</Field>
			</div>
		</FormSection>
		<FormSection title={t('forwarding.exception_destination')}>
			<TargetPicker
				class="exception-target"
				label={t('forwarding.send_to')}
				bind:value={form.values.target}
				{extensions}
				{boxes}
				selfId={extensionId}
				ruleKinds={false}
				error={form.errors.target}
			/>
		</FormSection>
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{start ? t('forwarding.exception_save') : t('forwarding.exception_add')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
	}
	.days {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2) var(--space-4);
		margin-block-end: var(--space-3);
	}
	.times {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-3);
	}
</style>
