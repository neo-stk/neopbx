<!--
  The step-up dialog (lib/people/step-up.svelte.ts): one per page that
  sends a request the server may answer with step_up_required. It asks
  for the person's password, and the code of the authenticator app when
  the account has it (GET /api/me says), proves them with
  POST /api/auth/step-up and hands the answer back to withStepUp, which
  sends the request again. An account with a passkey can use it instead
  (Use a passkey): one that checks the person needs no password, a
  security key without a PIN needs the password typed first. An account
  whose only second factor is passkeys, at an address where passkeys do
  not work, types a recovery code. Cancel ends the action without a
  message.

  An account that signs in through an OpenID Connect provider has no
  password here: Continue opens a window that signs it in again at the
  provider (lib/identity/provider-step-up.ts). The page stays as it is
  meanwhile. When the window answers done, the request goes again and the
  change is saved; any other answer shows why in the dialog, with Try
  again, and Cancel leaves the change unsaved on the page. Where no window
  opens, the page itself goes to the provider and comes back with
  ?step_up=<answer>, which it says once; the person then makes the change
  again within five minutes. Such an account with a passkey can use it
  instead.

  Asked from a dialog, the question sits on it (over): the dialog keeps what
  was typed, and shows why the server refused the save after the password.

  Inside a Settings section built from several parts the section shows the
  one dialog (own): the parts' hosts stay empty.
