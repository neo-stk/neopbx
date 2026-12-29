<!--
  The settings of one box (its owner, or voicemail.edit): whether callers
  can leave messages and which calls end there, mails about new messages,
  the dial-in menu with its PIN and lockout, the temporary greeting, and
  for voicemail.edit the size of the box and a shared box's name and
  number. One save for the form; the PIN has its own dialog.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { DELIVERIES, setPin, unlockBox, updateBox, type Box, type Delivery } from '#lib/api/voicemail.ts';
	import type { RecordingTranscripts } from '#lib/api/speech.ts';
	import { formatDateTime } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import { transcriptOptions } from '#lib/speech/transcripts.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Time from '#lib/ui/Time.svelte';
	import ChangesBar from '#lib/ui/settings/ChangesBar.svelte';
	import SettingRow from '#lib/ui/settings/SettingRow.svelte';
	import SettingsBody from '#lib/ui/settings/SettingsBody.svelte';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import { SettingsDraft, saveAndConfirm } from '#lib/ui/settings/draft.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import {
		DELIVERY_KEY,
		boxChange,
		boxValues,
		pinShapeOk,
		temporaryOn,
		type BoxValues
	} from './voicemail.ts';

	interface Props {
		box: Box;
		/** voicemail.edit: the size of the box and a shared box's name and number */
		admin: boolean;
		onsaved?: (b: Box) => void;
	}

	let { box, admin, onsaved }: Props = $props();

	const draft = new SettingsDraft<BoxValues>(
		untrack(() => boxValues(box)),
		{
			enabled: { label: t('voicemail.set_enabled') },
			take_unanswered: { label: t('voicemail.set_take_unanswered') },
			delivery: { label: t('voicemail.set_delivery') },
			mail_address: { label: t('voicemail.set_mail_address') },
			skip_pin_own_device: { label: t('voicemail.set_skip_pin') },
			play_caller_id: { label: t('voicemail.set_play_caller_id') },
			play_received_at: { label: t('voicemail.set_play_received_at') },
			language: { label: t('voicemail.set_language') },
			temporary_greeting: { label: t('voicemail.set_temporary') },
			name: { label: t('voicemail.set_name') },
			number: { label: t('voicemail.set_number') },
			max_messages: { label: t('voicemail.set_max_messages') },
			dial_out: { label: t('voicemail.set_dial_out') },
			transcripts: { label: t('speech.voicemail_transcripts') }
		}
	);
	$effect(() => draft.track());

	$effect(() => {
		void box.id;
		untrack(() => draft.load(boxValues(box)));
	});

	async function save() {
		await saveAndConfirm(draft, async (changes) => {
			const saved = await updateBox(
				box.id,
				boxChange(
					draft.values,
					changes.map((c) => c.field),
					box.kind
				)
			);
			draft.load(boxValues(saved));
			onsaved?.(saved);
		});
	}

	const deliveryOptions = $derived(DELIVERIES.map((d) => ({ value: d, label: t(DELIVERY_KEY[d]) })));
	const languageOptions = $derived([
		{ value: '', label: t('voicemail.language_default') },
		{ value: 'en', label: t('voicemail.language_en') },
		{ value: 'de', label: t('voicemail.language_de') }
	]);
	const mailError = $derived(
		draft.values.mail_address && !/^[^\s@]+@[^\s@]+$/.test(draft.values.mail_address.trim())
			? t('api_errors.voicemail_mail_address_invalid')
			: ''
	);

	const transcriptsHelp = $derived(
		draft.values.transcripts !== 'off'
			? undefined
			: [
					...(draft.isChanged('transcripts') ? [t('speech.voicemail_off_hint')] : []),
					...(admin ? [] : [t('voicemail.transcripts_own_hint')])
				].join(' ') || undefined
	);

	let pinOpen = $state(false);
	let pin = $state('');
	let pinAgain = $state('');
	let pinBusy = $state(false);
	let pinError = $state('');

	async function savePin(e: SubmitEvent) {
		e.preventDefault();
		if (!pinShapeOk(pin, 4)) {
			pinError = t('api_errors.voicemail_pin_length_invalid');
			return;
		}
		if (pin !== pinAgain) {
			pinError = t('voicemail.pin_mismatch');
			return;
		}
		pinBusy = true;
		pinError = '';
		try {
			const saved = await setPin(box.id, pin);
			toast.success(t('voicemail.pin_saved'));
			pin = pinAgain = '';
			pinOpen = false;
			onsaved?.(saved);
		} catch (err) {
			pinError = err instanceof Error && err.message ? err.message : t('voicemail.action_failed');
		} finally {
			pinBusy = false;
		}
	}

	async function unlock() {
		try {
			const saved = await unlockBox(box.id);
			toast.success(t('voicemail.unlocked'));
			onsaved?.(saved);
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('voicemail.action_failed'));
		}
	}
