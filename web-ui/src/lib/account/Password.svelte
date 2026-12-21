<!--
  Your account › Password (#password): the current password and a new one
  twice (PUT /api/me/password). A new password ends the account's other
  sessions, which the line says. An account from a directory or a
  single sign-on provider has no password here and gets one sentence.
-->
<script lang="ts">
	import { passwordHint, passwordProblem } from './password-rules.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import { changePassword, type Me } from '#lib/api/me.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import SaveBar from '#lib/ui/SaveBar.svelte';
	import { createForm, FormError } from '#lib/ui/form.svelte.ts';
	import { ApiError } from '#lib/api/client.ts';
	import { signInMethod } from '#lib/identity/identity.ts';

	let { me }: { me: Me } = $props();

	const local = $derived(me.identity_source === 'local');

	const form = createForm({
		id: 'password-form',
		initial: { current: '', next: '', confirm: '' },
		validate: (v) => ({
			current: v.current ? undefined : t('account.password_current_required'),
			next: passwordProblem(v.next, session.passwordPolicy),
			confirm: v.next !== v.confirm ? t('account.password_mismatch') : undefined
		}),
		submit: async (v) => {
			try {
				await changePassword(v.current, v.next);
			} catch (err) {
				if (err instanceof ApiError && err.code === 'current_password_wrong')
					throw new FormError(err.message, 'current');
				throw err;
			}
			return { current: '', next: '', confirm: '' };
		},
		savedMessage: t('account.password_saved')
	});
</script>

<section class="section account-part" id="password" aria-labelledby="password-title">
	<h2 id="password-title">{t('account.password')}</h2>
	{#if !local}
		<p class="note">
			{t(signInMethod(me).key, signInMethod(me).values)}
			{t('account.password_external')}
		</p>
	{:else}
		<form id={form.id} class="part-form" onsubmit={form.onsubmit} novalidate>
			<Field id="current-password" label={t('account.password_current')} error={form.errors.current}>
				{#snippet children(f)}<Input
						{...f}
						type="password"
						autocomplete="current-password"
						bind:value={form.values.current}
					/>{/snippet}
			</Field>
			<Field
				id="new-password"
				label={t('account.password_new')}
				hint={passwordHint(session.passwordPolicy)}
				error={form.errors.next}
			>
				{#snippet children(f)}<Input
						{...f}
						type="password"
						autocomplete="new-password"
						bind:value={form.values.next}
					/>{/snippet}
			</Field>
			<Field id="confirm-password" label={t('account.password_confirm')} error={form.errors.confirm}>
				{#snippet children(f)}<Input
						{...f}
						type="password"
						autocomplete="new-password"
						bind:value={form.values.confirm}
					/>{/snippet}
			</Field>
			<p class="note">{t('account.password_effect')}</p>
			<SaveBar {form} label={t('account.password_save')} />
		</form>
	{/if}
</section>
