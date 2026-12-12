<!--
  A device's SIP password behind Show password. The password leaves the
  server only when a person asks for that one password (decision P91):
  POST /api/devices/{id}/password/reveal, after a step-up, counted against
  the account's hourly limit and written to the audit log. value: a
  password the page already holds (the add sheet that just made the
  device). canShow: false for an account without device.edit. onerror
  gets the sentence of a refusal (the limit, a lost permission); a
  cancelled step-up is none.
-->
<script lang="ts">
	import { revealDevicePassword } from '#lib/api/extensions.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import ValueField from '#lib/ui/ValueField.svelte';
	import { ICONS } from '#lib/util/display.ts';

	interface Props {
		deviceId: string;
		label: string;
		value?: string | null;
		canShow?: boolean;
		onerror?: (text: string) => void;
	}

	let { deviceId, label, value = $bindable(null), canShow = true, onerror }: Props = $props();
	let busy = $state(false);

	async function show() {
		if (busy) return;
		busy = true;
		onerror?.('');
		try {
			value = (await withStepUp(() => revealDevicePassword(deviceId))).sip_password;
		} catch (err) {
			const text = failureText(err, t('phones.action_failed'));
			if (text) onerror?.(text);
		} finally {
			busy = false;
		}
	}
</script>

{#if value}
	<ValueField {value} {label} />
{:else if canShow}
	<Button class="show-password" size="sm" icon={ICONS.password} {busy} onclick={() => void show()}
		>{t('phones.byhand_show_password')}</Button
	>
{:else}
	<span class="muted">{t('phones.byhand_password_hidden')}</span>
{/if}

<style>
	.muted {
		color: var(--text-muted);
	}
</style>
