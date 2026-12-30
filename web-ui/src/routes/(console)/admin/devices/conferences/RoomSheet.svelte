<!--
  Add a conference room (conference.edit) or change one: number, name,
  department, the two PINs (typed, never shown; an existing PIN stays
  unless it is typed again or removed), who moderates, how many people it
  holds, what it plays when people join, when it is open and who it calls
  when it opens.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ANNOUNCE, createRoom, updateRoom, type ConferenceRoom } from '#lib/api/conferences.ts';
	import type { Department } from '#lib/api/departments.ts';
	import type { ExtensionChoice } from '#lib/api/hotdesk.ts';
	import { roomForm, roomInput, roomProblems, type RoomProblem } from '#lib/callfeatures/conferences.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { startDepartments } from '#lib/people/start-department.ts';
	import { ICONS } from '#lib/util/display.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		/** null adds one */
		room: ConferenceRoom | null;
		departments: readonly Department[];
		extensions: ExtensionChoice[];
		onclose: () => void;
		onsaved: (r: ConferenceRoom) => void;
	}

	let { room, departments, extensions, onclose, onsaved }: Props = $props();
	const adding = untrack(() => room === null);
	const mine = $derived(startDepartments('conference.edit', departments));
	const departmentOptions = $derived(
		(adding ? mine.list : departments).map((d) => ({ value: d.id, label: d.name }))
	);

	const PROBLEM_KEY: Record<RoomProblem, string> = {
		name: 'conferences.problem_name',
		number: 'conferences.problem_number',
		size: 'api_errors.conference_size_invalid',
		pins_equal: 'api_errors.conference_pins_equal',
		schedule: 'api_errors.conference_schedule_invalid',
		digits: 'api_errors.pin_invalid',
		simple: 'api_errors.pin_too_simple'
	};
	const ANNOUNCE_KEY: Record<(typeof ANNOUNCE)[number], string> = {
		tones: 'conferences.announce_tones',
		names: 'conferences.announce_names',
		none: 'conferences.announce_none'
	};

	const form = createForm({
		initial: untrack(() => roomForm(room, '')),
		validate: (v) => {
			const p = roomProblems(v);
			return Object.fromEntries(Object.entries(p).map(([k, problem]) => [k, t(PROBLEM_KEY[problem])]));
		},
		submit: async (v) => {
			const next = { ...v, department_id: v.department_id || (adding ? mine.start || mine.list[0]?.id || '' : '') };
			const saved = room
				? await updateRoom(room.id, roomInput(next, room))
				: await createRoom(roomInput(next, null));
			toast.success(t(adding ? 'conferences.added_done' : 'conferences.saved_done', { name: saved.name }));
			onsaved(saved);
			onclose();
		}
	});
	const effectiveDepartment = $derived(
		form.values.department_id || (adding ? mine.start || mine.list[0]?.id || '' : '')
	);

	const announceOptions = $derived(ANNOUNCE.map((a) => ({ value: a, label: t(ANNOUNCE_KEY[a]) })));
	const callOptions = $derived([
		{ value: '', label: t('meet.dial_out_number') },
		...extensions.map((x) => ({
			value: x.id,
			label: t('parking.extension_option', { number: x.number, name: x.name })
		}))
	]);
	const callRoles = $derived([
		{ value: 'participant' as const, label: t('conferences.role_participant') },
		{ value: 'moderator' as const, label: t('conferences.role_moderator') }
	]);
	const moderatorChoices = $derived(
		extensions
			.filter(
				(x) =>
					departmentOptions.length < 2 ||
					x.department_id === effectiveDepartment ||
					form.values.moderators.includes(x.id)
			)
			.map((x) => ({ value: x.id, title: t('parking.extension_option', { number: x.number, name: x.name }) }))
	);
</script>

