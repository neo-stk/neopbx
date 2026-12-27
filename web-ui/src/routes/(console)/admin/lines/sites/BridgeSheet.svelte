<!--
  Add bridge or edit one (trunk.edit from a system role). A new bridge
  accepts the other server's registration (the default) or works by
  address, where the other server's address is needed. The prefix is what
  people here dial before a number of the other side; the numbers are what
  calls from there may reach. SRTP needs TLS. A new bridge's answer carries
  its pairing code, which the page shows next.
-->
<script lang="ts">
	import {
		createBridge,
		updateBridge,
		type Bridge,
		type BridgeFields,
		type BridgeWithCode
	} from '#lib/api/bridges.ts';
	import { BRIDGE_CODECS, DEFAULT_BRIDGE_CODECS, exposedOk, hostOk, prefixOk } from '#lib/bridges/bridges.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import CodecOrder from '#lib/media/CodecOrder.svelte';
	import { StepUpCancelled, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import ShowWhen from '#lib/ui/ShowWhen.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';

	let {
		bridge,
		onclose,
		oncreated,
		onsaved
	}: {
		bridge: Bridge | null;
		onclose: () => void;
		oncreated: (b: BridgeWithCode) => void;
		onsaved: () => void;
	} = $props();

	// The sheet is made for one bridge and closed after a save.
	// svelte-ignore state_referenced_locally
	const initial = bridge;
	const isNew = !initial;
	const inRange = (text: string, max: number) => /^\d{1,5}$/.test(text) && +text >= 1 && +text <= max;
	const form = createForm({
		initial: {
			name: initial?.name ?? '',
			mode: (initial?.mode === 'address' ? 'address' : 'accept') as 'accept' | 'address',
			host: initial?.host ?? '',
			port: initial?.port ? String(initial.port) : '',
			transport: initial?.transport ?? ('udp' as 'udp' | 'tcp' | 'tls'),
			srtp: initial?.srtp ?? ('off' as 'off' | 'optional' | 'required'),
			prefix: initial?.prefix ?? '',
			exposed: initial?.exposed ?? '',
			send_prepend: initial?.send_prepend ?? '',
			call_limit: String(initial?.call_limit ?? 0),
			codecs: [...(initial?.codecs ?? DEFAULT_BRIDGE_CODECS)],
			enabled: initial?.enabled ?? true,
			inbound: initial?.inbound ?? true,
			outbound: initial?.outbound ?? true,
			outside_calls: initial?.outside_calls ?? false,
			outside_daily_minutes: initial?.outside_daily_minutes ? String(initial.outside_daily_minutes) : '',
			outside_call_limit: String(initial?.outside_call_limit || 3),
			share_presence: initial?.share_presence ?? false
		},
		validate: (v) => ({
			name: v.name.trim() ? undefined : t('bridges.name_required'),
			host:
				(isNew ? v.mode === 'address' : initial?.mode === 'address') && !hostOk(v.host)
					? t('bridges.host_invalid')
					: undefined,
			prefix: prefixOk(v.prefix.trim()) ? undefined : t('bridges.prefix_invalid'),
			exposed: exposedOk(v.exposed) ? undefined : t('bridges.exposed_invalid'),
			call_limit: /^\d{1,5}$/.test(v.call_limit) ? undefined : t('bridges.limit_invalid'),
			outside_daily_minutes:
				v.outside_calls && !inRange(v.outside_daily_minutes, 14400)
					? t('api_errors.bridge_outside_minutes')
					: undefined,
			outside_call_limit:
				v.outside_calls && !inRange(v.outside_call_limit, 1000)
					? t('api_errors.bridge_outside_limit')
					: undefined,
			srtp: v.srtp !== 'off' && v.transport !== 'tls' ? t('bridges.srtp_needs_tls') : undefined
		}),
		submit: async (v) => {
			const fields: BridgeFields = {
				name: v.name.trim(),
				prefix: v.prefix.trim(),
				exposed: v.exposed.replace(/\s/g, ''),
				send_prepend: v.send_prepend.trim(),
				call_limit: Number(v.call_limit),
				srtp: v.srtp,
				codecs: v.codecs,
				enabled: v.enabled,
				inbound: v.inbound,
				outbound: v.outbound,
				outside_calls: v.outside_calls,
				share_presence: v.share_presence
			};
			if (v.outside_calls) {
				fields.outside_daily_minutes = Number(v.outside_daily_minutes);
				fields.outside_call_limit = Number(v.outside_call_limit);
			}
			const mode = initial?.mode ?? v.mode;
			if (mode !== 'register') fields.transport = v.transport;
			if (mode === 'address') {
				fields.host = v.host.trim();
				fields.port = v.port ? Number(v.port) : 0;
			}
			if (!initial) {
				fields.mode = v.mode;
				oncreated(await createBridge(fields));
			} else {
				try {
					await withStepUp(() => updateBridge(initial.id, fields));
				} catch (err) {
					if (err instanceof StepUpCancelled) return;
					throw err;
				}
				onsaved();
			}
		}
	});

	const modeChoices = $derived([
		{ value: 'accept' as const, title: t('bridges.mode_accept'), description: t('bridges.mode_accept_hint') },
		{
			value: 'address' as const,
			title: t('bridges.mode_address'),
			description: t('bridges.mode_address_hint'),
			controls: 'bridge-address'
		}
	]);
	const transports = [
		{ value: 'udp' as const, label: 'UDP' },
		{ value: 'tcp' as const, label: 'TCP' },
		{ value: 'tls' as const, label: 'TLS' }
	];
	const srtpOptions = $derived([
		{ value: 'off' as const, label: t('bridges.srtp_off') },
		{ value: 'optional' as const, label: t('bridges.srtp_optional') },
		{ value: 'required' as const, label: t('bridges.srtp_required') }
	]);
	const showAddress = $derived(isNew ? form.values.mode === 'address' : initial?.mode === 'address');
</script>

<Sheet
	class="bridge-sheet"
	title={isNew ? t('bridges.add_title') : t('bridges.edit_title')}
	subtitle={initial?.name}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field label={t('bridges.name')} hint={t('bridges.name_hint')} error={form.errors.name} required>
			{#snippet children(f)}<Input
					{...f}
					data-autofocus
					maxlength={80}
					bind:value={form.values.name}
				/>{/snippet}
		</Field>
		{#if isNew}
			<FormSection title={t('bridges.mode')}>
				<ChoiceList
					type="radio"
					label={t('bridges.mode')}
					name="bridge-mode"
					choices={modeChoices}
					bind:value={form.values.mode}
				/>
			</FormSection>
		{/if}
		<ShowWhen id="bridge-address" when={showAddress}>
			<Field label={t('bridges.host')} hint={t('bridges.host_hint')} error={form.errors.host} required>
				{#snippet children(f)}<Input {...f} width="host" bind:value={form.values.host} />{/snippet}
			</Field>
			<Field label={t('bridges.port')} hint={t('bridges.port_hint')} width="short">
				{#snippet children(f)}<Input
						{...f}
						type="number"
						min={0}
						max={65535}
						bind:value={form.values.port}
					/>{/snippet}
			</Field>
		</ShowWhen>
		<FormSection title={t('bridges.numbers')}>
			<Field
				label={t('bridges.prefix')}
				hint={t('bridges.prefix_hint')}
				error={form.errors.prefix}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						inputmode="numeric"
						maxlength={4}
						bind:value={form.values.prefix}
					/>{/snippet}
			</Field>
			<Field label={t('bridges.exposed')} hint={t('bridges.exposed_hint')} error={form.errors.exposed}>
				{#snippet children(f)}<Input
						{...f}
						placeholder="200-299,301"
						bind:value={form.values.exposed}
					/>{/snippet}
			</Field>
			<Field label={t('bridges.send_prepend')} hint={t('bridges.send_prepend_hint')} width="short">
				{#snippet children(f)}<Input
						{...f}
						inputmode="numeric"
						maxlength={4}
						bind:value={form.values.send_prepend}
					/>{/snippet}
			</Field>
		</FormSection>
		<FormSection title={t('bridges.connection')}>
			{#if (initial?.mode ?? form.values.mode) !== 'register'}
				<Field label={t('bridges.transport')} hint={t('bridges.transport_hint')} width="short">
					{#snippet children(f)}<Select
							{...f}
							options={transports}
							bind:value={form.values.transport}
						/>{/snippet}
				</Field>
			{/if}
			<Field label={t('bridges.srtp')} hint={t('bridges.srtp_hint')} error={form.errors.srtp} width="medium">
				{#snippet children(f)}<Select {...f} options={srtpOptions} bind:value={form.values.srtp} />{/snippet}
			</Field>
			<Field
				label={t('bridges.call_limit')}
				hint={t('bridges.call_limit_hint')}
				error={form.errors.call_limit}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						type="number"
						min={0}
						max={10000}
						bind:value={form.values.call_limit}
					/>{/snippet}
			</Field>
		</FormSection>
		<Disclosure level={3} title={t('media.codecs')}>
			<CodecOrder
				id="bridge-codecs"
				value={form.values.codecs}
				codecs={BRIDGE_CODECS}
				onchange={(next) => (form.values.codecs = next)}
			/>
		</Disclosure>
		{#if !isNew}
			<FormSection title={t('bridges.use')}>
				<Checkbox
					label={t('bridges.enabled')}
					hint={t('bridges.enabled_hint')}
					bind:checked={form.values.enabled}
				/>
				<Checkbox label={t('bridges.inbound')} bind:checked={form.values.inbound} />
				<Checkbox label={t('bridges.outbound')} bind:checked={form.values.outbound} />
				<Checkbox
					label={t('bridges.outside_calls')}
					hint={t('bridges.outside_calls_hint')}
					bind:checked={form.values.outside_calls}
				/>
				<ShowWhen id="bridge-outside-limits" when={form.values.outside_calls}>
					<Field
						label={t('bridges.outside_daily_minutes')}
						error={form.errors.outside_daily_minutes}
						width="short"
						required
					>
						{#snippet children(f)}<Input
								{...f}
								type="number"
								min={1}
								max={14400}
								placeholder="60"
								bind:value={form.values.outside_daily_minutes}
							/>{/snippet}
					</Field>
					<Field
						label={t('bridges.outside_call_limit')}
						error={form.errors.outside_call_limit}
						width="short"
						required
					>
						{#snippet children(f)}<Input
								{...f}
								type="number"
								min={1}
								max={1000}
								bind:value={form.values.outside_call_limit}
							/>{/snippet}
					</Field>
				</ShowWhen>
				<Checkbox
					label={t('bridges.share_presence')}
					hint={t(
						bridge && !bridge.has_password ? 'bridges.share_presence_pair' : 'bridges.share_presence_hint'
					)}
					bind:checked={form.values.share_presence}
				/>
			</FormSection>
		{/if}
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{isNew ? t('bridges.create') : t('bridges.save')}</Button
		>
	{/snippet}
</Sheet>
