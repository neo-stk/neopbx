<!--
  /set-password#<token>: where a one-time password link leads (an account
  made without a password, or a new link an admin made). The route takes
  the token out of the address and hands it over; empty when there is
  none.

  The server says whose password the link sets, or that it cannot be used
  (unknown, used and expired look the same). A usable one gets a form:
  password, password again. Saving sets the password, spends the link and
  ends the account's sessions; the page then leads to the sign-in.

  Without a link, or with one that cannot be used, a server that can send
  mail offers to send one: the person names a username or an email
  address (POST /api/auth/password-reset). The answer is the same whether
  an account fits or not, so the page says only that a mail is on its way
  if one does.

  Started from NeoDesk's set-password page.

  Screen readers: when the step changes, focus goes to the heading, so the
  new step is read from its start; the form's step focuses its field.
-->
<script lang="ts">
	import { onMount, tick, untrack } from 'svelte';
	import { passwordHint, passwordProblem } from '#lib/account/password-rules.ts';
	import { ApiError, setCsrfToken } from '#lib/api/client.ts';
	import {
		getAuthState,
		peekPasswordLink,
		requestPasswordReset,
		usePasswordLink,
		type LinkInfo
	} from '#lib/api/signin.ts';
	import { formatDateTime } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import States from '#lib/ui/States.svelte';
	import { createForm, FormError } from '#lib/ui/form.svelte.ts';
	import PasswordField from './PasswordField.svelte';
	import PublicFrame from './PublicFrame.svelte';
	import { refusalText } from './login.ts';

	interface Props {
		/** The token from the link's fragment; '' when the address had none */
		token: string;
		/** Called when the link turned out unusable or was spent, so the route forgets it */
		onspent?: () => void;
	}

	let { token, onspent }: Props = $props();

	type Phase = 'loading' | 'failed' | 'none' | 'invalid' | 'form' | 'done' | 'request' | 'requested';
	let phase = $state<Phase>('loading');
	/** Why the link could not be read */
	let failure = $state('');
	let found = $state.raw<LinkInfo | null>(null);
	let heading = $state<HTMLElement | null>(null);
	let passwordInput = $state<HTMLInputElement | null>(null);
	let loginInput = $state<HTMLInputElement | null>(null);
	/** The server can send mail: a link can be asked for here */
	let canRequest = $state(false);

	/* A new step: focus on its heading, or on the field of the form */
	$effect(() => {
		const p = phase;
		if (p === 'loading') return;
		untrack(
			() =>
				void tick().then(() =>
					(p === 'form' ? passwordInput : p === 'request' ? loginInput : heading)?.focus()
				)
		);
	});

	async function load() {
		phase = 'loading';
		try {
			const state = await getAuthState();
			setCsrfToken(state.csrf_token);
			canRequest = state.password_reset;
		} catch (err) {
			failure = refusalText(err, 'errors.network');
			phase = 'failed';
			return;
		}
		if (!token) {
			phase = canRequest ? 'request' : 'none';
			return;
		}
		try {
			found = await peekPasswordLink(token);
			phase = 'form';
		} catch (err) {
			if (err instanceof ApiError && err.status === 404) {
				onspent?.();
				phase = 'invalid';
			} else {
				failure = refusalText(err, 'errors.network');
				phase = 'failed';
			}
		}
	}

	onMount(() => void load());

	const form = createForm({
		initial: { password: '', again: '' },
		validate: (v) => {
			const problem = passwordProblem(v.password, found?.password_policy);
			return {
				password: problem,
				again: !problem && v.again !== v.password ? t('password_rule.differ') : undefined
			};
		},
		submit: async (v) => {
			try {
				await usePasswordLink(token, v.password);
			} catch (err) {
				if (err instanceof ApiError && err.status === 404) {
					onspent?.();
					phase = 'invalid';
					return;
				}
				const field = err instanceof ApiError && err.code?.startsWith('password_') ? 'password' : undefined;
				throw new FormError(refusalText(err, 'password_link.failed'), field);
			}
			onspent?.();
			phase = 'done';
		}
	});

	const request = createForm({
		initial: { login: '' },
		validate: (v) => ({ login: v.login.trim() ? undefined : t('password_link.request_login_required') }),
		submit: async (v) => {
			try {
				await requestPasswordReset(v.login.trim());
			} catch (err) {
				throw new FormError(refusalText(err, 'password_link.request_failed'), 'login');
			}
			phase = 'requested';
		}
	});

	const title = $derived(
		phase === 'done'
			? t('password_link.done_title')
			: phase === 'invalid'
				? t('password_link.invalid_title')
				: phase === 'request' || phase === 'requested'
					? t('password_link.request_title')
					: t('password_link.title')
	);
