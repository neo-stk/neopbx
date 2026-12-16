import 'package:flutter/foundation.dart';

/// Every text the car screens show. The phone app reads them from the
/// product's language files (`mobile.car.<key>`, 26 languages) and hands them
/// over as [CarStrings]; English and German are inline for the package's own
/// tests and example.
enum CarText {
  appName('app_name', 'NeoPBX', 'NeoPBX'),
  favourites('favourites', 'Favourites', 'Favoriten'),
  recent('recent', 'Recent', 'Letzte'),
  voicemail('voicemail', 'Voicemail', 'Mailbox'),
  more('more', 'More', 'Mehr'),
  team('team', 'Team', 'Team'),
  contacts('contacts', 'Contacts', 'Kontakte'),
  meetings('meetings', 'Meetings and rooms', 'Meetings und Räume'),
  status('status', 'Status', 'Status'),
  queues('queues', 'Queues', 'Warteschlangen'),
  phoneSystem('phone_system', 'Phone system', 'Telefonanlage'),
  missed('missed', 'Missed', 'Verpasst'),
  incoming('incoming', 'Incoming', 'Eingehend'),
  outgoing('outgoing', 'Outgoing', 'Ausgehend'),
  otherCalls('other_calls', 'Other calls', 'Andere Anrufe'),
  today('today', 'Today', 'Heute'),
  rooms('rooms', 'Conference rooms', 'Konferenzräume'),
  discordChannels('discord_channels', 'Discord channels', 'Discord-Kanäle'),
  noFavourites('no_favourites', 'No favourites yet', 'Noch keine Favoriten'),
  noCalls('no_calls', 'No calls yet', 'Noch keine Anrufe'),
  noVoicemail('no_voicemail', 'No voicemail', 'Keine Nachrichten'),
  noColleagues('no_colleagues', 'No colleagues', 'Keine Kollegen'),
  noContacts('no_contacts', 'No contacts', 'Keine Kontakte'),
  noMeetings('no_meetings', 'No meetings today', 'Heute keine Meetings'),
  noQueues('no_queues', 'You are in no queue', 'Du bist in keiner Warteschlange'),
  noNumber('no_number', 'No number', 'Keine Nummer'),
  available('available', 'Free', 'Frei'),
  onCall('on_call', 'On a call', 'Im Gespräch'),
  ringing('ringing', 'Ringing', 'Klingelt'),
  away('away', 'Away', 'Abwesend'),
  doNotDisturb('do_not_disturb', 'Do not disturb', 'Nicht stören'),
  offline('offline', 'Offline', 'Offline'),
  newMessage('new_message', 'New', 'Neu'),
  play('play', 'Play', 'Abspielen'),
  stop('stop', 'Stop', 'Stopp'),
  callBack('call_back', 'Call back', 'Zurückrufen'),
  call('call', 'Call', 'Anrufen'),
  markHeard('mark_heard', 'Mark as heard', 'Als gehört markieren'),
  markNew('mark_new', 'Mark as new', 'Als neu markieren'),
  delete('delete', 'Delete', 'Löschen'),
  incomingCall('incoming_call', 'Incoming call', 'Eingehender Anruf'),
  calling('calling', 'Calling', 'Wählt'),
  talking('talking', 'In a call', 'Im Gespräch'),
  onHold('on_hold', 'On hold', 'Gehalten'),
  reconnecting('reconnecting', 'Reconnecting', 'Verbindet neu'),
  muted('muted', 'Muted', 'Stummgeschaltet'),
  calledLine('called_line', 'Called {line}', 'Anruf für {line}'),
  heldCall('held_call', '{name}, on hold', '{name}, gehalten'),
  answer('answer', 'Answer', 'Annehmen'),
  decline('decline', 'Decline', 'Ablehnen'),
  hangUp('hang_up', 'Hang up', 'Auflegen'),
  fax('fax', 'Fax', 'Fax'),
  mute('mute', 'Mute', 'Stummschalten'),
  unmute('unmute', 'Unmute', 'Stummschaltung aus'),
  hold('hold', 'Hold', 'Halten'),
  resume('resume', 'Resume', 'Fortsetzen'),
  swap('swap', 'Swap', 'Wechseln'),
  transfer('transfer', 'Transfer', 'Weiterleiten'),
  addPerson('add_person', 'Add someone', 'Jemanden hinzufügen'),
  transferTo('transfer_to', 'Transfer to', 'Weiterleiten an'),
  addTo('add_to', 'Add to the call', 'Zum Anruf hinzufügen'),
  startsAt('starts_at', 'Starts at {time}', 'Beginnt um {time}'),
  runningNow('running_now', 'Running now', 'Läuft gerade'),
  yourRoom('your_room', 'Your room', 'Dein Raum'),
  peopleInRoom('people_in_room', '{count} in the room', '{count} im Raum'),
  emptyRoom('empty_room', 'Nobody in the room', 'Niemand im Raum'),
  needsPin('needs_pin', 'Needs a PIN', 'Braucht eine PIN'),
  notByPhone('not_by_phone', 'Not by phone', 'Nicht per Telefon'),
  noPhoneOnline('no_phone_online', 'No phone online', 'Kein Telefon online'),
  meetingLocked('meeting_locked', 'Locked', 'Gesperrt'),
  loggedIn('logged_in', 'Logged in', 'Angemeldet'),
  loggedOut('logged_out', 'Logged out', 'Abgemeldet'),
  waiting('waiting', '{count} waiting', '{count} warten'),
  inUse('in_use', 'In use', 'In Benutzung'),
  lockedTitle('locked_title', 'NeoPBX is locked', 'NeoPBX ist gesperrt'),
  lockedText('locked_text', 'Unlock NeoPBX when you are parked.', 'Entsperre NeoPBX, wenn du parkst.'),
  signedOutTitle('signed_out_title', 'Not signed in', 'Nicht angemeldet'),
  signedOutText(
    'signed_out_text',
    'Sign in to NeoPBX when you are parked.',
    'Melde dich bei NeoPBX an, wenn du parkst.',
  ),
  offlineText(
    'offline_text',
    'No network. NeoPBX connects again by itself.',
    'Kein Netz. NeoPBX verbindet sich von selbst wieder.',
  ),
  unreachableText(
    'unreachable_text',
    'The phone system does not answer. NeoPBX tries again by itself.',
    'Die Telefonanlage antwortet nicht. NeoPBX versucht es von selbst wieder.',
  ),
  microphoneText(
    'microphone_text',
    'NeoPBX may not use the microphone. Allow it in the settings when you are parked.',
    'NeoPBX darf das Mikrofon nicht nutzen. Erlaube es in den Einstellungen, wenn du parkst.',
  );

