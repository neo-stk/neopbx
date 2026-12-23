<!--
  Add a recording rule or change one (recording.edit): what it applies to
  (the whole server, a department, a trunk, a queue, an extension or a
  conference room), the
  calls (direction), what happens (always, on demand, never), the
  announcement before a recording, whether the parties may control it,
  protection of an extension and how long its recordings are kept. Rules
  of the whole server and of trunks need a system role; the server checks.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import type { Department } from '#lib/api/departments.ts';
	import type { ExtensionChoice } from '#lib/api/ringgroups.ts';
	import {
		APPLIES,
		DIRECTIONS,
		MODES,
		createRule,
		updateRule,
		type RecordingRule,
		type TrunkChoice
	} from '#lib/api/recordings.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import {
		ANNOUNCE_HINT_KEY,
		ANNOUNCE_KEY,
		APPLIES_KEY,
		MODE_HINT_KEY,
		MODE_KEY,
		RULE_DIRECTION_KEY,
		days,
		ruleBody,
		ruleChanges,
		ruleProblem,
		announcementsFor,
		ruleValues,
		queueOptions,
		serverWide,
		takesKey,
		type QueueChoice
	} from '#lib/recordings/recordings.ts';
	import { StepUpCancelled, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		/** null adds one */
		rule: RecordingRule | null;
		extensions: readonly ExtensionChoice[];
		trunks: readonly TrunkChoice[];
		/** The queues the person may see; a queue rule picks one of its department's */
		queues: readonly QueueChoice[];
		departments: readonly Department[];
		/** The conference rooms the person may see */
		rooms: readonly QueueChoice[];
		/** Whether the person may make rules of the whole server (a system role) */
		systemWide: boolean;
		onclose: () => void;
		onsaved: (r: RecordingRule) => void;
	}

	let { rule, extensions, trunks, queues, rooms, departments, systemWide, onclose, onsaved }: Props =
		$props();

	const adding = untrack(() => rule === null);

	const appliesOptions = $derived(
		APPLIES.filter((a) => systemWide || !serverWide(a) || rule?.applies_to === a).map((a) => ({
			value: a,
			label: t(APPLIES_KEY[a])
		}))
	);
	const directionOptions = $derived(DIRECTIONS.map((d) => ({ value: d, label: t(RULE_DIRECTION_KEY[d]) })));
	const modeChoices = $derived(
		MODES.map((m) => ({ value: m, title: t(MODE_KEY[m]), description: t(MODE_HINT_KEY[m]) }))
	);
	const departmentOptions = $derived(departments.map((d) => ({ value: d.id, label: d.name })));
	const extensionOptions = $derived([
		{ value: '', label: t('recording_rules.pick_extension') },
		...extensions.map((x) => ({ value: x.id, label: `${x.number} ${x.name}`.trim() }))
	]);
	const roomOptions = $derived([
		{ value: '', label: t('recording_rules.pick_room') },
		...rooms.map((x) => ({ value: x.id, label: `${x.number} ${x.name}`.trim() }))
	]);
	const trunkOptions = $derived([
		{ value: '', label: t('recording_rules.pick_trunk') },
		...trunks.map((x) => ({ value: x.id, label: x.name }))
	]);

	const form = createForm({
		initial: untrack(() => ruleValues(rule, departments[0]?.id ?? '')),
		validate: (v) => {
			const problem = ruleProblem(v);
			return {
				name: problem === 'recording_rules.name_required' ? t(problem) : undefined,
				target_id: problem === 'recording_rules.target_required' ? t(problem) : undefined,
				department_id: problem === 'recording_rules.department_required' ? t(problem) : undefined,
				retention_days: days(v.retention_days) === null ? t('recording_rules.retention_invalid') : undefined,
				objection_key: problem === 'recording_rules.key_invalid' ? t(problem) : undefined
			};
		},
		submit: async (v) => {
			let saved: RecordingRule;
			try {
				// Fewer days than now take the password
				saved = await withStepUp(() =>
					rule ? updateRule(rule.id, ruleChanges(rule, v)) : createRule(ruleBody(v))
				);
			} catch (err) {
				if (err instanceof StepUpCancelled) return;
				throw err;
			}
			toast.success(
				t(adding ? 'recording_rules.added_done' : 'recording_rules.saved_done', { name: saved.name })
			);
			onsaved(saved);
			onclose();
		}
	});

	const applies = $derived(form.values.applies_to);
	const queueChoices = $derived(
		queueOptions(queues, form.values.department_id, t('recording_rules.pick_queue'))
	);
	// Another department of a queue rule: its queue is picked anew
	let shownDepartment = untrack(() => form.values.department_id);
	$effect(() => {
		const department = form.values.department_id;
		if (department === shownDepartment) return;
		shownDepartment = department;
		if (untrack(() => applies) === 'queue') form.values.target_id = '';
	});
	const announceChoices = $derived(
		announcementsFor(applies).map((a) => ({
			value: a,
			title: t(ANNOUNCE_KEY[a]),
			description: t(ANNOUNCE_HINT_KEY[a])
		}))
	);
	// Asking the caller to agree belongs to a queue's rule; its key is 1 unless changed
	$effect(() => {
		if (applies !== 'queue' && form.values.announcement === 'notice_optin')
			form.values.announcement = 'notice_key';
	});
	$effect(() => {
		if (form.values.announcement === 'notice_optin' && untrack(() => form.values.objection_key) === '5')
			form.values.objection_key = '1';
	});
