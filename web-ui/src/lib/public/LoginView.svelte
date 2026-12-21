<!--
  The sign-in page. It asks the server first (GET /api/auth/state): a new
  server goes to the first-run setup, a browser that is signed in already
  goes on to where it was going (or to the set-up of a second factor the
  server requires and the session still lacks), and everyone else gets
  the form.

  Steps: the password, or a passkey alone where the server allows it and
  the browser can; for an account with a second factor the code from the
  authenticator app, a passkey or a recovery code; where the server requires a
  second factor and the account has none, its set-up (QR code, manual key,
  first code) and the recovery codes, before the sign-in ends. Afterwards
  the browser goes to ?return= when it is a page of this console
  (returnUrl.ts), else to the start page.

  "Forgot your password?" leads to /set-password, which asks for a link by
  mail, when the server can send mail.

  Besides the password: one button per OpenID Connect provider the server
  offers (GET /api/auth/sign-in-options), which starts the provider's
  sign-in with ?return= and Remember me, and a line that the directory's
  password works too when LDAP sign-in is on. A refusal the provider's
  callback sends back (?error=) is shown above the form. The passkey and
  the providers are the other ways in, below the form under "or".

  Started from NeoDesk's LoginView (see lib/public/UPSTREAM.md): the promo
  panel, the desktop mode, the password change an admin asks for and the
  attestation badge are not part of NeoPBX; its single sign-on buttons
  are rebuilt on the providers list.

  Screen readers: a new step moves focus to its first field; the sentence
  of a refusal is an alert, the notice why a session ended a status.
