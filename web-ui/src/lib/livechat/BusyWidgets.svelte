<!--
  One line per live chat widget that holds as many chats nobody answered as
  it may, above the chat list of those who see its chats: "Website: 20
  visitors are waiting. New visitors are asked to try later." Who may block
  in the widget's department gets Block waiting visitors…, which blocks the
  addresses of those chats at once (BlockWaitingDialog, #1069). It asks the
  server again every half minute while the list is open, and whenever the
  list's `version` changes. stepUpHost is false on a page that has its own
  StepUpHost.
-->
<script lang="ts">
	import { listBusyWidgets, type BlockedWaiting, type BusyWidget } from '#lib/api/livechat.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import Button from '#lib/ui/Button.svelte';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import BlockWaitingDialog from './BlockWaitingDialog.svelte';

	interface Props {
		/** Changes when the list changed, so the lines are asked for again */
		version?: unknown;
		/** Called after a block, so the page can load what changed */
		onblocked?: () => void;
		stepUpHost?: boolean;
		class?: string;
	}

	let { version, onblocked, stepUpHost = true, class: klass = '' }: Props = $props();

	let busy = $state.raw<BusyWidget[]>([]);
	let blocking = $state<BusyWidget | null>(null);

	async function load(signal?: AbortSignal) {
		try {
			busy = (await listBusyWidgets(signal)).items;
		} catch {
			// A line that cannot be loaded is left out; the list still works.
		}
	}

	function blocked(r: BlockedWaiting) {
		blocking = null;
		toast.success(
			r.blocked
				? tn('live_chat.block_waiting_done_one', 'live_chat.block_waiting_done_other', r.blocked)
				: t('live_chat.block_waiting_none')
		);
		void load();
		onblocked?.();
	}

	$effect(() => {
		void version;
		const ac = new AbortController();
		void load(ac.signal);
		const timer = setInterval(() => void load(ac.signal), 30_000);
		return () => {
			ac.abort();
			clearInterval(timer);
		};
	});
</script>

{#each busy as b (b.widget_id)}
	<p class="busy-widget {klass}" role="status">
		{t('chat.web_busy', { widget: b.widget_name, count: formatNumber(b.waiting) })}
		{#if b.can_block}
			<Button variant="link" class="block-waiting" onclick={() => (blocking = b)}
				>{t('live_chat.block_waiting_menu')}</Button
			>
		{/if}
	</p>
{/each}

{#if blocking}
	<BlockWaitingDialog widget={blocking} onclose={() => (blocking = null)} ondone={blocked} />
{/if}
{#if stepUpHost && busy.some((b) => b.can_block)}
	<StepUpHost />
{/if}

<style>
	.busy-widget {
		margin: 0;
		padding: var(--space-2, 8px) 0;
		color: var(--text-muted, inherit);
		font-size: var(--text-sm, 0.875rem);
	}
</style>
