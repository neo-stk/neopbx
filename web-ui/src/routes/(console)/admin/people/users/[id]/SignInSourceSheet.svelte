<!--
  Where a person signs in, set by hand (docs/identity.md, Linking an
  account by hand; PUT /api/users/{id}/sign-in-source): with a password
  here, with the directory's password, or at a provider as one of its
  people, named by the provider's ID of them. Everything that signed in to
  the account before ends, so the sheet says so. Only for whoever may edit
  accounts in every department; it needs a step-up.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { listOidcProviders } from '#lib/api/identity.ts';
	import { setSignInSource, type User } from '#lib/api/users.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { createForm, FormError } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		user: User;
		onclose: () => void;
		onsaved: () => void;
	}

	let { user, onclose, onsaved }: Props = $props();

	/** The enabled providers, as options `oidc:<id>` */
	let providers = $state.raw<{ value: string; label: string }[]>([]);

	async function loadProviders() {
		try {
			const page = await listOidcProviders({ limit: 100, offset: 0 });
			providers = page.items
				.filter((p) => p.enabled)
				.map((p) => ({ value: `oidc:${p.id}`, label: t('identity.source_oidc', { name: p.name }) }));
		} catch {
			// Whoever may not see the providers still picks one of the others
			providers = [];
		}
	}

	$effect(() => {
		untrack(() => void loadProviders());
	});

	const options = $derived([
		{ value: 'local', label: t('identity.source_local') },
		{ value: 'ldap', label: t('identity.source_ldap') },
		...providers
	]);

	const form = createForm({
		initial: untrack(() => ({
			source:
				user.identity_source === 'oidc' ? `oidc:${user.identity_provider_id}` : String(user.identity_source),
			subject: '',
			dn: ''
		})),
		validate: (v) => ({
			subject:
				v.source.startsWith('oidc:') && !v.subject.trim()
					? t('api_errors.provider_subject_invalid')
					: undefined
		}),
		submit: async (v) => {
			const provider = v.source.startsWith('oidc:') ? v.source.slice(5) : '';
			try {
				await withStepUp(() =>
					setSignInSource(
						user.id,
						provider
							? { source: 'oidc', provider_id: provider, subject: v.subject.trim() }
							: v.source === 'ldap'
								? { source: 'ldap', dn: v.dn.trim() }
								: { source: 'local' }
					)
				);
			} catch (err) {
				const message = failureText(err, t('users.action_failed'));
				if (message === null) return;
				throw new FormError(message);
			}
			toast.success(t('users.source_saved', { name: user.display_name }));
			onsaved();
			onclose();
		}
	});

	const source = $derived(form.values.source);
	/** A password here already: nothing to change */
	const same = $derived(source === 'local' && user.identity_source === 'local');
</script>

<Sheet
	class="sign-in-source-sheet"
	title={t('users.source_title', { name: user.display_name })}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} class="source-form" onsubmit={form.onsubmit} novalidate>
		<Field label={t('identity.signs_in_with')}>
			{#snippet children(f)}<Select {...f} {options} bind:value={form.values.source} />{/snippet}
		</Field>
		{#if source.startsWith('oidc:')}
			<Field
				label={t('users.source_subject')}
				hint={t('users.source_subject_hint')}
				error={form.errors.subject}
			>
				{#snippet children(f)}<Input
						{...f}
						bind:value={form.values.subject}
						autocomplete="off"
						spellcheck={false}
						maxlength={255}
					/>{/snippet}
			</Field>
		{:else if source === 'ldap'}
			<Field label={t('users.source_dn')} hint={t('users.source_dn_hint', { username: user.username })}>
				{#snippet children(f)}<Input
						{...f}
						bind:value={form.values.dn}
						placeholder={`uid=${user.username},ou=people,dc=example,dc=org`}
						autocomplete="off"
						spellcheck={false}
					/>{/snippet}
			</Field>
		{/if}
		{#if !same}
			<p class="ends">
				{t('users.source_ends', { name: user.display_name })}
				{#if source === 'local'}{t('users.source_local_next')}{/if}
			</p>
		{/if}
	</form>
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy} disabled={same}
			>{t('users.source_apply')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.source-form {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.ends {
		margin: 0;
	}
</style>
