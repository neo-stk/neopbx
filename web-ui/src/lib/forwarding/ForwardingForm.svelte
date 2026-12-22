<!--
  The forwarding settings of one extension: per status (one tab each)
  whether the devices and the mobile ring, for how long, call waiting,
  push, ring groups, queue logins, and where calls go on no answer, busy
  and not registered, for callers of the server and from outside. Below,
  the statuses the department's office hours set,
  the mobile number "my mobile" rings and the extension's own names of
  the custom statuses. One save for all of it (PATCH .../forwarding).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		STATUSES,
		getForwarding,
		updateForwarding,
		type Forwarding,
		type HoursStatuses,
		type StatusNames,
		type StatusValue
	} from '#lib/api/forwarding.ts';
	import type { DestinationOption } from '#lib/api/trunks.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import SaveBar from '#lib/ui/SaveBar.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import Tabs from '#lib/ui/Tabs.svelte';
	import { FormError, createForm } from '#lib/ui/form.svelte.ts';
	import {
		CONDITIONS,
		firstIncomplete,
		profileForm,
		profileOf,
		statusLabel,
		type Condition,
		type ProfileForm
	} from './forwarding.ts';
	import TargetPicker, { type BoxChoice, type ExtensionChoice } from './TargetPicker.svelte';

	interface Props {
		forwarding: Forwarding;
		/** The server's names of the custom statuses */
		serverNames: StatusNames;
		extensions: readonly ExtensionChoice[];
		/** The mailboxes a rule may name */
		boxes?: readonly BoxChoice[];
		/** The queues, ring groups, menus and other places a rule may name */
		places?: readonly DestinationOption[];
		writable: boolean;
		/** With what is saved now: after this form's save, or when someone else changed it meanwhile */
		onsaved: (f: Forwarding) => void;
	}

	let { forwarding, serverNames, extensions, boxes = [], places = [], writable, onsaved }: Props = $props();

	interface Values {
		mobile_number: string;
		mobile_confirm: boolean;
		custom_1_name: string;
		custom_2_name: string;
		profiles: ProfileForm[];
		office_hours: HoursStatuses;
	}

	const valuesOf = (f: Forwarding): Values => ({
		mobile_number: f.mobile_number,
		mobile_confirm: f.mobile_confirm,
		custom_1_name: f.custom_1_name,
		custom_2_name: f.custom_2_name,
		profiles: f.profiles.map(profileForm),
		office_hours: { ...f.office_hours }
	});

	const form = createForm<Values>({
		initial: untrack(() => valuesOf(forwarding)),
		validate: (v: Values) => {
			const own: StatusNames = {
				custom_1: v.custom_1_name.trim() || serverNames.custom_1,
				custom_2: v.custom_2_name.trim() || serverNames.custom_2
			};
			for (const p of v.profiles) {
				const where = firstIncomplete(p);
				if (where)
					return { profiles: t('forwarding.target_incomplete', { status: statusLabel(p.status, own, t) }) };
				if (p.no_answer_seconds !== 0 && (p.no_answer_seconds < 5 || p.no_answer_seconds > 600))
					return { profiles: t('forwarding.ring_seconds_invalid') };
			}
			return null;
		},
		submit: async (v) => {
			const id = forwarding.extension_id;
			// On the version it was loaded at: a change someone made since, an
			// admin or the person in another tab, is not overwritten (#2440)
			const saved = await updateForwarding(
				id,
				{
					mobile_number: v.mobile_number.trim(),
					mobile_confirm: v.mobile_confirm,
					custom_1_name: v.custom_1_name.trim(),
					custom_2_name: v.custom_2_name.trim(),
					profiles: v.profiles.map(profileOf),
					office_hours: v.office_hours
				},
				forwarding.updated_at
			).catch(async (err: unknown) => {
				if (err instanceof ApiError && err.code === 'changed_meanwhile') {
					// Show what holds now, and say so; the next save is on that version
					const now = await getForwarding(id).catch(() => null);
					if (now) {
						onsaved(now);
						form.reset(valuesOf(now));
					}
					throw new FormError(t('forwarding.changed_meanwhile'));
				}
				throw err instanceof Error ? err : new FormError(t('forwarding.save_failed'));
			});
			onsaved(saved);
			return valuesOf(saved);
		},
		savedMessage: t('forwarding.saved')
	});

	const names = $derived<StatusNames>({
		custom_1: form.values.custom_1_name.trim() || serverNames.custom_1,
		custom_2: form.values.custom_2_name.trim() || serverNames.custom_2
	});
	const label = (s: StatusValue): string => statusLabel(s, names, t);

	let tab = $state<string>('available');
	const tabs = $derived(STATUSES.map((s) => ({ id: s, label: label(s) })));

	const queueOptions = $derived([
		{ value: 'keep', label: t('forwarding.queues_keep') },
		{ value: 'log_in', label: t('forwarding.queues_log_in') },
		{ value: 'log_out', label: t('forwarding.queues_log_out') }
	]);
	const CONDITION_KEY: Record<Condition, string> = {
		no_answer: 'forwarding.when_no_answer',
		busy: 'forwarding.when_busy',
		unregistered: 'forwarding.when_unregistered'
	};
	const CONDITION_HINT: Record<Condition, string> = {
		no_answer: 'forwarding.when_no_answer_hint',
		busy: 'forwarding.when_busy_hint',
		unregistered: 'forwarding.when_unregistered_hint'
	};
	const HOURS_STATES = [
		{ state: 'open', key: 'incoming.step2_open' },
		{ state: 'break', key: 'forwarding.when_break' },
		{ state: 'closed', key: 'incoming.step4_closed' }
	] as const;
	const uid = $props.id();
