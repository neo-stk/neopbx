<script lang="ts">
	import { onDestroy } from 'svelte';
	import Btn from '#lib/caller/Btn.svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import QR from '#lib/ui/QR.svelte';
	import { EnrolmentState, enrolmentFile } from './enrolment.svelte.ts';

	let { surface = 'console' }: { surface?: 'console' | 'caller' } = $props();

	const enrolment = new EnrolmentState();
	const heading = $props.id();
	let message = $state('');
	let error = $state(false);
	const statusMessage = $derived(
		error
			? message
			: enrolment.expired
				? t('app_sign_in.expired')
				: enrolment.redeemedName
					? t('app_sign_in.done', { name: enrolment.redeemedName })
					: message
	);
	$effect(() =>
		onConsoleEvents((e) => {
			if (enrolment.onEvent(e)) {
				error = false;
				message = '';
			}
		})
	);
	onDestroy(() => enrolment.clear());

	async function create() {
		message = '';
		error = false;
		try {
			await enrolment.create();
		} catch (err) {
			error = true;
			message = err instanceof Error ? err.message : t('api_errors.internal');
		}
	}

	async function hide() {
		message = '';
		error = false;
		try {
			await enrolment.hide();
		} catch (err) {
			error = true;
			message = err instanceof Error ? err.message : t('api_errors.internal');
		}
	}

	async function copy(value: string) {
		try {
			await navigator.clipboard.writeText(value);
			error = false;
			message = t('common.copied');
		} catch {
			error = true;
			message = t('common.copy_failed');
		}
	}

	function download(value: string) {
		const url = URL.createObjectURL(enrolmentFile(value));
		const file = document.createElement('a');
		file.href = url;
		file.download = 'neopbx.enrolment';
		file.click();
		setTimeout(() => URL.revokeObjectURL(url), 1000);
	}
</script>

{#if surface === 'caller'}
	<section class="np-phone-setup" id="phone-app" aria-labelledby={heading}>
		<h2 id={heading} class="np-label">{t('app_sign_in.setup')}</h2>
		{#if enrolment.current}
			<p class="np-quiet">{t('app_sign_in.scan')}</p>
			<div class="np-qr">
				<QR text={enrolment.current.link} label={t('app_sign_in.qr')} />
			</div>
			<input class="np-link" aria-label={t('app_sign_in.link')} readonly value={enrolment.current.link} />
			<div class="np-actions">
				<Btn onclick={() => enrolment.current && copy(enrolment.current.link)}>{t('app_sign_in.copy')}</Btn>
				<Btn onclick={() => enrolment.current && download(enrolment.current.link)}
					>{t('app_sign_in.file')}</Btn
				>
				<Btn disabled={enrolment.busy} onclick={() => void create()}>{t('app_sign_in.replace')}</Btn>
				<Btn variant="text" disabled={enrolment.busy} onclick={() => void hide()}>{t('app_sign_in.hide')}</Btn
				>
			</div>
		{:else}
			<div class="np-actions">
				<Btn variant="plain" glyph="mobile" disabled={enrolment.busy} onclick={() => void create()}
					>{t('app_sign_in.show')}</Btn
				>
			</div>
		{/if}
		{#if statusMessage}
			<p class={['np-status', error && 'err']} role={error ? 'alert' : 'status'} aria-live="polite">
				{statusMessage}
			</p>
		{/if}
	</section>
{:else}
	<section class="section account-part" id="phone-app" aria-labelledby={heading}>
		<div class="section-head"><h2 id={heading}>{t('app_sign_in.setup')}</h2></div>
		{#if enrolment.current}
			<p class="note">{t('app_sign_in.scan')}</p>
			<QR text={enrolment.current.link} label={t('app_sign_in.qr')} />
			<input
				class="input setup-link"
				aria-label={t('app_sign_in.link')}
				readonly
				value={enrolment.current.link}
			/>
			<div class="actions">
				<Button onclick={() => enrolment.current && copy(enrolment.current.link)}
					>{t('app_sign_in.copy')}</Button
				>
				<Button onclick={() => enrolment.current && download(enrolment.current.link)}
					>{t('app_sign_in.file')}</Button
				>
				<Button busy={enrolment.busy} onclick={() => void create()}>{t('app_sign_in.replace')}</Button>
				<Button variant="ghost" busy={enrolment.busy} onclick={() => void hide()}
					>{t('app_sign_in.hide')}</Button
				>
			</div>
		{:else}
			<div class="actions">
				<Button busy={enrolment.busy} onclick={() => void create()}>{t('app_sign_in.show')}</Button>
			</div>
		{/if}
		<FormStatus message={statusMessage} tone={error ? 'error' : 'neutral'} />
	</section>
{/if}

<style>
	.section {
		display: grid;
		gap: var(--space-3);
	}
	.note {
		margin: 0;
		color: var(--text-muted);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.setup-link {
		width: min(100%, 32rem);
	}

	/* Quiet caller surface (docs/caller-design.md): --np-* tokens only, no lime buttons */
	.np-phone-setup {
		display: block;
	}
	.np-label {
		margin: 30px 0 6px;
		font-size: 15px;
		font-weight: 600;
		line-height: 20px;
	}
	.np-quiet {
		margin: var(--np-space-3) 0 0;
		color: var(--np-ink-2);
		font-size: var(--np-size-2);
		line-height: var(--np-line-2);
	}
	.np-qr {
		margin-top: var(--np-space-3);
	}
	.np-qr :global(.qr) {
		border-color: var(--np-line);
		border-radius: var(--np-radius-s, var(--radius));
	}
	.np-link {
		box-sizing: border-box;
		display: block;
		width: min(100%, 32rem);
		min-height: var(--np-touch);
		margin-top: var(--np-space-3);
		padding: 0 var(--np-space-3);
		border: 1px solid var(--np-line-strong);
		border-radius: var(--np-radius-s, var(--radius));
		background: var(--np-fill);
		color: var(--np-ink);
		font-family: var(--np-font-text);
		font-size: var(--np-size-2);
		line-height: var(--np-line-2);
	}
	.np-link:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	.np-actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--np-space-2);
		padding-top: var(--np-space-3);
	}
	.np-status {
		margin: var(--np-space-3) 0 0;
		color: var(--np-ink-2);
		font-size: var(--np-size-2);
		line-height: var(--np-line-2);
	}
	.np-status.err {
		color: var(--np-red);
	}
</style>