<Sheet
	class="room-sheet"
	title={adding ? t('conferences.add_title') : t('conferences.edit_title', { name: room?.name ?? '' })}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field
			label={t('conferences.number')}
			hint={t('conferences.number_hint')}
			error={form.errors.number}
			width="short"
			required
		>
			{#snippet children(f)}<Input
					{...f}
					data-autofocus
					inputmode="numeric"
					bind:value={form.values.number}
				/>{/snippet}
		</Field>
		<Field label={t('conferences.name')} error={form.errors.name} required>
			{#snippet children(f)}<Input {...f} bind:value={form.values.name} />{/snippet}
		</Field>
		{#if departmentOptions.length > 1}
			<Field label={t('parking.department')} width="medium">
				{#snippet children(f)}<Select
						{...f}
						options={departmentOptions}
						bind:value={() => effectiveDepartment, (id) => (form.values.department_id = id)}
					/>{/snippet}
			</Field>
		{/if}

		<FormSection title={t('conferences.pins_title')}>
			<p class="note">{t('conferences.pins_note')}</p>
			<Field
				label={t('conferences.participant_pin')}
				hint={room?.has_participant_pin ? t('conferences.pin_keep_hint') : t('conferences.pin_hint')}
				error={form.errors.participant_pin}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						type="password"
						inputmode="numeric"
						autocomplete="off"
						disabled={form.values.clear_participant_pin}
						bind:value={form.values.participant_pin}
					/>{/snippet}
			</Field>
			{#if room?.has_participant_pin}
				<Checkbox
					label={t('conferences.participant_pin_remove')}
					bind:checked={form.values.clear_participant_pin}
				/>
			{/if}
			<Field
				label={t('conferences.moderator_pin')}
				hint={room?.has_moderator_pin ? t('conferences.pin_keep_hint') : t('conferences.moderator_pin_hint')}
				error={form.errors.moderator_pin}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						type="password"
						inputmode="numeric"
						autocomplete="off"
						disabled={form.values.clear_moderator_pin}
						bind:value={form.values.moderator_pin}
					/>{/snippet}
			</Field>
			{#if room?.has_moderator_pin}
				<Checkbox
					label={t('conferences.moderator_pin_remove')}
					bind:checked={form.values.clear_moderator_pin}
				/>
			{/if}
		</FormSection>

		<FormSection title={t('conferences.moderators_title')}>
			<p class="note">{t('conferences.moderators_note')}</p>
			{#if moderatorChoices.length}
				<ChoiceList
					type="checkbox"
					label={t('conferences.moderators_title')}
					choices={moderatorChoices}
					bind:selected={form.values.moderators}
				/>
			{:else}
				<p class="note">{t('conferences.moderators_none')}</p>
			{/if}
			<Checkbox
				label={t('conferences.wait_for_moderator')}
				hint={t('conferences.wait_for_moderator_hint')}
				bind:checked={form.values.wait_for_moderator}
			/>
			<Checkbox label={t('conferences.end_with_moderator')} bind:checked={form.values.end_with_moderator} />
		</FormSection>

		<FormSection title={t('conferences.room_title')}>
			<Field label={t('conferences.max_participants')} error={form.errors.max_participants} width="short">
				{#snippet children(f)}<Input
						{...f}
						type="number"
						min="2"
						max="200"
						bind:value={form.values.max_participants}
					/>{/snippet}
			</Field>
			<Field label={t('conferences.announce')} hint={t('conferences.announce_hint')} width="medium">
				{#snippet children(f)}<Select
						{...f}
						options={announceOptions}
						bind:value={form.values.announce}
					/>{/snippet}
			</Field>
			<Checkbox label={t('conferences.mute_on_join')} bind:checked={form.values.mute_on_join} />
			<Checkbox label={t('conferences.music_when_alone')} bind:checked={form.values.music_when_alone} />
			<Checkbox
				label={t('conferences.dtmf_passthrough')}
				hint={t('conferences.dtmf_passthrough_hint')}
				bind:checked={form.values.dtmf_passthrough}
			/>
		</FormSection>

		<FormSection title={t('conferences.schedule_title')}>
			<p class="note">{t('conferences.schedule_note')}</p>
			<div class="range">
				<Field label={t('conferences.opens_at')} width="medium">
					{#snippet children(f)}<Input
							{...f}
							type="datetime-local"
							bind:value={form.values.opens_at}
						/>{/snippet}
				</Field>
				<Field label={t('conferences.closes_at')} error={form.errors.closes_at} width="medium">
					{#snippet children(f)}<Input
							{...f}
							type="datetime-local"
							bind:value={form.values.closes_at}
						/>{/snippet}
				</Field>
			</div>
		</FormSection>
		{#if form.values.opens_at}
			<FormSection title={t('conferences.call_list_title')}>
				<p class="note">{t('conferences.call_list_note')}</p>
				{#each form.values.call_list as entry, i (entry)}
					<fieldset class="callee">
						<legend class="sr-only">{t('conferences.call_list_title')} {formatNumber(i + 1)}</legend>
						<Field label={t('conferences.invite_who')} width="medium">
							{#snippet children(f)}<Select
									{...f}
									options={callOptions}
									bind:value={entry.extension_id}
								/>{/snippet}
						</Field>
						{#if !entry.extension_id}
							<Field label={t('conferences.number')} width="medium">
								{#snippet children(f)}<Input
										{...f}
										type="tel"
										autocomplete="off"
										bind:value={entry.number}
									/>{/snippet}
							</Field>
							<Field label={t('conferences.invite_name')} width="medium">
								{#snippet children(f)}<Input {...f} maxlength={100} bind:value={entry.name} />{/snippet}
							</Field>
						{/if}
						<Field label={t('conferences.role')} width="medium">
							{#snippet children(f)}<Select {...f} options={callRoles} bind:value={entry.role} />{/snippet}
						</Field>
						<Button
							class="callee-remove"
							size="sm"
							onclick={() => (form.values.call_list = form.values.call_list.filter((e) => e !== entry))}
							>{t('conferences.remove')}</Button
						>
					</fieldset>
				{/each}
				<Button
					icon={ICONS.add}
					disabled={form.values.call_list.length >= 50}
					onclick={() =>
						form.values.call_list.push({ extension_id: '', number: '', name: '', role: 'participant' })}
					>{t('caller.call.add')}</Button
				>
			</FormSection>
		{/if}
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{adding ? t('conferences.add') : t('conferences.save')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		font-size: var(--text-sm);
		max-width: var(--measure);
	}
	.callee {
		display: flex;
		flex-wrap: wrap;
		align-items: end;
		gap: 0 var(--space-4);
		margin: 0 0 var(--space-4);
		padding: 0 0 var(--space-4);
		border: 0;
		border-bottom: 1px solid var(--np-line);
	}
	.callee > :global(.callee-remove) {
		margin-block-end: var(--space-4);
	}
	.range {
		display: flex;
		flex-wrap: wrap;
		gap: 0 var(--space-4);
	}
</style>
