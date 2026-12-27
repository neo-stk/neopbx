<!--
  /invite#v=1&secret=<secret>: where an app invitation leads when it is
  opened in a browser (docs/app-sign-in.md, Invitation). The route takes the
  secret out of the address and hands it over; empty when there is none.

  The server says whose account the invitation is for, or that it does not
  work (unknown, used, withdrawn and expired look the same). A working one
  offers two ways: open it in the NeoPBX app on this phone, which sets up
  the app and the sign-in in one go, or choose the password here. Saving
  uses the invitation, so it stops working in the app too; the page then
  leads to the sign-in.

  Screen readers: when the step changes, focus goes to the heading.
-->
<script lang="ts">
	import { onMount, tick, untrack } from 'svelte';
	import { passwordHint, passwordProblem } from '#lib/account/password-rules.ts';
	import { ApiError, setCsrfToken } from '#lib/api/client.ts';
	import { getAuthState, peekInvitation, useInvitation, type LinkInfo } from '#lib/api/signin.ts';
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
	import { appLink } from './invite-token.ts';
	import { refusalText } from './login.ts';

	interface Props {
		/** The secret from the link's fragment; '' when the address had none */
		secret: string;
		/** Called when the invitation turned out unusable or was used, so the route forgets it */
		onspent?: () => void;
	}

	let { secret, onspent }: Props = $props();

	type Phase = 'loading' | 'failed' | 'none' | 'invalid' | 'form' | 'done';
	let phase = $state<Phase>('loading');
	/** Why the link could not be read */
	let failure = $state('');
	let found = $state.raw<LinkInfo | null>(null);
	let heading = $state<HTMLElement | null>(null);

	$effect(() => {
		const p = phase;
		if (p === 'loading') return;
		untrack(() => void tick().then(() => heading?.focus()));
	});

	async function load() {
		phase = 'loading';
		if (!secret) {
			phase = 'none';
			return;
		}
		try {
			setCsrfToken((await getAuthState()).csrf_token);
			found = await peekInvitation(secret);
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
				await useInvitation(secret, v.password);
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

	const title = $derived(
		phase === 'done'
			? t('password_link.done_title')
			: phase === 'invalid'
				? t('invite.invalid_title')
				: t('invite.title')
	);
</script>

<PublicFrame {title} bind:heading>
	<div class="invite-body">
		{#if phase === 'loading'}
			<States kind="loading" lines={2} />
		{:else if phase === 'failed'}
			<States kind="error" message={failure} retryLabel={t('errors.try_again')} onretry={() => void load()} />
		{:else if phase === 'none'}
			<p>{t('invite.no_code')}</p>
			<div><Button href={link('/login')}>{t('errors.go_sign_in')}</Button></div>
		{:else if phase === 'invalid'}
			<Notice tone="warning" message={t('invite.invalid_text')} />
			<div><Button href={link('/login')}>{t('errors.go_sign_in')}</Button></div>
		{:else if phase === 'form' && found}
			<p class="invite-for">
				{t('invite.intro', { name: found.display_name || found.username, username: found.username })}
			</p>
			<p class="invite-for">{t('invite.until', { time: formatDateTime(found.expires_at) })}</p>
			<section class="invite-part" aria-labelledby="invite-app">
				<h2 id="invite-app">{t('invite.app_title')}</h2>
				<p class="invite-for">{t('invite.app_text')}</p>
				<div>
					<Button variant="primary" href={appLink(location.origin, secret)}>{t('invite.open_app')}</Button>
				</div>
			</section>
			<section class="invite-part" aria-labelledby="invite-browser">
				<h2 id="invite-browser">{t('invite.browser_title')}</h2>
				<form id={form.id} class="invite-form" onsubmit={form.onsubmit} novalidate>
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
					/>
					<Field label={t('password_rule.repeat')} error={form.errors.again} required>
						{#snippet children(f)}
							<Input {...f} type="password" autocomplete="new-password" bind:value={form.values.again} />
						{/snippet}
					</Field>
					{#if form.status.state === 'error'}<FormStatus status={form.status} />{/if}
					<Button type="submit" block busy={form.busy}>{t('password_link.save')}</Button>
				</form>
			</section>
		{:else if phase === 'done'}
			<p role="status">{t('password_link.done_text')}</p>
			<div><Button variant="primary" href={link('/login')}>{t('errors.go_sign_in')}</Button></div>
		{/if}
	</div>
</PublicFrame>

<style>
	.invite-body {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.invite-body p,
	.invite-part h2 {
		margin: 0;
	}
	.invite-part h2 {
		font-size: var(--text-md);
	}
	.invite-for {
		color: var(--text-muted);
	}
	.invite-part,
	.invite-form {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	.invite-part + .invite-part {
		border-top: 1px solid var(--border);
		padding-top: var(--space-4);
	}
	.invite-form > :global(.form-group) {
		margin: 0;
	}
</style>
