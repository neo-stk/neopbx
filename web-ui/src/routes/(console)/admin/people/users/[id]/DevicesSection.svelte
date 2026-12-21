<!--
  The devices of a person's extension with whether each is registered now
  (from GET /api/people/{id} and then the device.registration events the
  page passes on). device.edit adds a device by kind and shows its SIP
  login once (CredentialsDialog), shows the password again or makes a new
  one (a step-up first), switches a device off or on and deletes it. The
  device's own settings (name, transport, emergency caller ID) are on the
  extension's page.
-->
<script lang="ts">
	import {
		deleteDevice,
		newDevicePassword,
		revealDevicePassword,
		updateDevice,
		type DeviceSecret
	} from '#lib/api/extensions.ts';
	import type { PersonDevice } from '#lib/api/people.ts';
	import CredentialsDialog from '#lib/extensions/CredentialsDialog.svelte';
	import DeviceDialog from '#lib/extensions/DeviceDialog.svelte';
	import { formatDateTime } from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { deviceWord } from '#lib/people/reach.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';

	interface Props {
		extensionId: string;
		devices: readonly PersonDevice[];
		/** A device was added, changed or deleted: the page loads the person again */
		onchanged: () => void;
	}

	let { extensionId, devices, onchanged }: Props = $props();

	const canEdit = canWrite('device.edit');
	let adding = $state(false);
	let credentials = $state.raw<{ secret: DeviceSecret; reason: 'new' | 'shown' } | null>(null);

	const failed = (err: unknown) => {
		const text = failureText(err, t('extensions.action_failed'));
		if (text) toast.error(text);
	};

	async function showPassword(d: PersonDevice) {
		try {
			credentials = { secret: await withStepUp(() => revealDevicePassword(d.id)), reason: 'shown' };
		} catch (err) {
			failed(err);
		}
	}

	async function regenerate(d: PersonDevice) {
		const ok = await confirm({
			title: t('extensions.new_password_title'),
			message: t('extensions.new_password_confirm', { name: d.name }),
			confirmLabel: t('extensions.new_password'),
			confirmIcon: ICONS.password,
			danger: true
		});
		if (!ok) return;
		try {
			credentials = { secret: await withStepUp(() => newDevicePassword(d.id)), reason: 'new' };
			toast.success(t('extensions.new_password_done', { name: d.name }));
		} catch (err) {
			failed(err);
		}
	}

	async function setEnabled(d: PersonDevice, enabled: boolean) {
		try {
			await updateDevice(d.id, { enabled });
			toast.success(
				t(enabled ? 'extensions.device_enabled_done' : 'extensions.device_disabled_done', { name: d.name })
			);
			onchanged();
		} catch (err) {
			failed(err);
		}
	}

	async function remove(d: PersonDevice) {
		const ok = await confirm({
			title: t('extensions.device_delete_title'),
			message: t('extensions.device_delete_confirm', { name: d.name }),
			confirmLabel: t('extensions.device_delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteDevice(d.id);
			toast.success(t('extensions.device_deleted_done', { name: d.name }));
			onchanged();
		} catch (err) {
			failed(err);
		}
	}

	function detail(d: PersonDevice): string {
		const word = t(deviceWord(d));
		// The kind only when the name does not say it already
		const parts = word === d.name ? [] : [word];
		if (!d.enabled) parts.push(t('extensions.device_off'));
		else if (d.state === 'offline' && d.last_seen_at)
			parts.push(t('people.device_last_seen', { time: formatDateTime(d.last_seen_at) }));
		return joinParts(parts);
	}
	const stateWord = (d: PersonDevice) =>
		!d.enabled
			? ''
			: d.state === 'online'
				? t('people.device_online')
				: d.state === 'offline'
					? t('people.device_offline')
					: t('people.device_unknown');
</script>

<section class="section" id="devices" aria-labelledby="person-devices-title">
	<div class="section-head">
		<h2 id="person-devices-title" class="section-title">{t('people.section_devices')}</h2>
		<span class="head-actions">
			<a class="quiet-link" href={link(`/admin/devices/rooms/${encodeURIComponent(extensionId)}`)}
				>{t('people.extension_settings')}</a
			>
			{#if canEdit}
				<Button class="add-device" size="sm" variant="ghost" icon={ICONS.add} onclick={() => (adding = true)}
					>{t('extensions.device_add')}</Button
				>
			{/if}
		</span>
	</div>
	{#if devices.length}
		<ul class="devices" aria-label={t('people.section_devices')}>
			{#each devices as d (d.id)}
				<li class="device">
					<span class="main">
						<span class="name">{d.name}</span>
						{#if detail(d)}<span class="sub">{detail(d)}</span>{/if}
					</span>
					{#if stateWord(d)}
						<span
							class={['state', d.state === 'online' && 'is-online', d.state === 'offline' && 'is-offline']}
							><span class="dot" aria-hidden="true"></span>{stateWord(d)}</span
						>
					{/if}
					{#if canEdit}
						<MenuButton kebab label={t('extensions.device_actions', { name: d.name })}>
							<MenuItem icon={ICONS.password} haspopup="dialog" onselect={() => void showPassword(d)}
								>{t('extensions.show_password_menu')}</MenuItem
							>
							<MenuItem icon={ICONS.password} onselect={() => void regenerate(d)}
								>{t('extensions.new_password_menu')}</MenuItem
							>
							<MenuItem
								icon={d.enabled ? ICONS.disable : ICONS.enable}
								onselect={() => void setEnabled(d, !d.enabled)}
								>{d.enabled ? t('extensions.device_disable_menu') : t('extensions.enable')}</MenuItem
							>
							<MenuDivider />
							<MenuItem icon={ICONS.delete} danger onselect={() => void remove(d)}
								>{t('extensions.device_delete')}</MenuItem
							>
						</MenuButton>
					{/if}
				</li>
			{/each}
		</ul>
	{:else}
		<p class="none">{t('people.no_devices')}</p>
	{/if}
</section>

{#if adding}
	<DeviceDialog
		{extensionId}
		device={null}
		onclose={() => (adding = false)}
		oncreated={(secret) => {
			adding = false;
			credentials = { secret, reason: 'new' };
			onchanged();
		}}
		onsaved={() => onchanged()}
	/>
{/if}
{#if credentials}
	<CredentialsDialog
		secret={credentials.secret}
		reason={credentials.reason}
		onclose={() => (credentials = null)}
	/>
{/if}

<style>
	.head-actions {
		display: inline-flex;
		align-items: center;
		gap: 12px;
	}
	.quiet-link {
		color: var(--np-blue-ink);
		font-size: 13px;
	}
	.devices {
		margin: 0 calc(-1 * var(--row-pad-x));
		padding: 0;
		list-style: none;
	}
	.device {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto auto;
		align-items: center;
		gap: 12px 20px;
		min-height: 56px;
		padding: 8px var(--row-pad-x);
		border-bottom: 1px solid var(--np-line);
	}
	.main {
		display: grid;
		gap: 2px;
		min-width: 0;
	}
	.name {
		font-size: 14px;
		font-weight: 500;
	}
	.sub {
		color: var(--np-ink-2);
		font-size: 13px;
	}
	.state {
		display: inline-flex;
		align-items: center;
		gap: 7px;
		color: var(--np-ink-2);
		font-size: 13px;
		white-space: nowrap;
	}
	.dot {
		width: 9px;
		height: 9px;
		border-radius: 50%;
		box-shadow: inset 0 0 0 1.6px var(--np-line-strong);
	}
	.state.is-online {
		color: var(--np-lime-ink);
		font-weight: 500;
	}
	.state.is-online .dot {
		background: var(--np-lime-ink);
		box-shadow: none;
	}
	.state.is-offline {
		color: var(--np-amber);
		font-weight: 500;
	}
	.state.is-offline .dot {
		background: var(--np-amber);
		box-shadow: none;
	}
	.none {
		margin: 0;
		padding: 16px 0;
		color: var(--np-ink-2);
	}
</style>