-->
<script lang="ts">
	import { onDestroy, onMount, untrack } from 'svelte';
	import { getMe, stepUp, stepUpWithPasskey, type Me } from '#lib/api/me.ts';
	import { PasskeyCancelled, passkeysSupported } from '#lib/api/passkeys.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { providerCheckHref, stepUpHref } from '#lib/identity/identity.ts';
	import {
		STEP_UP_FAILURE,
		listen,
		newAttempt,
		openWindow,
		readAnswer,
		windowsWork,
		type StepUpAnswer
	} from '#lib/identity/provider-step-up.ts';
	import { loginUrl } from '#lib/shell/session-guard.svelte.ts';
	import Notice from '#lib/ui/Notice.svelte';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import { createForm, FormError } from '#lib/ui/form.svelte.ts';
	import { useSection } from '#lib/settings/section.svelte.ts';
	import { stepUpRequest } from './step-up.svelte.ts';

	/** The section's own host (lib/settings/section.svelte.ts) */
	let { own = false }: { own?: boolean } = $props();
	const inSection = !!useSection();
	const active = $derived(!inSection || own);

	/** null while it is not known; then whether the code field shows */
	let needsCode = $state<boolean | null>(null);
	/** The account can step up with a passkey here */
	let passkey = $state(false);
	/** The account's only second factor is passkeys: the passkey is the way, the password helps a key without a PIN */
	let passkeyOnly = $state(false);
	let passkeyBusy = $state(false);
	let passkeyError = $state('');
	/** The provider an account signs in through, '' for a password here */
	let provider = $state('');
	/** Which provider it is, for the docs' section (identity_provider_kind) */
	let providerKind = $state('');
	/** The step-up window is open and its answer not in yet */
	let waiting = $state(false);
	/** Why the last step-up at the provider did not work, null when none failed */
	let refusal = $state<Exclude<StepUpAnswer, 'done'> | null>(null);
	let stopListening: () => void = () => {};

	/** What the dialog offers for an account */
	function choose(me: Me): void {
		passkey = me.second_factor_methods.includes('passkey') && me.passkeys_available && passkeysSupported();
		if (me.identity_source === 'oidc') {
			provider = me.identity_provider_name || '?';
			providerKind = me.identity_provider_kind;
			needsCode = false;
			return;
		}
		needsCode = me.second_factor !== '' && (me.second_factor_methods.includes('totp') || !passkey);
		passkeyOnly = passkey && me.second_factor !== '' && !needsCode;
	}

	$effect(() => {
		if (!active || !stepUpRequest.open) return;
		untrack(() => {
			needsCode = null;
			passkey = false;
			passkeyOnly = false;
			passkeyError = '';
			provider = '';
			providerKind = '';
			endWait();
			refusal = null;
			form.reset({ password: '', code: '' });
			// Without the answer the field shows: a code the account lacks is not asked for by the server
			getMe().then(choose, () => (needsCode = true));
		});
	});

	async function usePasskey() {
		if (passkeyBusy) return;
		passkeyBusy = true;
		passkeyError = '';
		try {
			await stepUpWithPasskey(form.values.password);
			stepUpRequest.finish(true);
		} catch (err) {
			passkeyError =
				err instanceof PasskeyCancelled
					? t('account.passkey_cancelled')
					: form.values.password
						? t('stepup.failed')
						: t('stepup.passkey_failed');
		} finally {
			passkeyBusy = false;
		}
	}

	/* Back from the provider without a window: say how it went, once */
	onMount(() => {
		if (!active) return;
		const url = new URL(location.href);
		const result = readAnswer(url.searchParams.get('step_up'));
		if (!result) return;
		url.searchParams.delete('step_up');
		history.replaceState(history.state, '', url.pathname + url.search + url.hash);
		if (result === 'done') {
			toast.success(t('identity.step_up_done'));
			return;
		}
		const say = (name: string) => toast.error(t(STEP_UP_FAILURE[result], { name }));
		getMe().then(
			(me) => say(me.identity_provider_name || '?'),
			() => say('?')
		);
	});

	function endWait() {
		stopListening();
		stopListening = () => {};
		waiting = false;
	}

	onDestroy(endWait);

	/** Sign in again at the provider: in a window of its own, or this page goes there when none opens */
	function toProvider() {
		endWait();
		refusal = null;
		const attempt = newAttempt();
		stopListening = listen(attempt, (answer) => {
			endWait();
			if (answer === 'done') stepUpRequest.finish(true);
			else refusal = answer;
		});
		if (!openWindow(attempt)) {
			endWait();
			location.assign(stepUpHref(location.pathname + location.search));
			return;
		}
		waiting = true;
	}

	function cancel() {
		endWait();
		stepUpRequest.finish(false);
	}

	const form = createForm({
		initial: { password: '', code: '' },
		validate: (v) => ({
			password: v.password || passkeyOnly ? undefined : t('stepup.password_required'),
			code: needsCode && !v.code.trim() ? t('stepup.code_required') : undefined
		}),
		submit: async (v) => {
			if (passkeyOnly) return usePasskey();
			try {
				await stepUp(v.password, needsCode ? v.code.trim() : undefined);
			} catch (err) {
				throw new FormError(err instanceof Error ? err.message : t('stepup.failed'), 'password');
			}
			stepUpRequest.finish(true);
		}
	});
</script>

