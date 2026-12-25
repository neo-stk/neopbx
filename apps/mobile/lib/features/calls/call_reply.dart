import '../../core/api/generated/neopbx_api.g.dart' as api;
import '../chat/chat_repository.dart' show colleagueAccountId;
import 'call_state.dart';

/// Sends [text] as a chat message to the colleague whose call rings here, and says whether it went
/// out. It goes only to the direct chat with the account behind the caller's extension, as the
/// server names that extension: a number an outside caller shows proves nobody.
Future<bool> sendReplyToCaller(api.NeoPbxApi client, CallParty party, String text) async {
  final number = party.number.trim();
  if (number.isEmpty) return false;
  final ringing = (await client.listMyLiveCalls(limit: 20)).items
      .where((c) => c.deviceId.isEmpty && !c.emergency && (c.remote.number == number || c.remote.extension == number));
  final callers = {for (final c in ringing) c.remote.extensionId};
  if (callers.length != 1 || callers.single.isEmpty) return false;
  final account = await colleagueAccountId(client, extensionId: callers.single, search: ringing.first.remote.extension);
  if (account == null) return false;
  final chat = await client.createChatConversation(
    body: api.CreateChatConversationBody(kind: 'direct', accountId: account),
  );
  await client.sendChatMessage(
    id: chat.id,
    body: api.SendChatMessageBody(body: text),
  );
  return true;
}