</script>

<SettingsBody>
	<SettingsGroup
		id="vm-messages"
		title={t('voicemail.group_messages')}
		consequence={t('voicemail.applies_now')}
	>
		<SettingRow
			id="vm-enabled"
			label={t('voicemail.set_enabled')}
			help={t('voicemail.set_enabled_help')}
			checked={draft.values.enabled}
			changed={draft.isChanged('enabled')}
			onchange={(on) => draft.set('enabled', on)}
		/>
		{#if box.kind === 'extension'}
			<SettingRow
				id="vm-take-unanswered"
				label={t('voicemail.set_take_unanswered')}
				help={t('voicemail.set_take_unanswered_help')}
				checked={draft.values.take_unanswered}
				changed={draft.isChanged('take_unanswered')}
				onchange={(on) => draft.set('take_unanswered', on)}
			/>
		{/if}
		<!-- Where the messages go is closed like the messages while an admin is signed in as the person -->
		{#if !session.impersonation}
			<SettingRow
				id="vm-delivery"
				label={t('voicemail.set_delivery')}
				help={t('voicemail.set_delivery_help')}
				changed={draft.isChanged('delivery')}
			>
				{#snippet control(f)}<Select
						id={f.id}
						describedby={f.describedby}
						width="medium"
						options={deliveryOptions}
						value={draft.values.delivery}
						onchange={(e) => draft.set('delivery', e.currentTarget.value as Delivery)}
					/>{/snippet}
			</SettingRow>
			<SettingRow
				id="vm-mail-address"
				label={t('voicemail.set_mail_address')}
				help={t('voicemail.set_mail_address_help')}
				changed={draft.isChanged('mail_address')}
				error={mailError}
			>
				{#snippet control(f)}<Input
						id={f.id}
						describedby={f.describedby}
						invalid={f.invalid}
						type="email"
						width="medium"
						value={draft.values.mail_address}
						oninput={(e) => draft.set('mail_address', e.currentTarget.value)}
					/>{/snippet}
			</SettingRow>
		{/if}
		<SettingRow
			id="vm-transcripts"
			label={t('speech.voicemail_transcripts')}
			help={transcriptsHelp}
			changed={draft.isChanged('transcripts')}
		>
			{#snippet control(f)}<Select
					id={f.id}
					describedby={f.describedby}
					width="medium"
					options={transcriptOptions(box.transcripts, !admin)}
					value={draft.values.transcripts}
					onchange={(e) => draft.set('transcripts', e.currentTarget.value as RecordingTranscripts)}
				/>{/snippet}
		</SettingRow>
	</SettingsGroup>

	<SettingsGroup
		id="vm-menu"
		title={t('voicemail.group_menu')}
		description={t('voicemail.group_menu_desc')}
		consequence={t('voicemail.applies_now')}
	>
		<SettingRow
			id="vm-pin"
			label={t('voicemail.set_pin')}
			help={box.pin_set ? t('voicemail.pin_set_help') : t('voicemail.pin_unset_help')}
		>
			{#snippet control()}<Button class="vm-set-pin" icon={ICONS.password} onclick={() => (pinOpen = true)}
					>{box.pin_set ? t('voicemail.pin_change') : t('voicemail.pin_choose')}</Button
				>{/snippet}
		</SettingRow>
		{#if box.locked_until}
			<SettingRow id="vm-lock" label={t('voicemail.set_locked')}>
				{#snippet control()}<span class="locked"
						>{t('voicemail.locked_until')} <Time value={box.locked_until} kind="dateTime" /></span
					>
					<Button class="vm-unlock" onclick={() => void unlock()}>{t('voicemail.unlock')}</Button>{/snippet}
			</SettingRow>
		{/if}
		{#if box.kind === 'extension'}
			<SettingRow
				id="vm-skip-pin"
				label={t('voicemail.set_skip_pin')}
				help={t('voicemail.set_skip_pin_help')}
				checked={draft.values.skip_pin_own_device}
				changed={draft.isChanged('skip_pin_own_device')}
				onchange={(on) => draft.set('skip_pin_own_device', on)}
			/>
		{/if}
		<SettingRow
			id="vm-play-caller"
			label={t('voicemail.set_play_caller_id')}
			checked={draft.values.play_caller_id}
			changed={draft.isChanged('play_caller_id')}
			onchange={(on) => draft.set('play_caller_id', on)}
		/>
		<SettingRow
			id="vm-play-time"
			label={t('voicemail.set_play_received_at')}
			checked={draft.values.play_received_at}
			changed={draft.isChanged('play_received_at')}
			onchange={(on) => draft.set('play_received_at', on)}
		/>
		<SettingRow
			id="vm-language"
			label={t('voicemail.set_language')}
			help={t('voicemail.set_language_help')}
			changed={draft.isChanged('language')}
		>
			{#snippet control(f)}<Select
					id={f.id}
					describedby={f.describedby}
					width="medium"
					options={languageOptions}
					value={draft.values.language}
					onchange={(e) => draft.set('language', e.currentTarget.value)}
				/>{/snippet}
		</SettingRow>
	</SettingsGroup>

	<SettingsGroup
		id="vm-temporary"
		title={t('voicemail.group_temporary')}
		consequence={t('voicemail.applies_now')}
	>
		<SettingRow
			id="vm-temporary-on"
			label={t('voicemail.set_temporary')}
			help={!box.greetings.includes('temporary')
				? t('voicemail.set_temporary_missing')
				: box.temporary_until && temporaryOn(box)
					? t('voicemail.set_temporary_until', { time: formatDateTime(box.temporary_until) })
					: t('voicemail.set_temporary_help')}
			checked={draft.values.temporary_greeting}
			changed={draft.isChanged('temporary_greeting')}
			onchange={(on) => draft.set('temporary_greeting', on)}
		/>
	</SettingsGroup>

	{#if admin}
		<SettingsGroup id="vm-admin" title={t('voicemail.group_admin')} consequence={t('voicemail.applies_now')}>
			{#if box.kind === 'shared'}
				<SettingRow id="vm-name" label={t('voicemail.set_name')} changed={draft.isChanged('name')}>
					{#snippet control(f)}<Input
							id={f.id}
							describedby={f.describedby}
							width="medium"
							value={draft.values.name}
							oninput={(e) => draft.set('name', e.currentTarget.value)}
						/>{/snippet}
				</SettingRow>
				<SettingRow
					id="vm-number"
					label={t('voicemail.set_number')}
					help={t('voicemail.set_number_help')}
					changed={draft.isChanged('number')}
				>
					{#snippet control(f)}<Input
							id={f.id}
							describedby={f.describedby}
							width="short"
							inputmode="numeric"
							value={draft.values.number}
							oninput={(e) => draft.set('number', e.currentTarget.value)}
						/>{/snippet}
				</SettingRow>
			{/if}
			<SettingRow
				id="vm-max-messages"
				label={t('voicemail.set_max_messages')}
				help={t('voicemail.set_max_messages_help')}
				changed={draft.isChanged('max_messages')}
			>
				{#snippet control(f)}<Input
						id={f.id}
						describedby={f.describedby}
						type="number"
						width="short"
						min={0}
						max={10000}
						value={draft.values.max_messages}
						oninput={(e) => draft.set('max_messages', Number(e.currentTarget.value))}
					/>{/snippet}
			</SettingRow>
			{#if box.kind === 'extension'}
				<SettingRow
					id="vm-dial-out"
					label={t('voicemail.set_dial_out')}
					help={t('voicemail.set_dial_out_help')}
					checked={draft.values.dial_out}
					changed={draft.isChanged('dial_out')}
					onchange={(on) => draft.set('dial_out', on)}
				/>
			{/if}
		</SettingsGroup>
	{/if}
</SettingsBody>
<ChangesBar {draft} onsave={save} />

{#if pinOpen}
	<Dialog
		title={box.pin_set ? t('voicemail.pin_change') : t('voicemail.pin_choose')}
		onclose={() => (pinOpen = false)}
	>
		<form id="vm-pin-form" onsubmit={savePin} novalidate>
			<p class="pin-rules">{t('voicemail.pin_rules')}</p>
			<Field label={t('voicemail.pin_new')} width="short">
				{#snippet children(f)}<Input
						{...f}
						class="vm-pin"
						type="password"
						inputmode="numeric"
						autocomplete="off"
						bind:value={pin}
					/>{/snippet}
			</Field>
			<Field label={t('voicemail.pin_again')} width="short">
				{#snippet children(f)}<Input
						{...f}
						class="vm-pin-again"
						type="password"
						inputmode="numeric"
						autocomplete="off"
						bind:value={pinAgain}
					/>{/snippet}
			</Field>
			<FormStatus tone={pinError ? 'error' : 'neutral'} message={pinError} />
		</form>
		{#snippet footer()}
			<Button onclick={() => (pinOpen = false)}>{t('common.cancel')}</Button>
			<Button variant="primary" type="submit" form="vm-pin-form" busy={pinBusy}
				>{t('voicemail.pin_save')}</Button
			>
		{/snippet}
	</Dialog>
{/if}

<style>
	.locked {
		margin-inline-end: var(--space-3);
	}
	.pin-rules {
		color: var(--text-muted);
		max-inline-size: var(--measure);
	}
</style>
