<!--
  Add or change an address feed (POST and PATCH /api/security/feeds): its
  name, the https address of the list, how often it is fetched again and
  whether it is used. An enabled new feed, and a changed address, is
  fetched at once; the sheet then says how many networks it took or why
  the fetch failed.
-->
<script lang="ts">
	import {
		createSecurityFeed,
		updateSecurityFeed,
		type SecurityFeed,
		type SecurityFeedAnswer
	} from '#lib/api/security.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';

	let {
		feed = null,
		onclose,
		onsaved
	}: { feed?: SecurityFeed | null; onclose: () => void; onsaved: (a: SecurityFeedAnswer) => void } = $props();

	/** The longest wait between fetches the server takes, a week */
	const MAX_HOURS = 168;

	// The sheet edits a copy; it opens anew for each feed
	// svelte-ignore state_referenced_locally
	let name = $state(feed?.name ?? '');
	// svelte-ignore state_referenced_locally
	let url = $state(feed?.url ?? '');
	// svelte-ignore state_referenced_locally
	let hours = $state<number | null>(Math.max(1, Math.round((feed?.refresh_seconds ?? 21600) / 3600)));
	// svelte-ignore state_referenced_locally
	let enabled = $state(feed?.enabled ?? true);
	let busy = $state(false);
	let message = $state('');

	async function save() {
		message = '';
		if (!name.trim() || !url.trim()) {
			message = t('security.feed_required');
			return;
		}
		if (hours === null || !Number.isInteger(hours) || hours < 1 || hours > MAX_HOURS) {
			message = t('settings.call_flow_limits.invalid', { max: formatNumber(MAX_HOURS) });
			return;
		}
		busy = true;
		const body = {
			name: name.trim(),
			url: url.trim(),
			enabled,
			refresh_seconds: hours * 3600
		};
		try {
			const current = feed;
			const answer = await withStepUp(() =>
				current ? updateSecurityFeed(current.id, body) : createSecurityFeed(body)
			);
			onsaved(answer);
		} catch (err) {
			message = failureText(err, t('security.feed_save_failed')) ?? '';
		} finally {
			busy = false;
		}
	}
</script>

<Sheet
	open
	title={feed ? t('security.feed_edit_title') : t('security.feed_sheet_title')}
	{onclose}
	beforeclose={() => !busy}
>
	<form
		class="feed-form"
		onsubmit={(e) => {
			e.preventDefault();
			void save();
		}}
	>
		<Field label={t('security.feed_name')} required>
			{#snippet children(f)}<Input
					id={f.id}
					describedby={f.describedby}
					bind:value={name}
					maxlength={100}
					width="medium"
				/>{/snippet}
		</Field>
		<Field label={t('security.feed_url')} hint={t('security.feed_url_hint')} required>
			{#snippet children(f)}
				<Input
					id={f.id}
					describedby={f.describedby}
					bind:value={url}
					type="url"
					inputmode="url"
					autocomplete="off"
				/>
			{/snippet}
		</Field>
		<Field label={t('security.feed_refresh')} hint={t('security.feed_refresh_hint')}>
			{#snippet children(f)}
				<Input
					id={f.id}
					describedby={f.describedby}
					type="number"
					min={1}
					max={MAX_HOURS}
					width="short"
					bind:value={hours}
				/>
			{/snippet}
		</Field>
		<Switch
			label={t('security.feed_enabled')}
			hint={t('security.feed_enabled_hint')}
			bind:checked={enabled}
		/>
		<FormStatus {message} tone="error" />
	</form>
	{#snippet footer()}
		<Button onclick={onclose} disabled={busy}>{t('common.cancel')}</Button>
		<Button variant="primary" {busy} onclick={() => void save()}>{t('security.save')}</Button>
	{/snippet}
</Sheet>

<style>
	.feed-form {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
</style>