-->
<script lang="ts">
	import { markSignedIn } from '#lib/account/address-prompt.ts';
	import { onMount, tick, untrack } from 'svelte';
	import { ApiError, setCsrfToken } from '#lib/api/client.ts';
	import {
		answerSecondFactor,
		confirmTotp,
		endSignIn,
		getAuthState,
		signIn,
		signInWithPasskey,
		startTotp,
		type LoginResult,
		type TotpStart
	} from '#lib/api/signin.ts';
	import { getSignInOptions, type SignInOptions } from '#lib/api/identity.ts';
	import { PasskeyCancelled, passkeysSupported } from '#lib/api/passkeys.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { startHref } from '#lib/identity/identity.ts';
	import { link } from '#lib/nav.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import QR from '#lib/ui/QR.svelte';
	import States from '#lib/ui/States.svelte';
	import ValueCopy from '#lib/ui/ValueCopy.svelte';
	import PasswordField from './PasswordField.svelte';
	import PublicFrame from './PublicFrame.svelte';
	import { codeDigits, refusalText, type LoginQuery } from './login.ts';

	interface Props {
		query: LoginQuery;
		/** Leave the page (tests pass their own) */
		go?: (url: string, replace?: boolean) => void;
	}

	let { query, go = (url, replace) => (replace ? location.replace(url) : location.assign(url)) }: Props =
		$props();

	const uid = $props.id();
	/** How a recovery code looks; a format, not text to translate */
	const RECOVERY_FORMAT = 'XXXXX-XXXXX';

	let phase = $state<'loading' | 'failed' | 'ready'>('loading');
	let step = $state<'password' | 'second' | 'enrol' | 'codes'>('password');
	let username = $state('');
	let password = $state('');
	let remember = $state(false);
	let code = $state('');
	let recovery = $state('');
	/** What the second step asks for */
	let mode = $state<'code' | 'recovery' | 'passkey'>('code');
	const useRecovery = $derived(mode === 'recovery');
	/** The second step's methods (LoginResult.methods) */
	let methods = $state<string[]>([]);
	/** The server allows a sign-in with a passkey alone, and this browser can run one */
	let passkeySignIn = $state(false);
	/** The server can send mail: "Forgot your password?" */
	let passwordReset = $state(false);
	const passkeyHere = passkeysSupported();
	const passkeySecond = $derived(passkeyHere && methods.includes('passkey'));
	let challenge = '';
	let enrolment = $state<TotpStart | null>(null);
	let recoveryCodes = $state<string[]>([]);
	let busy = $state(false);
	let error = $state(untrack(() => (query.providerErrorKey ? t(query.providerErrorKey) : '')));
	let options = $state.raw<SignInOptions>({ providers: [], directory: false });
	let missing = $state<'username' | 'password' | 'code' | null>(null);

	let usernameInput = $state<HTMLInputElement | null>(null);
	let passwordInput = $state<HTMLInputElement | null>(null);
	let codeInput = $state<HTMLInputElement | null>(null);
	let recoveryInput = $state<HTMLInputElement | null>(null);
	let heading = $state<HTMLElement | null>(null);

	const title = $derived(
		step === 'second'
			? mode === 'passkey'
				? t('auth.use_passkey')
				: t('auth.second_title')
			: step === 'enrol'
				? t('auth.enrol_title')
				: step === 'codes'
					? t('auth.codes_title')
					: t('auth.sign_in')
	);

	function done() {
		markSignedIn();
		go(query.returnPath ?? link('/'));
	}

	async function load() {
		phase = 'loading';
		try {
			const [state, offered] = await Promise.all([
				getAuthState(),
				getSignInOptions().catch(() => ({ providers: [], directory: false }))
			]);
			options = offered;
			setCsrfToken(state.csrf_token);
			passkeySignIn = state.passkey_sign_in && passkeyHere;
			passwordReset = state.password_reset;
			if (state.setup_needed) {
				go(link('/setup'), true);
				return;
			}
			if (state.signed_in && state.must_enrol) {
				// Signed in, but the second factor the server requires is not set up yet (a reload in the middle)
				phase = 'ready';
				await showEnrol();
				return;
			}
			if (state.signed_in) {
				go(query.returnPath ?? link('/'), true);
				return;
			}
		} catch {
			phase = 'failed';
			return;
		}
		phase = 'ready';
		await tick();
		usernameInput?.focus();
	}

	onMount(() => void load());

	async function submitPassword(e: SubmitEvent) {
		e.preventDefault();
		if (busy) return;
		error = '';
		const name = username.trim();
		missing = !name ? 'username' : !password ? 'password' : null;
		if (missing) {
			// Name the field that is empty (WCAG 3.3.3)
			error = missing === 'username' ? t('auth.enter_username') : t('auth.enter_password');
			(missing === 'username' ? usernameInput : passwordInput)?.focus();
			return;
		}
		busy = true;
		let res: LoginResult;
		try {
			res = await signIn({ username: name, password, remember });
		} catch (err) {
			busy = false;
			error = refusalText(err, 'auth.sign_in_failed');
			await tick();
			passwordInput?.select();
			passwordInput?.focus();
			return;
		}
		busy = false;
		if (res.second_factor_required) {
			challenge = res.challenge;
			await showSecond(res.methods);
		} else if (res.must_enrol) {
			await showEnrol();
		} else {
			done();
		}
	}

	async function showSecond(list: string[]) {
		step = 'second';
		methods = list;
		mode = list.includes('totp') ? 'code' : passkeyHere && list.includes('passkey') ? 'passkey' : 'recovery';
		code = '';
		recovery = '';
		error = '';
		missing = null;
		await tick();
		if (mode === 'recovery') recoveryInput?.focus();
		else if (mode === 'code') codeInput?.focus();
	}

	/**
	 * A passkey: alone from the password step, or as the second step.
	 * Closing the browser's dialog says so and changes nothing else.
	 */
	async function usePasskey() {
		if (busy) return;
		error = '';
		missing = null;
		busy = true;
		try {
			const res = await signInWithPasskey(step === 'second' ? { challenge, remember } : { remember });
			busy = false;
			if (res.must_enrol) await showEnrol();
			else done();
		} catch (err) {
			busy = false;
			if (err instanceof PasskeyCancelled) {
				error = t('auth.passkey_cancelled');
				return;
			}
			const message = refusalText(err, 'auth.passkey_failed');
			if (err instanceof ApiError && err.code === 'challenge_ended') {
				await backToPassword(message);
				return;
			}
			error = message;
		}
	}

	async function backToPassword(message = '') {
		step = 'password';
		challenge = '';
		code = '';
		recovery = '';
		password = '';
		error = message;
		missing = null;
		await tick();
		passwordInput?.focus();
	}

	async function toggleRecovery() {
		mode = mode !== 'recovery' ? 'recovery' : methods.includes('totp') ? 'code' : 'passkey';
		error = '';
		missing = null;
		await tick();
		if (mode === 'recovery') recoveryInput?.focus();
		else if (mode === 'code') codeInput?.focus();
	}

	async function submitSecond(e?: SubmitEvent) {
		e?.preventDefault();
		if (busy) return;
		if (mode === 'passkey') return usePasskey();
		error = '';
		const value = useRecovery ? recovery.trim() : codeDigits(code);
		if (useRecovery ? !value : value.length !== 6) {
			missing = 'code';
			error = useRecovery ? t('auth.enter_recovery') : t('auth.enter_code');
			(useRecovery ? recoveryInput : codeInput)?.focus();
			return;
		}
		missing = null;
		busy = true;
		try {
			await answerSecondFactor(challenge, value);
		} catch (err) {
			busy = false;
			const message = refusalText(err, 'auth.code_failed');
			// Five wrong codes or five minutes end the step: the password comes first again
			if (err instanceof ApiError && err.code === 'challenge_ended') {
				await backToPassword(message);
				return;
			}
			error = message;
			if (!useRecovery) code = '';
			await tick();
			(useRecovery ? recoveryInput : codeInput)?.focus();
			return;
		}
		busy = false;
		done();
	}

	/** The server requires a second factor and the account has none: it is set up before the sign-in ends */
	async function showEnrol() {
		step = 'enrol';
		code = '';
		error = '';
		missing = null;
		enrolment = null;
		busy = true;
		try {
			// The sign-in started a session: its writes need the session's CSRF token
			const state = await getAuthState();
			setCsrfToken(state.csrf_token);
			enrolment = await startTotp();
		} catch (err) {
			error = refusalText(err, 'auth.enrol_failed');
		}
		busy = false;
		await tick();
		codeInput?.focus();
	}

	/*
	 * Leaving the set-up ends the session the sign-in started, so the next
	 * person at this browser gets the form and not this account's set-up.
	 * The next sign-in needs a CSRF token that is not bound to it.
	 */
	async function leaveEnrol() {
		if (busy) return;
		busy = true;
		try {
			await endSignIn();
		} catch {
			/* Without an answer the session still ends with its idle time */
		}
		try {
			setCsrfToken((await getAuthState()).csrf_token);
		} catch {
			/* The sign-in says so if the token is refused */
		}
		busy = false;
		enrolment = null;
		await backToPassword();
	}

	async function submitEnrol(e?: SubmitEvent) {
		e?.preventDefault();
		if (busy || !enrolment) return;
		error = '';
		const value = codeDigits(code);
		if (value.length !== 6) {
			missing = 'code';
			error = t('auth.enter_code');
			codeInput?.focus();
			return;
		}
		missing = null;
		busy = true;
		try {
			recoveryCodes = await confirmTotp(value);
		} catch (err) {
			busy = false;
			error = refusalText(err, 'auth.code_failed');
			code = '';
			await tick();
			codeInput?.focus();
			return;
		}
		busy = false;
		step = 'codes';
		await tick();
		heading?.focus();
	}

	/* Digits only; the sixth one sends the code (typed or pasted). No
	   maxlength: a pasted "123 456" would lose its last digit to it before
	   the space is dropped (WCAG 3.3.8). */
	function oncodeinput(e: Event) {
		const digits = codeDigits((e.currentTarget as HTMLInputElement).value);
		if (digits !== code) code = digits;
		if (digits.length === 6) void (step === 'enrol' ? submitEnrol() : submitSecond());
	}
