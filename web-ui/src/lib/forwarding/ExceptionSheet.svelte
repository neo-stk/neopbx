<!--
  Add or change a forwarding exception: a name, the callers it takes, the
  number they called, when it applies (the department's office hours, or
  days and times of its own), where the calls go, and whether the
  extension rings when nobody answers there.
-->
<script lang="ts">
	import {
		HOURS_WHEN,
		createException,
		updateException,
		type ExceptionFields,
		type ForwardException,
		type ForwardHours
	} from '#lib/api/forwarding.ts';
	import type { DestinationOption } from '#lib/api/trunks.ts';
	import { formatWeekday } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import {
		WEEKDAYS,
		WHEN_KEY,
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
		/** The queues, ring groups, menus and other places it may name */
		places?: readonly DestinationOption[];
		/** The department has office hours of its own to follow */
		officeHours: boolean;
		onclose: () => void;
		onsaved: () => void;
	}

	let {
		extensionId,
		exception,
		extensions,
		boxes = [],
		places = [],
		officeHours,
		onclose,
		onsaved
	}: Props = $props();

	interface Values {
		name: string;
		caller_pattern: string;
		did: string;
		days: number[];
		from: string;
		to: string;
		when: ForwardHours['when'];
		skip_holidays: boolean;
		rebound: boolean;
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
			when: start?.hours.when ?? '',
			skip_holidays: start?.hours.skip_holidays ?? false,
			rebound: start?.rebound ?? false,
			target: start ? targetForm(start.destination) : { kind: 'extension', extension: '', number: '' }
		},
		validate: (v) => {
			const hours = v.when ? '' : hoursProblem({ from: v.from, to: v.to });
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
				hours: v.when
					? { days: [], from: '', to: '', when: v.when, skip_holidays: false }
					: { days: v.days, from: v.from, to: v.to, when: '', skip_holidays: v.skip_holidays },
				destination: targetOf(v.target) ?? { kind: 'my_mobile', id: '' },
				rebound: v.rebound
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
			{#if officeHours || form.values.when}
				<Field label={t('forwarding.applies')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							class="exception-when"
							options={HOURS_WHEN.map((w) => ({ value: w, label: t(WHEN_KEY[w]) }))}
							bind:value={form.values.when}
						/>{/snippet}
				</Field>
			{/if}
			{#if !form.values.when}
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
				{#if officeHours || form.values.skip_holidays}
					<Checkbox
						class="skip-holidays"
						label={t('forwarding.skip_holidays')}
						bind:checked={form.values.skip_holidays}
					/>
				{/if}
			{/if}
		</FormSection>
		<FormSection title={t('forwarding.exception_destination')}>
			<TargetPicker
				class="exception-target"
				label={t('forwarding.send_to')}
				bind:value={form.values.target}
				{extensions}
				{boxes}
				{places}
				selfId={extensionId}
				ruleKinds={false}
				error={form.errors.target}
			/>
			<Checkbox class="rebound" label={t('forwarding.rebound')} bind:checked={form.values.rebound} />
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