</script>

<section class="section forwarding-form" aria-labelledby="{uid}-title">
	<h2 id="{uid}-title">{t('forwarding.rules_title')}</h2>
	<p class="section-note">{t('forwarding.rules_note')}</p>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<fieldset class="plain" disabled={!writable}>
			<Tabs {tabs} bind:value={tab} label={t('forwarding.rules_title')}>
				{#each form.values.profiles as p (p.status)}
					{#if p.status === tab}
						<div class="profile" data-status={p.status}>
							{#if p.status === 'dnd'}
								<p class="section-note">{t('forwarding.dnd_note')}</p>
							{:else}
								<Switch
									label={t('forwarding.ring_devices')}
									hint={t('forwarding.ring_devices_hint')}
									bind:checked={p.ring_devices}
								/>
								<Field
									label={t('forwarding.ring_seconds')}
									hint={t('forwarding.ring_seconds_hint')}
									width="short"
								>
									{#snippet children(f)}<Input
											{...f}
											class="ring-seconds"
											type="number"
											min={0}
											max={600}
											bind:value={p.no_answer_seconds}
										/>{/snippet}
								</Field>
								<Switch
									label={t('forwarding.ring_mobile')}
									hint={t('forwarding.ring_mobile_hint')}
									bind:checked={p.ring_mobile}
								/>
								<Switch
									label={t('forwarding.multiple_calls')}
									hint={t('forwarding.multiple_calls_hint')}
									bind:checked={p.accept_multiple_calls}
								/>
							{/if}
							<Switch label={t('forwarding.push')} hint={t('forwarding.push_hint')} bind:checked={p.push} />
							<Switch label={t('forwarding.ignore_ring_groups')} bind:checked={p.ignore_ring_group_calls} />
							<Field label={t('forwarding.queues')} hint={t('forwarding.queues_hint')} width="medium">
								{#snippet children(f)}<Select {...f} options={queueOptions} bind:value={p.queues} />{/snippet}
							</Field>
							{#each CONDITIONS as c (c)}
								<FormSection title={t(CONDITION_KEY[c])}>
									<p class="section-note">{t(CONDITION_HINT[c])}</p>
									<Checkbox class="same-{c}" label={t('forwarding.same_for_all')} bind:checked={p.same[c]} />
									{#if p.same[c]}
										<TargetPicker
											class="rule-{c}-internal"
											label={t('forwarding.all_callers', { when: t(CONDITION_KEY[c]) })}
											bind:value={p.rules[c].internal}
											{extensions}
											{boxes}
											{places}
											selfId={forwarding.extension_id}
										/>
									{:else}
										<TargetPicker
											class="rule-{c}-internal"
											label={t('forwarding.internal_callers', { when: t(CONDITION_KEY[c]) })}
											bind:value={p.rules[c].internal}
											{extensions}
											{boxes}
											{places}
											selfId={forwarding.extension_id}
										/>
										<TargetPicker
											class="rule-{c}-external"
											label={t('forwarding.external_callers', { when: t(CONDITION_KEY[c]) })}
											bind:value={p.rules[c].external}
											{extensions}
											{boxes}
											{places}
											selfId={forwarding.extension_id}
										/>
									{/if}
								</FormSection>
							{/each}
						</div>
					{/if}
				{/each}
			</Tabs>
			{#if form.errors.profiles}<p class="form-error" role="alert">{form.errors.profiles}</p>{/if}

			{#if forwarding.has_office_hours || form.values.office_hours.enabled}
				<FormSection title={t('ivr.hours_title')}>
					<Switch
						class="follow-hours"
						label={t('forwarding.follow_hours')}
						hint={t('forwarding.follow_hours_hint')}
						bind:checked={form.values.office_hours.enabled}
					/>
					{#if form.values.office_hours.enabled}
						{#each HOURS_STATES as h (h.state)}
							<Field label={t(h.key)} width="medium">
								{#snippet children(f)}<Select
										{...f}
										class="hours-{h.state}"
										options={STATUSES.map((s) => ({ value: s, label: label(s) }))}
										bind:value={form.values.office_hours[h.state]}
									/>{/snippet}
							</Field>
						{/each}
					{/if}
				</FormSection>
			{/if}

			<FormSection title={t('forwarding.mobile_title')}>
				<Field
					label={t('forwarding.mobile_number')}
					hint={t('forwarding.mobile_number_hint')}
					error={form.errors.mobile_number}
					width="medium"
				>
					{#snippet children(f)}<Input
							{...f}
							class="mobile-number"
							type="tel"
							inputmode="tel"
							autocomplete="tel"
							bind:value={form.values.mobile_number}
						/>{/snippet}
				</Field>
				<Switch
					label={t('forwarding.mobile_confirm')}
					hint={t('forwarding.mobile_confirm_hint')}
					bind:checked={form.values.mobile_confirm}
				/>
			</FormSection>

			<FormSection title={t('forwarding.names_title')}>
				<p class="section-note">{t('forwarding.names_note')}</p>
				<Field label={t('forwarding.name_custom_1')} width="medium">
					{#snippet children(f)}<Input
							{...f}
							maxlength={40}
							placeholder={serverNames.custom_1 || t('forwarding.status_custom_1')}
							bind:value={form.values.custom_1_name}
						/>{/snippet}
				</Field>
				<Field label={t('forwarding.name_custom_2')} width="medium">
					{#snippet children(f)}<Input
							{...f}
							maxlength={40}
							placeholder={serverNames.custom_2 || t('forwarding.status_custom_2')}
							bind:value={form.values.custom_2_name}
						/>{/snippet}
				</Field>
			</FormSection>
		</fieldset>
	</form>
	{#if writable}<SaveBar label={t('forwarding.save')} {form} />{/if}
</section>

<style>
	.forwarding-form h2 {
		margin: 0 0 var(--space-2);
		font-size: var(--text-md);
	}
	.section-note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		max-width: var(--measure);
	}
	.plain {
		margin: 0;
		padding: 0;
		border: 0;
		min-width: 0;
	}
	.profile {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		max-width: var(--measure);
		padding-block: var(--space-3);
	}
	.form-error {
		margin: var(--space-2) 0;
		color: var(--danger);
	}
</style>