</script>

<PublicFrame {title} bind:heading>
	{#if phase === 'loading'}
		<States kind="loading" lines={2} />
	{:else if phase === 'failed'}
		<States
			kind="error"
			message={t('errors.network')}
			retryLabel={t('errors.try_again')}
			onretry={() => void load()}
		/>
	{:else}
		{#if query.endedKey && !error && step === 'password'}
			<Notice class="public-notice" role="status" message={t(query.endedKey)} />
		{/if}
		{#if error}
			<Notice class="public-notice" tone="danger" role="alert" message={error} />
		{/if}

		{#if step === 'password'}
			<form class="public-form" novalidate onsubmit={submitPassword}>
				<Field label={t('auth.username')} id="username">
					{#snippet children(f)}
						<Input
							{...f}
							invalid={missing === 'username'}
							name="username"
							autocomplete="username"
							autocapitalize="none"
							spellcheck="false"
							required
							bind:value={username}
							bind:element={usernameInput}
						/>
					{/snippet}
				</Field>
				<PasswordField
					label={t('auth.password')}
					id="password"
					name="password"
					autocomplete="current-password"
					required
					invalid={missing === 'password'}
					bind:value={password}
					bind:element={passwordInput}
				/>
				<Checkbox inline label={t('auth.remember_me')} name="remember" bind:checked={remember} />
				<Button type="submit" variant="primary" block {busy}>{t('auth.sign_in')}</Button>
				{#if options.directory}
					<p class="public-intro directory-note">{t('identity.login_directory_note')}</p>
				{/if}
				{#if passwordReset}
					<p class="public-links">
						<a class="forgot" href={link('/set-password')}>{t('auth.forgot_password')}</a>
					</p>
				{/if}
			</form>
			{#if passkeySignIn || options.providers.length}
				<div class="providers" role="group" aria-labelledby="{uid}-providers">
					<p class="providers-or" id="{uid}-providers">{t('identity.login_or')}</p>
					{#if passkeySignIn}
						<Button class="passkey-sign-in" icon="key" block {busy} onclick={() => void usePasskey()}
							>{t('auth.passkey_sign_in')}</Button
						>
					{/if}
					{#each options.providers as p (p.id)}
						<Button class="provider-button" block href={startHref(p.id, query.returnPath, remember)}>
							{#if p.icon_url}<img class="provider-icon" src={p.icon_url} alt="" />{/if}
							{t('identity.login_with', { name: p.name })}
						</Button>
					{/each}
				</div>
			{/if}
		{:else if step === 'second'}
			<form class="public-form" novalidate onsubmit={submitSecond}>
				<p class="public-intro" id="{uid}-second-intro">
					{#if useRecovery}
						{t('auth.recovery_intro')}
					{:else if mode === 'passkey'}
						{t('auth.passkey_intro')}
					{:else}
						{t('auth.second_intro')} {t('auth.sixth_digit')}
					{/if}
				</p>
				{#if useRecovery}
					<Field label={t('auth.recovery_code')} id="recovery-code">
						{#snippet children(f)}
							<Input
								{...f}
								describedby={[f.describedby, `${uid}-second-intro`].filter(Boolean).join(' ')}
								invalid={missing === 'code'}
								class="mono"
								placeholder={RECOVERY_FORMAT}
								autocomplete="off"
								autocapitalize="characters"
								spellcheck="false"
								maxlength={24}
								bind:value={recovery}
								bind:element={recoveryInput}
							/>
						{/snippet}
					</Field>
				{:else if mode === 'code'}
					<Field label={t('auth.code')} id="totp-code">
						{#snippet children(f)}
							<Input
								{...f}
								describedby={[f.describedby, `${uid}-second-intro`].filter(Boolean).join(' ')}
								invalid={missing === 'code'}
								class="code-input"
								inputmode="numeric"
								autocomplete="one-time-code"
								bind:value={code}
								bind:element={codeInput}
								oninput={oncodeinput}
							/>
						{/snippet}
					</Field>
				{/if}
				{#if mode === 'passkey'}
					<Button class="passkey-second" type="submit" variant="primary" icon="key" block {busy}
						>{t('auth.use_passkey')}</Button
					>
				{:else}
					<Button type="submit" variant="primary" block {busy}>{t('auth.verify')}</Button>
				{/if}
				{#if mode === 'code' && passkeySecond}
					<Button class="passkey-second" icon="key" block {busy} onclick={() => void usePasskey()}
						>{t('auth.use_passkey')}</Button
					>
				{/if}
				<p class="public-links">
					{#if !useRecovery || methods.includes('totp') || passkeySecond}
						<Button variant="link" onclick={() => void toggleRecovery()}
							>{useRecovery
								? methods.includes('totp')
									? t('auth.use_code')
									: t('auth.use_passkey')
								: t('auth.use_recovery')}</Button
						>
					{/if}
					<Button variant="link" onclick={() => void backToPassword()}>{t('auth.back_to_sign_in')}</Button>
				</p>
			</form>
		{:else if step === 'enrol'}
			<form class="public-form" novalidate onsubmit={submitEnrol}>
				<p class="public-intro" id="{uid}-enrol-intro">{t('auth.enrol_intro')}</p>
				{#if enrolment}
					<div class="enrol-qr">
						<QR text={enrolment.otpauth_uri} label={t('auth.qr_label')} size={184} />
					</div>
					<div class="enrol-key" role="group" aria-labelledby="{uid}-manual-key">
						<span class="enrol-key-label" id="{uid}-manual-key">{t('auth.manual_key')}</span>
						<ValueCopy value={enrolment.secret} label={t('auth.manual_key')} />
					</div>
					<Field label={t('auth.code')} id="enrol-code">
						{#snippet children(f)}
							<Input
								{...f}
								describedby={[f.describedby, `${uid}-enrol-intro`].filter(Boolean).join(' ')}
								invalid={missing === 'code'}
								class="code-input"
								inputmode="numeric"
								autocomplete="one-time-code"
								bind:value={code}
								bind:element={codeInput}
								oninput={oncodeinput}
							/>
						{/snippet}
					</Field>
					<Button type="submit" variant="primary" block {busy}>{t('auth.verify')}</Button>
				{:else if busy}
					<States kind="loading" lines={2} />
				{:else}
					<Button variant="primary" block onclick={() => void showEnrol()}>{t('errors.try_again')}</Button>
				{/if}
				<p class="public-links">
					<Button variant="link" onclick={() => void leaveEnrol()}>{t('auth.back_to_sign_in')}</Button>
				</p>
			</form>
		{:else}
			<div class="public-form">
				<p class="public-intro">{t('auth.codes_intro')}</p>
				<ul class="recovery-codes mono" aria-label={t('auth.codes_list')}>
					{#each recoveryCodes as c (c)}<li>{c}</li>{/each}
				</ul>
				<Button variant="primary" block onclick={done}>{t('auth.codes_saved')}</Button>
			</div>
		{/if}
	{/if}
</PublicFrame>

<style>
	:global(.public-notice) {
		margin-block-end: var(--space-4);
	}
	.public-form {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.public-form > :global(.form-group) {
		margin: 0;
	}
	.public-intro {
		margin: 0;
		color: var(--text-muted);
	}
	.public-form :global(.code-input) {
		font-size: var(--text-md);
		letter-spacing: 0.2em;
	}
	.enrol-qr {
		align-self: center;
	}
	.enrol-key {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		overflow-wrap: anywhere;
	}
	.enrol-key-label {
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.recovery-codes {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: var(--space-1) var(--space-4);
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.directory-note {
		font-size: var(--text-sm);
	}
	.providers {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		margin-block-start: var(--space-5);
	}
	.provider-icon {
		inline-size: var(--icon-btn-glyph);
		block-size: var(--icon-btn-glyph);
		flex: none;
		object-fit: contain;
	}
	.providers-or {
		display: flex;
		align-items: center;
		gap: var(--space-3);
		margin: 0 0 var(--space-1);
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.providers-or::before,
	.providers-or::after {
		content: '';
		flex: 1;
		border-block-start: 1px solid var(--rule);
	}
	@media (pointer: coarse) {
		.providers > :global(.btn) {
			min-height: 44px;
		}
	}
	.public-links {
		display: flex;
		flex-wrap: wrap;
		justify-content: space-between;
		gap: var(--space-2);
		margin: 0;
	}
	/* Text links that are buttons: a 44 px target on touch screens */
	@media (pointer: coarse) {
		.public-links > :global(.btn),
		.public-links > .forgot {
			min-height: 44px;
		}
		.public-links > .forgot {
			display: inline-flex;
			align-items: center;
		}
	}
</style>
