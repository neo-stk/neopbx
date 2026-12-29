/**
 * The sheet of a Discord channel when what the bot sees cannot be loaded: it
 * says so, and never that the bot is on no server.
 */
import { render, screen } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';
import { ApiError } from '../../../src/lib/api/client.ts';
import * as discord from '../../../src/lib/api/discord.ts';
import ChannelSheet from '../../../src/routes/(console)/admin/messaging/discord/ChannelSheet.svelte';

vi.mock('../../../src/lib/api/discord.ts', { spy: true });
const server = { id: '20', bot_id: '1', name: 'Fernhill', bot_name: 'Reception' } as discord.DiscordServer;
const open = () =>
	render(ChannelSheet, { channel: null, departments: [], onclose: () => {}, onsaved: () => {} });
const refused = () => new ApiError('Discord does not answer.', 502, { code: 'discord_unreachable' });

afterEach(() => vi.clearAllMocks());

test('a failed load of the servers is said, not that there are none', async () => {
	vi.mocked(discord.listServers).mockRejectedValue(refused());
	open();
	expect(await screen.findByText('Discord does not answer.')).toBeTruthy();
	expect(screen.queryByText(/not_allowed_server_named|no_servers_hint|not in any Discord server/)).toBeNull();
});

test('a failed load of the voice channels is said', async () => {
	vi.mocked(discord.listServers).mockResolvedValue([server]);
	vi.mocked(discord.listRoles).mockResolvedValue([]);
	vi.mocked(discord.listVoiceChannels).mockRejectedValue(refused());
	open();
	expect(await screen.findByText('Discord does not answer.')).toBeTruthy();
});