{#if active && stepUpRequest.open}
	<Dialog
		over
		class="step-up-dialog"
		title={t('stepup.title')}
		message={provider ? undefined : passkeyOnly ? t('stepup.message_passkey') : t('stepup.message')}
		beforeclose={() => !form.busy}
		onclose={cancel}
	>
		{#if provider}
			{#if refusal}
				<Notice class="step-up-refusal" tone="danger" role="alert">
					<p>{t(STEP_UP_FAILURE[refusal], { name: provider })}</p>
					{#if refusal === 'not_signed_in_again'}
						<p>
							{t('identity.step_up_not_again_admin', { name: provider })}
							<a href={providerCheckHref(providerKind)} target="_blank" rel="noopener noreferrer"
								>{t('identity.step_up_docs')}</a
							>
						</p>
					{:else if refusal === 'no_sign_in_time'}
						<p>
							<a href={providerCheckHref(providerKind)} target="_blank" rel="noopener noreferrer"
								>{t('identity.step_up_docs')}</a
							>
						</p>
					{/if}
				</Notice>
			{:else if waiting}
				<p class="step-up-provider" role="status">{t('identity.step_up_waiting', { name: provider })}</p>
			{:else}
				<!-- Where no window can open (a desktop app without one) the page itself goes -->
				<p class="step-up-provider">
					{t(windowsWork() ? 'identity.step_up_provider' : 'identity.step_up_provider_page', {
						name: provider
					})}
				</p>
			{/if}
			{#if passkey}
				<div class="passkey">
					<Button class="step-up-passkey" icon="key" busy={passkeyBusy} onclick={() => void usePasskey()}
						>{t('stepup.passkey')}</Button
					>
					<FormStatus message={passkeyError} tone={passkeyError ? 'error' : 'neutral'} />
				</div>
			{/if}
		{:else}
			<form id={form.id} class="step-up-form" data-theme-protected onsubmit={form.onsubmit} novalidate>
				<Field
					label={t('stepup.password')}
					hint={passkeyOnly ? t('stepup.password_for_key') : undefined}
					error={form.errors.password}
				>
					{#snippet children(f)}<Input
							{...f}
							type="password"
							autocomplete="current-password"
							data-autofocus
							bind:value={form.values.password}
						/>{/snippet}
				</Field>
				{#if needsCode}
					<Field label={t('stepup.code')} hint={t('stepup.code_hint')} error={form.errors.code} width="short">
						{#snippet children(f)}<Input
								{...f}
								inputmode="numeric"
								autocomplete="one-time-code"
								bind:value={form.values.code}
							/>{/snippet}
					</Field>
				{/if}
				<FormStatus status={form.status} />
				{#if passkeyOnly}
					<FormStatus message={passkeyError} tone={passkeyError ? 'error' : 'neutral'} />
				{/if}
				{#if passkey && !passkeyOnly}
					<div class="passkey">
						<Button class="step-up-passkey" icon="key" busy={passkeyBusy} onclick={() => void usePasskey()}
							>{t('stepup.passkey')}</Button
						>
						<p class="hint">{t('stepup.passkey_hint')}</p>
						<FormStatus message={passkeyError} tone={passkeyError ? 'error' : 'neutral'} />
					</div>
				{/if}
			</form>
		{/if}
		{#snippet footer()}
			<Button onclick={cancel}>{t('common.cancel')}</Button>
			{#if provider && refusal === 'no_sign_in_time'}
				<!-- Only an administrator can change this: another try fails the same way -->
			{:else if provider && refusal === 'signed_out'}
				<!-- The session that asked has ended: a new step-up would fail the same way -->
				<Button
					class="step-up-continue"
					variant="primary"
					onclick={() => location.assign(loginUrl(null, false))}>{t('errors.go_sign_in')}</Button
				>
			{:else if provider}
				<Button class="step-up-continue" variant="primary" onclick={toProvider}
					>{refusal
						? t('errors.try_again')
						: waiting
							? t('identity.step_up_open_again')
							: t('identity.step_up_continue')}</Button
				>
			{:else if passkeyOnly}
				<Button
					class="step-up-passkey"
					variant="primary"
					icon="key"
					busy={passkeyBusy}
					onclick={() => void usePasskey()}>{t('stepup.passkey')}</Button
				>
			{:else}
				<Button variant="primary" type="submit" form={form.id} busy={form.busy}>{t('stepup.confirm')}</Button>
			{/if}
		{/snippet}
	</Dialog>
{/if}

<style>
	.step-up-provider {
		margin: 0;
		max-width: var(--measure);
	}
	:global(.step-up-refusal) p {
		margin: 0;
		max-width: var(--measure);
	}
	:global(.step-up-refusal) p + p {
		margin-top: var(--space-2);
	}
	.step-up-form {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.passkey {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: var(--space-2);
		padding-top: var(--space-3);
		border-top: 1px solid var(--rule);
	}
	.hint {
		margin: 0;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