</script>

<Sheet
	class="recording-rule-sheet"
	title={adding
		? t('recording_rules.add_title')
		: t('recording_rules.edit_title', { name: rule?.name ?? '' })}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field label={t('recording_rules.field_name')} error={form.errors.name} required>
			{#snippet children(f)}<Input
					{...f}
					class="rule-name"
					data-autofocus
					bind:value={form.values.name}
				/>{/snippet}
		</Field>
		<FormSection title={t('recording_rules.section_covers')}>
			<Field
				label={t('recording_rules.field_applies')}
				hint={t('recording_rules.field_applies_hint')}
				width="medium"
			>
				{#snippet children(f)}<Select
						{...f}
						class="rule-applies"
						options={appliesOptions}
						bind:value={form.values.applies_to}
					/>{/snippet}
			</Field>
			{#if applies === 'department' || applies === 'queue'}
				<Field label={t('recording_rules.field_department')} error={form.errors.department_id} width="medium">
					{#snippet children(f)}<Select
							{...f}
							class="rule-department"
							options={departmentOptions}
							bind:value={form.values.department_id}
						/>{/snippet}
				</Field>
			{/if}
			{#if applies === 'extension'}
				<Field label={t('recording_rules.field_extension')} error={form.errors.target_id} width="medium">
					{#snippet children(f)}<Select
							{...f}
							class="rule-extension"
							options={extensionOptions}
							bind:value={form.values.target_id}
						/>{/snippet}
				</Field>
			{:else if applies === 'trunk'}
				<Field label={t('recording_rules.field_trunk')} error={form.errors.target_id} width="medium">
					{#snippet children(f)}<Select
							{...f}
							class="rule-trunk"
							options={trunkOptions}
							bind:value={form.values.target_id}
						/>{/snippet}
				</Field>
			{:else if applies === 'queue'}
				<Field label={t('recording_rules.field_queue')} error={form.errors.target_id} width="medium">
					{#snippet children(f)}<Select
							{...f}
							class="rule-queue"
							options={queueChoices}
							bind:value={form.values.target_id}
						/>{/snippet}
				</Field>
			{:else if applies === 'conference_room'}
				<Field label={t('callrules.kind_conference_room')} error={form.errors.target_id} width="medium">
					{#snippet children(f)}<Select
							{...f}
							class="rule-room"
							options={roomOptions}
							bind:value={form.values.target_id}
						/>{/snippet}
				</Field>
			{/if}
			{#if applies !== 'conference_room'}
				<Field
					label={t('recording_rules.field_direction')}
					hint={t('recording_rules.field_direction_hint')}
					width="medium"
				>
					{#snippet children(f)}<Select
							{...f}
							class="rule-direction"
							options={directionOptions}
							bind:value={form.values.direction}
						/>{/snippet}
				</Field>
			{/if}
		</FormSection>
		<FormSection title={t('recording_rules.field_mode')}>
			<ChoiceList
				class="rule-mode"
				label={t('recording_rules.field_mode')}
				name="mode"
				choices={modeChoices}
				bind:value={form.values.mode}
			/>
			{#if form.values.mode === 'always'}
				<Checkbox
					class="rule-control"
					label={t('recording_rules.field_control')}
					hint={t('recording_rules.field_control_hint')}
					bind:checked={form.values.allow_control}
				/>
			{/if}
		</FormSection>
		{#if form.values.mode !== 'never'}
			<FormSection title={t('recording_rules.field_announcement')}>
				<ChoiceList
					class="rule-announcement"
					label={t('recording_rules.field_announcement')}
					name="announcement"
					choices={announceChoices}
					bind:value={form.values.announcement}
				/>
				{#if takesKey(form.values.announcement)}
					<Field
						label={t(
							form.values.announcement === 'notice_optin'
								? 'recording_rules.field_consent_key'
								: 'recording_rules.field_key'
						)}
						hint={t('recording_rules.field_key_hint')}
						error={form.errors.objection_key}
						width="short"
					>
						{#snippet children(f)}<Input
								{...f}
								class="rule-key"
								inputmode="tel"
								maxlength={1}
								bind:value={form.values.objection_key}
							/>{/snippet}
					</Field>
				{/if}
			</FormSection>
		{/if}
		{#if applies === 'extension'}
			<Checkbox
				class="rule-protect"
				label={t('recording_rules.field_protect')}
				hint={t('recording_rules.field_protect_hint')}
				bind:checked={form.values.protect}
			/>
		{/if}
		<Field
			label={t('recording_rules.field_retention')}
			hint={t('recording_rules.field_retention_hint')}
			error={form.errors.retention_days}
			width="short"
		>
			{#snippet children(f)}<Input
					{...f}
					class="rule-retention"
					inputmode="numeric"
					bind:value={form.values.retention_days}
				/>{/snippet}
		</Field>
		<Switch
			class="rule-enabled"
			label={t('recording_rules.field_enabled')}
			bind:checked={form.values.enabled}
		/>
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{adding ? t('recording_rules.add') : t('recording_rules.save')}</Button
		>
	{/snippet}
</Sheet>