  const CarText(this.key, this.english, this.german);

  /// The key under `mobile.car` in the product's language files.
  final String key;
  final String english;
  final String german;

  /// The full key in the language files.
  String get productKey => 'mobile.car.$key';
}

/// The texts of one language.
@immutable
class CarStrings {
  CarStrings(Map<CarText, String> texts) : _texts = Map.unmodifiable(texts);

  final Map<CarText, String> _texts;

  static final CarStrings english = CarStrings({for (final t in CarText.values) t: t.english});
  static final CarStrings german = CarStrings({for (final t in CarText.values) t: t.german});

  /// English or German, English for the other 24 languages; the phone app
  /// passes the full set from its language files.
  static CarStrings builtIn(String languageCode) => languageCode.toLowerCase().startsWith('de') ? german : english;

  /// The text; English when the set lacks it.
  String operator [](CarText text) {
    final value = _texts[text]?.trim();
    return (value == null || value.isEmpty) ? text.english : value;
  }

  /// The text with `{name}` placeholders filled in.
  String format(CarText text, Map<String, Object> values) {
    var out = this[text];
    values.forEach((k, v) => out = out.replaceAll('{$k}', '$v'));
    return out;
  }

  @override
  bool operator ==(Object other) => other is CarStrings && mapEquals(other._texts, _texts);

  @override
  int get hashCode => Object.hashAll(CarText.values.map((t) => _texts[t]));
}
