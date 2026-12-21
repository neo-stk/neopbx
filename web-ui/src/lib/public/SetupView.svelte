<!--
  First-run setup: on a new server, the first person names the company
  (the default department) and makes the owner account. The server takes
  it once (POST /api/setup); afterwards this page says the server is set
  up and leads to the sign-in. Saving signs the owner in and opens the
  console. The language the page is shown in becomes the owner's and the
  department's. On the VM image the page first asks for the setup code the
  VM's console screen shows (docs/vm-image.md).
-->
<script lang="ts">
	import { onMount } from 'svelte';
	import { DEFAULT_POLICY, passwordHint, passwordProblem } from '#lib/account/password-rules.ts';
	import { ApiError, setCsrfToken } from '#lib/api/client.ts';
	import { getAuthState, runSetup } from '#lib/api/signin.ts';
	import { i18n, t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { checkPublicUrl } from '#lib/settings/tabs/general.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import States from '#lib/ui/States.svelte';
	import { createForm, FormError } from '#lib/ui/form.svelte.ts';
	import PasswordField from './PasswordField.svelte';
	import PublicFrame from './PublicFrame.svelte';
	import { refusalText } from './login.ts';

	interface Props {
		/** Leave the page (tests pass their own) */
		go?: (url: string) => void;
	}

	let { go = (url) => location.assign(url) }: Props = $props();

	let phase = $state<'loading' | 'failed' | 'form' | 'done'>('loading');
	let heading = $state<HTMLElement | null>(null);
	let codeRequired = $state(false);
	let offerAddress = $state(false);

	async function load() {
		phase = 'loading';
		try {
			const state = await getAuthState();
			setCsrfToken(state.csrf_token);
			codeRequired = state.setup_code_required;
			offerAddress = state.setup_public_url === true;
			if (offerAddress) form.values.public_url = location.origin;
			phase = state.setup_needed ? 'form' : 'done';
		} catch {
			phase = 'failed';
		}
	}

	onMount(() => void load());

	/** The field each refusal of the server belongs to */
	const FIELD_OF: Record<string, string> = {
		setup_code_wrong: 'setup_code',
		public_url_invalid: 'public_url',
		department_name_invalid: 'department_name',
		department_name_taken: 'department_name',
		username_invalid: 'username',
		username_taken: 'username',
		email_invalid: 'email',
		name_too_long: 'first_name',
		name_has_link: 'first_name',
		password_too_short: 'password',
		password_too_long: 'password'
	};

	const form = createForm({
		initial: {
			setup_code: '',
			public_url: '',
			department_name: '',
			first_name: '',
			last_name: '',
			username: '',
			email: '',
			password: '',
			again: ''
		},
		validate: (v) => {
			const problem = passwordProblem(v.password);
			const addressError = offerAddress && checkPublicUrl(v.public_url);
			return {
				public_url: addressError ? t(addressError) : undefined,
				setup_code: !codeRequired || v.setup_code.trim() ? undefined : t('setup.enter_code'),
				department_name: v.department_name.trim() ? undefined : t('setup.enter_company'),
				username: v.username.trim() ? undefined : t('setup.enter_username'),
				password: problem,
				again: !problem && v.again !== v.password ? t('password_rule.differ') : undefined
			};
		},
		submit: async (v) => {
			try {
				await runSetup({
					department_name: v.department_name.trim(),
					first_name: v.first_name.trim(),
					last_name: v.last_name.trim(),
					username: v.username.trim(),
					email: v.email.trim(),
					password: v.password,
					language: i18n.lang,
					...(offerAddress ? { public_url: v.public_url.trim() } : {}),
					...(codeRequired ? { setup_code: v.setup_code.trim() } : {})
				});
			} catch (err) {
				if (err instanceof ApiError && err.code === 'setup_done') {
					phase = 'done';
					return;
				}
				const field = err instanceof ApiError && err.code ? FIELD_OF[err.code] : undefined;
				throw new FormError(refusalText(err, 'setup.failed'), field);
			}
			go(link('/'));
		}
	});
</script>

<PublicFrame title={phase === 'done' ? t('setup.done_title') : t('setup.title')} bind:heading>
	{#if phase === 'loading'}
		<States kind="loading" lines={4} />
	{:else if phase === 'failed'}
		<States
			kind="error"
			message={t('errors.network')}
			retryLabel={t('errors.try_again')}
			onretry={() => void load()}
		/>
	{:else if phase === 'done'}
		<div class="setup-done">
			<p>{t('setup.done_text')}</p>
			<Button variant="primary" href={link('/login')}>{t('errors.go_sign_in')}</Button>
		</div>
	{:else}
		<p class="setup-intro">{t('setup.intro')}</p>
		<form id={form.id} class="setup-form" onsubmit={form.onsubmit} novalidate>
			{#if codeRequired}
				<Field label={t('setup.code')} hint={t('setup.code_hint')} error={form.errors.setup_code} required>
					{#snippet children(f)}
						<Input
							{...f}
							autocomplete="off"
							autocapitalize="characters"
							spellcheck="false"
							bind:value={form.values.setup_code}
						/>
					{/snippet}
				</Field>
			{/if}
			<Field
				label={t('setup.company')}
				hint={t('setup.company_hint')}
				error={form.errors.department_name}
				required
			>
				{#snippet children(f)}
					<Input {...f} autocomplete="organization" bind:value={form.values.department_name} />
				{/snippet}
			</Field>
			{#if offerAddress}
				<Field
					label={t('settings.public_url')}
					hint={t('settings.public_url_help')}
					error={form.errors.public_url}
				>
					{#snippet children(field)}
						<Input {...field} type="url" autocomplete="url" bind:value={form.values.public_url} />
					{/snippet}
				</Field>
			{/if}
			<div class="setup-names">
				<Field label={t('setup.first_name')} error={form.errors.first_name}>
					{#snippet children(f)}
						<Input {...f} autocomplete="given-name" bind:value={form.values.first_name} />
					{/snippet}
				</Field>
				<Field label={t('setup.last_name')}>
					{#snippet children(f)}
						<Input {...f} autocomplete="family-name" bind:value={form.values.last_name} />
					{/snippet}
				</Field>
			</div>
			<Field label={t('auth.username')} hint={t('setup.username_hint')} error={form.errors.username} required>
				{#snippet children(f)}
					<Input
						{...f}
						autocomplete="username"
						autocapitalize="none"
						spellcheck="false"
						bind:value={form.values.username}
					/>
				{/snippet}
			</Field>
			<Field label={t('setup.email')} hint={t('setup.email_hint')} error={form.errors.email}>
				{#snippet children(f)}
					<Input {...f} type="email" autocomplete="email" spellcheck="false" bind:value={form.values.email} />
				{/snippet}
			</Field>
			<PasswordField
				label={t('auth.password')}
				hint={passwordHint(DEFAULT_POLICY)}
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
			<Button type="submit" variant="primary" block busy={form.busy}>{t('setup.save')}</Button>
		</form>
	{/if}
</PublicFrame>

<style>
	.setup-intro {
		margin: 0 0 var(--space-4);
		color: var(--text-muted);
	}
	.setup-form {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.setup-form > :global(.form-group),
	.setup-names > :global(.form-group) {
		margin: 0;
	}
	.setup-names {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
		gap: var(--space-4);
	}
	.setup-done {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: var(--space-4);
	}
	.setup-done p {
		margin: 0;
	}
</style>
