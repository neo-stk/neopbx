<!--
  Share a desk phone (device.edit), or change a shared phone's logout time
  and what it calls while nobody is logged in.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { shareDevice, type DeviceChoice, type HotDeskDevice, type IdleCalls } from '#lib/api/hotdesk.ts';
	import { logoutTimeValid } from '#lib/callfeatures/hotdesk.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';

	interface Props {
		/** null shares a new phone */
		desk: HotDeskDevice | null;
		devices: DeviceChoice[];
		onclose: () => void;
		onsaved: (d: HotDeskDevice, added: boolean) => void;
	}

	let { desk, devices, onclose, onsaved }: Props = $props();
	const adding = untrack(() => desk === null);

	const options = $derived([
		{ value: '', label: t('hotdesk.pick_device') },
		...devices.map((d) => ({ value: d.id, label: d.name }))
	]);

	const idleOptions = $derived([
		{ value: 'emergency', label: t('hotdesk.idle_emergency') },
		{ value: 'all', label: t('hotdesk.idle_all') }
	]);

	const form = createForm({
		initial: untrack(() => ({
			device_id: desk?.device_id ?? '',
			logout_time: desk?.logout_time ?? '',
			idle_calls: desk?.idle_calls ?? ('emergency' as IdleCalls)
		})),
		validate: (v) => ({
			device_id: v.device_id ? undefined : t('hotdesk.device_required'),
			logout_time: logoutTimeValid(v.logout_time.trim()) ? undefined : t('api_errors.logout_time_invalid')
		}),
		submit: async (v) => {
			const saved = await shareDevice(v.device_id, v.logout_time.trim(), v.idle_calls);
			onsaved(saved, adding);
			onclose();
		}
	});
</script>

<Dialog
	title={adding ? t('hotdesk.share_title') : t('hotdesk.settings_title', { name: desk?.name ?? '' })}
	{onclose}
	beforeclose={() => !form.busy}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		{#if adding}
			<Field
				label={t('hotdesk.device')}
				hint={t('hotdesk.device_hint')}
				error={form.errors.device_id}
				width="medium"
			>
				{#snippet children(f)}<Select
						{...f}
						data-autofocus
						{options}
						bind:value={form.values.device_id}
					/>{/snippet}
			</Field>
		{/if}
		<Field
			label={t('hotdesk.logout_time')}
			hint={t('hotdesk.logout_time_hint')}
			error={form.errors.logout_time}
			width="short"
		>
			{#snippet children(f)}<Input {...f} type="time" bind:value={form.values.logout_time} />{/snippet}
		</Field>
		<Field label={t('hotdesk.idle_calls')} width="medium">
			{#snippet children(f)}<Select
					{...f}
					options={idleOptions}
					bind:value={form.values.idle_calls}
				/>{/snippet}
		</Field>
		<FormStatus message={form.status.state === 'error' ? form.status.message : ''} tone="error" />
	</form>
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{adding ? t('hotdesk.share') : t('hotdesk.save')}</Button
		>
	{/snippet}
</Dialog>
