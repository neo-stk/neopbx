<!--
  Your account › Profile (#profile): the name and email of the signed-in
  account (PATCH /api/me), with the username and roles as facts. One form,
  one save.

  A new email address needs a step-up and is not the account's at once: the
  server mails a link to it, and the address changes when the link is
  opened. Until then a line under the field names the waiting address, with
  Send again and Cancel change. An address nobody confirmed (from before,
  or typed without a link) gets a warning row with Send a confirmation
  link: only a confirmed address links the account to single sign-on. An
  account with a system role whose address its holder has not confirmed
  gets the row too, saying that a password reset waits for it.
  address-prompt.ts says so once after each sign-in.
  The profile picture sits above the facts (PictureEdit): it is saved at
  once, outside the form.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import {
		cancelEmailChange,
		removeMyAvatar,
		sendEmailConfirmation,
		setMyAvatar,
		updateMe,
		type Me,
		type MeChange
	} from '#lib/api/me.ts';
	import type { AvatarState } from '#lib/api/users.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { membershipLine } from '#lib/people/people.ts';
	import { mailAddressSetting } from '#lib/people/mail-address.ts';
	import PictureEdit from '#lib/people/PictureEdit.svelte';
	import { keepPage } from '#lib/state/keep-page.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import AttentionRow from '#lib/ui/AttentionRow.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import SaveBar from '#lib/ui/SaveBar.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { createForm, warnOnLeave } from '#lib/ui/form.svelte.ts';

	let { me, onchange }: { me: Me; onchange: (me: Me) => void } = $props();

	let addressSetting = $state('');
	const form = createForm({
		id: 'profile-form',
		initial: untrack(() => ({
			first_name: me.first_name,
			last_name: me.last_name,
			email: me.email,
			on_websites: me.picture_on_websites
		})),
		validate: (v) => ({ email: v.email && !v.email.includes('@') ? t('users.email_invalid') : undefined }),
		submit: async (v) => {
			const email = v.email.trim();
			const change: MeChange = { first_name: v.first_name.trim(), last_name: v.last_name.trim(), email };
			// Only when it changed: it is one's own word, which an admin signed in as somebody cannot give
			if (v.on_websites !== me.picture_on_websites) change.picture_on_websites = v.on_websites;
			// A new address needs the password again; names do not
			addressSetting = '';
			const saved = await (email === me.email ? updateMe(change) : withStepUp(() => updateMe(change))).catch(
				(error) => {
					addressSetting = mailAddressSetting(error);
					throw error;
				}
			);
			onchange(saved);
			if (email !== saved.email && saved.email_pending === email) {
				toast.info(t('account.email_confirm_sent', { email }));
			}
			return {
				first_name: saved.first_name,
				last_name: saved.last_name,
				email: saved.email,
				on_websites: saved.picture_on_websites
			};
		},
		savedMessage: t('account.profile_saved')
	});

	$effect(() => warnOnLeave(() => form.dirty));
	// Unsaved changes: the page never loads again by itself
	$effect(() => {
		if (form.dirty) return keepPage();
	});

	let busy = $state<'' | 'send' | 'cancel'>('');

	async function send() {
		addressSetting = '';
		busy = 'send';
		try {
			const saved = await sendEmailConfirmation();
			onchange(saved);
			toast.info(t('account.email_confirm_sent', { email: saved.email_pending || saved.email }));
		} catch (err) {
			addressSetting = mailAddressSetting(err);
			const text = failureText(err, t('errors.network'));
			if (text) toast.error(text);
		} finally {
			busy = '';
		}
	}

	async function cancel() {
		busy = 'cancel';
		try {
			onchange(await cancelEmailChange());
			toast.success(t('account.email_pending_cancelled'));
		} catch (err) {
			const text = failureText(err, t('errors.network'));
			if (text) toast.error(text);
		} finally {
			busy = '';
		}
	}

	/** The new picture goes to the page and to the account menu */
	function pictureChanged(s: AvatarState) {
		onchange({ ...me, ...s });
		if (session.user) session.user = { ...session.user, avatar_version: s.avatar_version };
	}

	const facts = $derived([
		{ label: t('users.username'), value: me.username },
		{ label: t('users.system_role'), value: me.system_role_label, empty: t('users.system_role_none') },
		{ label: t('users.departments_title'), value: membershipLine(me), empty: t('users.no_department') }
	]);
</script>

<section class="section account-part" id="profile" aria-labelledby="profile-title">
	<h2 id="profile-title">{t('account.profile')}</h2>
	<PictureEdit
		id={me.id}
		username={me.username}
		name={me.display_name}
		version={me.avatar_version}
		save={setMyAvatar}
		remove={removeMyAvatar}
		onchange={pictureChanged}
	/>
	<Facts items={facts} />
	<form id={form.id} class="part-form" onsubmit={form.onsubmit} novalidate>
		<Field id="profile-first-name" label={t('users.first_name')}>
			{#snippet children(f)}<Input
					{...f}
					autocomplete="given-name"
					bind:value={form.values.first_name}
				/>{/snippet}
		</Field>
		<Field id="profile-last-name" label={t('users.last_name')}>
			{#snippet children(f)}<Input
					{...f}
					autocomplete="family-name"
					bind:value={form.values.last_name}
				/>{/snippet}
		</Field>
		<Field id="profile-email" label={t('users.email')} error={form.errors.email}>
			{#snippet children(f)}<Input
					{...f}
					type="email"
					autocomplete="email"
					bind:value={form.values.email}
				/>{/snippet}
		</Field>
		{#if me.email_pending}
			<div class="email-pending" role="status">
				<p>{t('account.email_pending', { email: me.email_pending })}</p>
				<span class="email-actions">
					<Button size="sm" busy={busy === 'send'} onclick={() => void send()}
						>{t('account.email_pending_resend')}</Button
					>
					<Button size="sm" busy={busy === 'cancel'} onclick={() => void cancel()}
						>{t('account.email_pending_cancel')}</Button
					>
				</span>
			</div>
		{:else if me.email && (!me.email_confirmed || me.email_confirm_for_reset)}
			<AttentionRow
				tone="warning"
				title={me.email_confirm_for_reset
					? t('account.email_confirm_for_reset')
					: t('account.email_unconfirmed')}
				action={t('account.email_confirm_send')}
				onclick={() => void send()}
			/>
		{/if}
		{#if me.avatar_version && !session.impersonation}
			<Switch
				class="picture-on-websites"
				label={t('account.picture_on_websites')}
				hint={t('account.picture_on_websites_hint')}
				bind:checked={form.values.on_websites}
			/>
		{/if}
		{#if addressSetting}
			<a href={link(addressSetting)}>{t('settings.public_url')}</a>
		{/if}
		<SaveBar {form} label={t('account.save_profile')} />
	</form>
</section>

<style>
	.email-pending {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: var(--space-2) var(--space-4);
	}
	.email-pending p {
		margin: 0;
		color: var(--text-muted);
		overflow-wrap: anywhere;
	}
	.email-actions {
		display: inline-flex;
		gap: var(--space-2);
	}
</style>
