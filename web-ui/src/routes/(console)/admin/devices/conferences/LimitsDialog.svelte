<!--
  The limits of the conference rooms (server.config): the most people in
  any room, and how many people schedules may call in 24 hours. A browser
  session proves the password first (withStepUp, StepUpHost on the page).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { updateConferenceSettings, type ConferenceSettings } from '#lib/api/conferences.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { StepUpCancelled, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		settings: ConferenceSettings;
		onclose: () => void;
	}

	let { settings, onclose }: Props = $props();

	const within = (n: number, from: number, to: number) => Number.isInteger(n) && n >= from && n <= to;

	const form = createForm({
		initial: untrack(() => ({ ...settings })),
		validate: (v) => ({
			max_participants: within(v.max_participants, 2, 200)
				? undefined
				: t('api_errors.conference_size_invalid'),
			max_scheduled_calls_per_day: within(v.max_scheduled_calls_per_day, 0, 10000)
				? undefined
				: t('api_errors.conference_settings_invalid')
		}),
		submit: async (v) => {
			try {
				await withStepUp(() => updateConferenceSettings(v));
			} catch (err) {
				if (err instanceof StepUpCancelled) return;
				throw err;
			}
			toast.success(t('conferences.limits_saved'));
			onclose();
		}
	});
</script>

<Dialog title={t('settings.fax.limits_title')} {onclose} beforeclose={() => !form.busy}>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field label={t('conferences.limit_people')} error={form.errors.max_participants} width="short">
			{#snippet children(f)}<Input
					{...f}
					data-autofocus
					type="number"
					min="2"
					max="200"
					bind:value={form.values.max_participants}
				/>{/snippet}
		</Field>
		<Field
			label={t('conferences.limit_calls')}
			hint={t('conferences.limit_calls_hint')}
			error={form.errors.max_scheduled_calls_per_day}
			width="short"
		>
			{#snippet children(f)}<Input
					{...f}
					type="number"
					min="0"
					max="10000"
					bind:value={form.values.max_scheduled_calls_per_day}
				/>{/snippet}
		</Field>
		<FormStatus message={form.status.state === 'error' ? form.status.message : ''} tone="error" />
	</form>
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}>{t('conferences.save')}</Button>
	{/snippet}
</Dialog>
