import 'dart:convert';

/// Info.plist's keys and the product's texts for them (`mobile.desktop`).
const macQuestions = {
  'NSMicrophoneUsageDescription': 'mac_microphone',
  'NSLocalNetworkUsageDescription': 'mac_network',
};

/// The InfoPlist.strings of each of [languages] (code to the text of its JSON
/// file), by their place in the app's Resources.
Map<String, String> macTexts(Map<String, String> languages) => {
  for (final e in languages.entries) '${_folder(e.key)}.lproj/InfoPlist.strings': _strings(e.key, e.value),
};

/// Apple's name of a language where it is another than the product's.
String _folder(String code) => switch (code) {
  'zh' => 'zh-Hans',
  'zh-TW' => 'zh-Hant',
  _ => code,
};

String _strings(String code, String json) {
  final mobile = (jsonDecode(json) as Map<String, Object?>)['mobile'] as Map<String, Object?>?;
  final texts = mobile?['desktop'] as Map<String, Object?>?;
  final out = StringBuffer();
  for (final e in macQuestions.entries) {
    final text = texts?[e.value];
    if (text is! String || text.trim().isEmpty) throw FormatException('$code.json lacks mobile.desktop.${e.value}');
    out.writeln('"${e.key}" = "${text.replaceAll(r'\', r'\\').replaceAll('"', r'\"')}";');
  }
  return out.toString();
}