</script>

<PublicFrame {title} bind:heading>
	<div class="link-body">
		{#if phase === 'loading'}
			<States kind="loading" lines={2} />
		{:else if phase === 'failed'}
			<States kind="error" message={failure} retryLabel={t('errors.try_again')} onretry={() => void load()} />
		{:else if phase === 'none'}
			<p>{t('password_link.no_link')}</p>
			<div><Button href={link('/login')}>{t('errors.go_sign_in')}</Button></div>
		{:else if phase === 'invalid'}
			<Notice tone="warning" message={t('password_link.unusable')} />
			<div class="link-actions">
				{#if canRequest}
					<Button variant="primary" onclick={() => (phase = 'request')}
						>{t('password_link.request_new')}</Button
					>
				{/if}
				<Button href={link('/login')}>{t('errors.go_sign_in')}</Button>
			</div>
		{:else if phase === 'request'}
			<p class="link-for">{t('password_link.request_intro')}</p>
			<form id={request.id} class="link-form" onsubmit={request.onsubmit} novalidate>
				<Field label={t('password_link.request_login')} error={request.errors.login} required>
					{#snippet children(f)}<Input
							{...f}
							autocomplete="username"
							autocapitalize="none"
							spellcheck="false"
							bind:value={request.values.login}
							bind:element={loginInput}
						/>{/snippet}
				</Field>
				{#if request.status.state === 'error'}<FormStatus status={request.status} />{/if}
				<Button type="submit" variant="primary" block busy={request.busy}
					>{t('password_link.request_send')}</Button
				>
			</form>
			<p class="link-back"><a href={link('/login')}>{t('auth.back_to_sign_in')}</a></p>
		{:else if phase === 'requested'}
			<p role="status">{t('password_link.requested')}</p>
			<div><Button variant="primary" href={link('/login')}>{t('errors.go_sign_in')}</Button></div>
		{:else if phase === 'form' && found}
			<p class="link-for">
				{found.display_name && found.display_name !== found.username
					? t('password_link.intro_named', { name: found.display_name, username: found.username })
					: t('password_link.intro', { username: found.username })}
			</p>
			<p class="link-for">{t('password_link.until', { time: formatDateTime(found.expires_at) })}</p>
			<form id={form.id} class="link-form" onsubmit={form.onsubmit} novalidate>
				<!-- The username for password managers, which file the new password under it -->
				<input
					class="sr-only"
					type="text"
					autocomplete="username"
					value={found.username}
					readonly
					tabindex="-1"
					aria-hidden="true"
				/>
				<PasswordField
					label={t('auth.password')}
					hint={passwordHint(found.password_policy)}
					error={form.errors.password}
					autocomplete="new-password"
					required
					bind:value={form.values.password}
					bind:element={passwordInput}
				/>
				<Field label={t('password_rule.repeat')} error={form.errors.again} required>
					{#snippet children(f)}
						<Input {...f} type="password" autocomplete="new-password" bind:value={form.values.again} />
					{/snippet}
				</Field>
				{#if form.status.state === 'error'}<FormStatus status={form.status} />{/if}
				<Button type="submit" variant="primary" block busy={form.busy}>{t('password_link.save')}</Button>
			</form>
		{:else if phase === 'done'}
			<p role="status">{t('password_link.done_text')}</p>
			<div><Button variant="primary" href={link('/login')}>{t('errors.go_sign_in')}</Button></div>
		{/if}
	</div>
</PublicFrame>

<style>
	.link-body {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.link-body p {
		margin: 0;
	}
	.link-for {
		color: var(--text-muted);
	}
	.link-form {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.link-form > :global(.form-group) {
		margin: 0;
	}
	.link-actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	@media (pointer: coarse) {
		.link-back a {
			display: inline-flex;
			align-items: center;
			min-height: 44px;
		}
	}
</style>
