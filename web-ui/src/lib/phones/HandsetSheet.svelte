<!--
  Gives one handset of a DECT base an extension: one of the extension's
  desk phone devices, or a new desk phone device made for the handset
  (PUT /api/phones/{id}/handsets/{slot}). Only extensions of the base's
  department are offered; the server refuses the others. The device's SIP
  password goes into the base's files, so a browser session steps up.
  With pick, the handset's number is a field that takes any free one.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { listExtensions, setHandset, type Extension, type Phone } from '#lib/api/phones.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { StepUpCancelled, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ApiError } from '#lib/api/client.ts';
	import { ExtensionDevices } from './extension-devices.svelte.ts';

	interface Props {
		phone: Phone;
		slot: number;
		/** The phone changed meanwhile (412): load it again */
		onstale?: () => void;
		// A base with many slots: the number is a field, slot its default
		pick?: { max: number; taken: Set<number> };
		/** The base takes handsets in by their IPUI: the handset's now, '' for none */
		ipui?: string;
		/** The base has one transport for all its handsets: the device moves to it (#2616) */
		follows?: boolean;
		onclose: () => void;
		onsaved: (phone: Phone) => void;
	}

	/** The DECT standard's own word for a handset's ID, the same in every language */
	const IPUI = 'IPUI';

	let { phone: currentPhone, slot, pick, follows = false, ipui, onclose, onsaved, onstale }: Props = $props();
	const phone = untrack(() => currentPhone);

	let extensions = $state.raw<Extension[]>([]);
	let extensionsError = $state(false);

	$effect(() => {
		const ctrl = new AbortController();
		listExtensions(ctrl.signal).then(
			(list) => (extensions = list.filter((e) => e.department_id === phone.department_id)),
			() => (extensionsError = true)
		);
		return () => ctrl.abort();
	});

	/** A handset that has its extension: the IPUI may change alone */
	const ipuiAlone = untrack(
		() => ipui !== undefined && (slot === 1 || phone.handsets.some((h) => h.slot === slot))
	);
	const ipuiReads = (s: string) => /^[0-9a-z]{10}$/i.test(s.replace(/\s/g, ''));

	const freeSlot = (n: number) =>
		!pick || (Number.isInteger(n) && n >= 2 && n <= pick.max && !pick.taken.has(n));

	const form = createForm({
		initial: {
			slot: untrack(() => String(slot)),
			ipui: untrack(() => ipui ?? ''),
			extension: '',
			device_choice: 'existing' as 'existing' | 'new',
			device: ''
		},
		validate: (v) => ({
			slot: freeSlot(Number(v.slot))
				? undefined
				: t('phones.handset_number_invalid', { max: String(pick?.max ?? 0) }),
			ipui:
				ipui === undefined || v.ipui.trim() === '' || ipuiReads(v.ipui)
					? undefined
					: t('api_errors.phone_ipui_invalid'),
			extension: v.extension || ipuiAlone ? undefined : t('phones.extension_required'),
			device:
				v.extension && v.device_choice === 'existing' && !devices.has(v.extension, v.device)
					? t('phones.device_required')
					: undefined
		}),
		submit: async (v) => {
			const slot = Number(v.slot);
			const device = !v.extension
				? {}
				: v.device_choice === 'new'
					? {
							new_device: {
								extension_id: v.extension,
								name: t('phones.handset_line', { slot: String(slot) })
							}
						}
					: { device_id: v.device };
			const input = ipui === undefined ? device : { ...device, ipui: v.ipui };
			let saved: Phone;
			try {
				saved = await withStepUp(() => setHandset(phone.id, slot, input, phone.updated_at));
			} catch (err) {
				if (err instanceof StepUpCancelled) return;
				if (err instanceof ApiError && err.code === 'changed_meanwhile') {
					// Someone else changed the phone meanwhile: show what holds now (#1247)
					toast.info(t('phones.changed_meanwhile'));
					onstale?.();
					onclose();
					return;
				}
				throw err;
			}
			const h = saved.handsets.find((x) => x.slot === slot);
			toast.success(
				t('phones.handset_saved_done', {
					slot: String(slot),
					number: h?.extension_number ?? saved.extension_number
				})
			);
			if (saved.resync_error) toast.info(t('phones.handset_next_fetch'));
			onsaved(saved);
			onclose();
		}
	});

	// The extension's devices a handset may use: not the web caller's or
	// the apps', and none another phone or handset has (the server says so)
	const devices: ExtensionDevices = new ExtensionDevices(() => form.values.extension, {
		picked: () => (form.values.device = ''),
		loaded: (list) => {
			form.values.device = list[0]?.id ?? '';
			if (!list.length) form.values.device_choice = 'new';
		}
	});

	const extensionOptions = $derived([
		{ value: '', label: t('phones.extension_pick') },
		...extensions.map((e) => ({
			value: e.id,
			label: t('phones.extension_line', { number: e.number, name: e.name })
		}))
	]);
	const deviceOptions = $derived(devices.list.map((d) => ({ value: d.id, label: d.name })));
	const deviceChoices = $derived([
		{
			value: 'existing' as const,
			title: t('phones.device_existing'),
			description: t('phones.device_existing_hint')
		},
		{ value: 'new' as const, title: t('phones.device_new'), description: t('phones.device_new_hint') }
	]);
</script>

<Sheet
	class="handset-sheet"
	title={pick ? t('phones.handset_number') : t('phones.handset_line', { slot: String(slot) })}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	{onclose}
>
	<form id={form.id} novalidate onsubmit={form.onsubmit}>
		{#if extensionsError}
			<p class="note">{t('phones.extensions_failed')}</p>
		{/if}
		{#if pick}
			<Field label={t('phones.handset_number')} error={form.errors.slot} required width="short">
				{#snippet children(f)}<Input
						{...f}
						class="handset-number"
						inputmode="numeric"
						bind:value={form.values.slot}
					/>{/snippet}
			</Field>
		{/if}
		{#if ipui !== undefined}
			<Field label={IPUI} hint={t('phones.handset_ipui_hint')} error={form.errors.ipui} width="medium">
				{#snippet children(f)}<Input
						{...f}
						class="handset-ipui"
						autocomplete="off"
						spellcheck="false"
						bind:value={form.values.ipui}
					/>{/snippet}
			</Field>
		{/if}
		{#if slot !== 1}
			<Field label={t('phones.extension')} error={form.errors.extension} required={!ipuiAlone}>
				{#snippet children(f)}<Select
						{...f}
						options={extensionOptions}
						bind:value={form.values.extension}
					/>{/snippet}
			</Field>
		{/if}
		{#if form.values.extension}
			<ChoiceList
				type="radio"
				label={t('phones.section_device')}
				name="handset-device-choice"
				choices={deviceChoices}
				bind:value={form.values.device_choice}
			/>
		{/if}
		{#if form.values.extension && form.values.device_choice === 'existing' && devices.failed}
			<p class="note" role="alert">{t('extensions.devices_failed')}</p>
			<div><Button size="sm" onclick={() => devices.retry()}>{t('errors.try_again')}</Button></div>
		{:else if form.values.extension && form.values.device_choice === 'existing' && (deviceOptions.length || form.errors.device)}
			<Field label={t('phones.device')} error={form.errors.device}>
				{#snippet children(f)}<Select
						{...f}
						options={deviceOptions}
						bind:value={form.values.device}
					/>{/snippet}
			</Field>
			{#if follows}<p class="note follows">{t('phones.handset_follows_base')}</p>{/if}
		{/if}
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}>{t('phones.handset_save')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.note {
		margin: 0;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
