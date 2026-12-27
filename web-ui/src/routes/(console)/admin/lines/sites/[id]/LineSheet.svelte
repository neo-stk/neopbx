<!--
  Set a site's own line for emergency calls (trunk.edit, a step-up): the
  device's address, and only when it asks for one the user name and the
  password. The port and the calls at once are under More settings. The
  saved password stays when its field is empty. At a site with a country of its
  own it says that only that country's emergency numbers use the line.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { setSiteLine, type Site } from '#lib/api/sites.ts';
	import { regionName } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { withStepUp } from '#lib/people/step-up.svelte.ts';
	import { lineErrors } from '#lib/sites/sites.ts';
	import Button from '#lib/ui/Button.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';

	let { site, onclose, onsaved }: { site: Site; onclose: () => void; onsaved: (s: Site) => void } = $props();

	// The sheet is made for one site and closed after a save.
	const old = untrack(() => site.emergency_line);
	let more = $state((old?.port ?? 5060) !== 5060 || (old?.calls ?? 1) !== 1);

	// The saved password goes to no other device, so a changed one needs it again
	const kept = (v: { address: string; port: string; user: string }) =>
		!!old?.has_password &&
		old.address === v.address.trim() &&
		String(old.port) === v.port.trim() &&
		old.user === v.user.trim();

	const form = createForm({
		initial: {
			address: old?.address ?? '',
			port: String(old?.port ?? 5060),
			login: !!old?.user,
			user: old?.user ?? '',
			password: '',
			calls: String(old?.calls ?? 1)
		},
		validate: (v) => {
			const e = lineErrors(v);
			if (e.port || e.calls) more = true;
			const text = (k?: string) => (k ? t(k) : undefined);
			return {
				address: text(e.address),
				port: text(e.port),
				user: text(e.user),
				password: v.login && !v.password && !kept(v) ? t('sites.line_password_required') : undefined,
				calls: text(e.calls)
			};
		},
		submit: async (v) => {
			const fields = {
				address: v.address.trim(),
				port: Number(v.port),
				user: v.login ? v.user.trim() : '',
				calls: Number(v.calls),
				// Left out, the saved one stays
				...(v.login && !v.password ? {} : { password: v.login ? v.password : '' })
			};
			onsaved(await withStepUp(() => setSiteLine(site.id, fields)));
		}
	});
</script>

<Sheet
	class="site-line-sheet"
	title={t('sites.line_title')}
	subtitle={site.name}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<p class="intro">
			{t('sites.line_intro')}
			{#if site.country}{t('sites.line_country', { country: regionName(site.country, site.country) })}{/if}
		</p>
		<Field
			label={t('sites.line_address')}
			hint={t('sites.line_address_hint')}
			error={form.errors.address}
			width="host"
			required
		>
			{#snippet children(f)}<Input
					{...f}
					data-autofocus
					dir="ltr"
					autocomplete="off"
					maxlength={45}
					placeholder="192.168.1.30"
					bind:value={form.values.address}
				/>{/snippet}
		</Field>
		<Switch label={t('sites.line_login')} bind:checked={form.values.login} />
		{#if form.values.login}
			<Field label={t('trunks.username')} error={form.errors.user} width="medium" required>
				{#snippet children(f)}<Input
						{...f}
						dir="ltr"
						autocomplete="off"
						maxlength={64}
						bind:value={form.values.user}
					/>{/snippet}
			</Field>
			<Field
				label={t('trunks.password')}
				hint={kept(form.values) ? t('lines.password_kept') : t('sites.line_login_hint')}
				error={form.errors.password}
				width="medium"
				required={!kept(form.values)}
			>
				{#snippet children(f)}<Input
						{...f}
						type="password"
						dir="ltr"
						autocomplete="new-password"
						maxlength={64}
						bind:value={form.values.password}
					/>{/snippet}
			</Field>
		{/if}
		<Disclosure class="line-more" title={t('phones.more_settings')} level={3} bind:open={more}>
			<div class="more">
				<Field label={t('sites.sip_port')} error={form.errors.port} width="short">
					{#snippet children(f)}<Input
							{...f}
							inputmode="numeric"
							maxlength={5}
							bind:value={form.values.port}
						/>{/snippet}
				</Field>
				<Field label={t('lines.max_calls')} error={form.errors.calls} width="short">
					{#snippet children(f)}<Input
							{...f}
							inputmode="numeric"
							maxlength={2}
							bind:value={form.values.calls}
						/>{/snippet}
				</Field>
			</div>
		</Disclosure>
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}>{t('sites.save')}</Button>
	{/snippet}
</Sheet>

<style>
	.intro {
		margin: 0 0 var(--space-4);
	}
	.more {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
</style>
