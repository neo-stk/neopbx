<script lang="ts">
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { can } from '#lib/state/session.svelte.ts';
	import MeetingsPage from '../../../phone/meetings/MeetingsPage.svelte';
</script>

{#if can('meeting.edit')}<MeetingsPage />{:else}<NoAccess />{/if}
