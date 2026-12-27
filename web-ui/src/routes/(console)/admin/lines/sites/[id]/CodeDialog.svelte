<!--
  A new pairing code for a site's gateway, with the line that installs and
  pairs the gateway and the line that pairs one already installed. The
  code lets a machine into the server once, so the dialog says how long it
  works and to keep it to the person who sets the gateway up.
-->
<script lang="ts">
	import type { SiteCode } from '#lib/api/sites.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CodeBlock from '#lib/ui/CodeBlock.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Time from '#lib/ui/Time.svelte';
	import ValueField from '#lib/ui/ValueField.svelte';

	let {
		code,
		name,
		ownLine = false,
		onclose
	}: {
		code: SiteCode;
		name: string;
		/** The site has a line of its own for emergency calls */
		ownLine?: boolean;
		onclose: () => void;
	} = $props();
</script>

<Dialog class="site-code-dialog" size="large" title={t('sites.code_title', { name })} {onclose}>
	<div class="code">
		<Notice tone="warning" role="status" message={t('sites.code_secret')} />
		<ValueField value={code.code} label={t('sites.code_label')} />
		<p class="note">{t('sites.code_until')} <Time value={code.expires_at} relative={false} /></p>
		<CodeBlock code={code.install_command} title={t('sites.install_label')} />
		<CodeBlock code={code.pair_command} title={t('sites.pair_label')} />
		<p class="down">{ownLine ? t('sites.gateway_down_own_line') : t('sites.gateway_down_calls')}</p>
	</div>
	{#snippet footer()}
		<Button variant="primary" onclick={onclose}>{t('common.close')}</Button>
	{/snippet}
</Dialog>

<style>
	.code {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		min-width: 0;
	}
	.down {
		margin: 0;
	}
	.note {
		margin: 0;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
