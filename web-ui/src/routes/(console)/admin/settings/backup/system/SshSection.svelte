<!--
  System › Updates on the VM image (docs/vm-image.md): SSH for the account
  admin, which may use sudo, with the public keys pasted here. The VM's
  root unit carries a change out within seconds; while one waits the part
  asks again every three seconds. Switching on hands out root, so it takes
  server.ssh (the owner's by default), asks first and needs a step-up; off
  takes server.config. Outside the VM image it shows nothing.
-->
<script lang="ts">
	import { getSSH, switchSSHOff, switchSSHOn, type SSHStatus } from '#lib/api/system.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';

	let ssh = $state<SSHStatus | null>(null);
	let keys = $state('');
	let busy = $state<'' | 'on' | 'off'>('');
	let line = $state<{ message: string; tone: 'ok' | 'error' }>({ message: '', tone: 'ok' });
	const writable = $derived(canWrite('server.config'));
	// Switching on gives root: server.ssh, the owner's by default
	const mayTurnOn = $derived(writable && canWrite('server.ssh'));

	$effect(() => {
		getSSH()
			.then((s) => (ssh = s))
			.catch(() => {});
	});
	$effect(() => {
		if (!ssh?.waiting) return;
		const timer = setInterval(() => {
			getSSH()
				.then((s) => (ssh = s))
				.catch(() => {});
		}, 3000);
		return () => clearInterval(timer);
	});

	async function save(enabled: boolean) {
		const ok = await confirm(
			enabled
				? {
						title: t('system.ssh.on_title'),
						message: t('system.ssh.on_message'),
						confirmLabel: t('system.ssh.on_confirm')
					}
				: {
						title: t('system.ssh.off_title'),
						message: t('system.ssh.off_message'),
						confirmLabel: t('system.ssh.off_confirm'),
						danger: true
					}
		);
		if (!ok) return;
		busy = enabled ? 'on' : 'off';
		line = { message: '', tone: 'ok' };
		try {
			ssh = await withStepUp(() => (enabled ? switchSSHOn(keys) : switchSSHOff()));
			keys = '';
		} catch (err) {
			const text = failureText(err, t('system.ssh.save_failed'));
			if (text) line = { message: text, tone: 'error' };
		} finally {
			busy = '';
		}
	}
</script>

{#snippet state()}
	{ssh?.enabled ? t('system.ssh.on_for', { user: ssh.user }) : t('system.ssh.off')}
{/snippet}
{#snippet keyList()}
	<span class="keys">
		{#each ssh?.keys ?? [] as k (k.fingerprint)}
			<span>{k.fingerprint}{k.comment ? ` ${k.comment}` : ''}</span>
		{/each}
	</span>
{/snippet}
{#snippet changed()}<Time value={ssh?.changed_at} />{/snippet}

{#if ssh?.available}
	<section class="section" aria-labelledby="ssh-title">
		<h2 id="ssh-title">{t('system.ssh.title')}</h2>
		<p class="note">{t('system.ssh.intro')}</p>
		<Facts
			label={t('system.ssh.title')}
			items={[
				{ label: t('system.ssh.state'), value: state },
				{ label: t('system.ssh.keys'), value: ssh.keys.length ? keyList : null, empty: t('system.none') },
				{ label: t('system.ssh.changed'), value: ssh.changed_at ? changed : null, empty: t('system.never') },
				...(ssh.changed_by ? [{ label: t('system.ssh.changed_by'), value: ssh.changed_by }] : [])
			]}
		/>
		{#if ssh.waiting}
			<Notice message={t('system.ssh.waiting')} />
		{:else if ssh.error}
			<Notice tone="danger" message={t('system.ssh.failed', { error: ssh.error })} />
		{/if}
		{#if mayTurnOn}
			<Field label={t('system.ssh.keys_label')} hint={t('system.ssh.keys_hint')}>
				{#snippet children(f)}<Textarea
						{...f}
						rows={3}
						spellcheck={false}
						autocomplete="off"
						placeholder={t('system.ssh.keys_placeholder')}
						bind:value={keys}
					/>{/snippet}
			</Field>
		{/if}
		{#if mayTurnOn || (writable && ssh.enabled)}
			<div class="actions">
				{#if mayTurnOn}
					<Button busy={busy === 'on'} disabled={!keys.trim() || ssh.waiting} onclick={() => void save(true)}
						>{t(ssh.enabled ? 'system.ssh.save_keys' : 'system.ssh.switch_on')}</Button
					>
				{/if}
				{#if ssh.enabled}
					<Button
						variant="danger-quiet"
						busy={busy === 'off'}
						disabled={ssh.waiting}
						onclick={() => void save(false)}>{t('system.ssh.switch_off')}</Button
					>
				{/if}
			</div>
			<p class="note">{t('system.ssh.off_note')}</p>
		{/if}
		<FormStatus message={line.message} tone={line.tone} />
	</section>
{/if}

<style>
	.note {
		margin: 0;
		color: var(--text-muted);
		max-width: var(--measure);
	}
	.keys {
		display: flex;
		flex-direction: column;
		overflow-wrap: anywhere;
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		align-items: center;
	}
	.section {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
</style>
