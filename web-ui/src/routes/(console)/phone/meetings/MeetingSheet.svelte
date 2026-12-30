<!--
  Make a meeting or change one: a title, now or at a time, the passcode,
  the lobby and who may join, a webinar's rights and the invitees. A
  personal room keeps its kind and its name. The server checks every value
  again.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { createMeeting, updateMeeting, type Meeting } from '#lib/api/meetings.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { checkForm, formValues, meetingTitle, toFields, type FormValues } from '#lib/meetings/meetings.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Radio from '#lib/ui/Radio.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		/** null makes one */
		meeting: Meeting | null;
		onclose: () => void;
		onsaved: (m: Meeting) => void;
	}

	let { meeting, onclose, onsaved }: Props = $props();

	const adding = untrack(() => meeting === null);
	const personal = untrack(() => meeting?.kind === 'personal');

	const form = createForm<FormValues>({
		initial: untrack(() => formValues(meeting, Date.now())),
		validate: (v) => {
			const p = checkForm(v, personal);
			return {
				title: p.title ? t(p.title) : undefined,
				starts: p.times ? t(p.times) : undefined,
				passcode: p.passcode ? t(p.passcode) : undefined,
				invitees: p.invitees ? t(p.invitees) : undefined
			};
		},
		submit: async (v) => {
			const body = toFields(v, personal, adding);
			const saved = meeting ? await updateMeeting(meeting.id, body) : await createMeeting(body);
			toast.success(
				t(adding ? 'meetings.created_done' : 'meetings.saved_done', { name: meetingTitle(saved, t) })
			);
			onsaved(saved);
			onclose();
		}
	});
</script>

<Sheet
	class="meeting-sheet"
	title={adding
		? t('meetings.new_title')
		: t('meetings.edit_title', { name: meeting ? meetingTitle(meeting, t) : '' })}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		{#if !personal}
			<Field label={t('meetings.field_title')} error={form.errors.title} required>
				{#snippet children(f)}<Input
						{...f}
						class="mt-title"
						data-autofocus
						bind:value={form.values.title}
					/>{/snippet}
			</Field>
			{#if adding}
				<fieldset class="choices">
					<legend>{t('meetings.field_when')}</legend>
					<Radio
						class="mt-kind-scheduled"
						name="kind"
						value="scheduled"
						label={t('meetings.kind_scheduled')}
						bind:group={form.values.kind}
					/>
					<Radio
						class="mt-kind-instant"
						name="kind"
						value="instant"
						label={t('meetings.kind_instant_choice')}
						bind:group={form.values.kind}
					/>
				</fieldset>
			{/if}
			{#if form.values.kind === 'scheduled'}
				<div class="times">
					<Field label={t('meetings.field_starts')} error={form.errors.starts} width="medium">
						{#snippet children(f)}<Input
								{...f}
								class="mt-starts"
								type="datetime-local"
								bind:value={form.values.starts}
							/>{/snippet}
					</Field>
					<Field label={t('meetings.field_ends')} width="medium">
						{#snippet children(f)}<Input
								{...f}
								class="mt-ends"
								type="datetime-local"
								bind:value={form.values.ends}
							/>{/snippet}
					</Field>
				</div>
			{/if}
		{/if}
		<Field label={t('meetings.field_description')}>
			{#snippet children(f)}<Textarea {...f} rows={3} bind:value={form.values.description} />{/snippet}
		</Field>
		<Field
			label={t('meetings.field_passcode')}
			hint={t('meetings.field_passcode_hint')}
			error={form.errors.passcode}
			width="short"
		>
			{#snippet children(f)}<Input
					{...f}
					class="mt-passcode"
					inputmode="numeric"
					autocomplete="off"
					bind:value={form.values.passcode}
				/>{/snippet}
		</Field>
		<FormSection title={t('meetings.section_access')}>
			<Checkbox
				class="mt-lobby"
				label={t('meetings.field_lobby')}
				hint={t('meetings.field_lobby_hint')}
				bind:checked={form.values.lobby}
			/>
			<Checkbox label={t('meetings.field_wait')} bind:checked={form.values.waitForOrganiser} />
			<Checkbox
				label={t('meetings.field_guests')}
				hint={t('meetings.field_guests_hint')}
				bind:checked={form.values.allowGuests}
			/>
			<Checkbox
				class="hide-names"
				label={t('meetings.field_hide_names')}
				hint={t('meetings.field_hide_names_hint')}
				bind:checked={form.values.hideNames}
			/>
		</FormSection>
		<FormSection title={t('meetings.section_rights')}>
			<Checkbox
				label={t('meetings.field_webinar')}
				hint={t('meetings.field_webinar_hint')}
				bind:checked={form.values.webinar}
			/>
			<Checkbox label={t('meetings.right_audio')} bind:checked={form.values.rights.audio} />
			<Checkbox label={t('meetings.right_video')} bind:checked={form.values.rights.video} />
			<Checkbox label={t('meetings.right_screen')} bind:checked={form.values.rights.screen_share} />
			<Checkbox label={t('meetings.right_chat')} bind:checked={form.values.rights.chat} />
		</FormSection>
		{#if !personal && form.values.kind === 'scheduled'}
			<Field
				label={t('meetings.field_invitees')}
				hint={t('meetings.field_invitees_hint')}
				error={form.errors.invitees}
			>
				{#snippet children(f)}<Textarea
						{...f}
						class="mt-invitees"
						rows={4}
						bind:value={form.values.invitees}
					/>{/snippet}
			</Field>
		{/if}
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{adding ? t('meetings.create') : t('meetings.save')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.choices {
		border: 0;
		margin: 0 0 var(--space-3);
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.choices legend {
		font-weight: var(--strong);
		margin-block-end: var(--space-2);
	}
	.times {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-3);
	}
</style>
