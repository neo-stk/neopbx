// Keeps the app able to read the answers of the last released server. An app
// can be newer than its server, so a member that came after the release may
// be missing from an answer; tool/older_servers.json says what the app reads
// instead, and the API client is generated with it.
//
//   dart run tool/older_servers.dart            add the members that are not listed yet
//   dart run tool/older_servers.dart --check    fail when there are any (CI)
import 'dart:convert';
import 'dart:io';

import 'src/api_gen.dart';
import 'src/paths.dart';

void main(List<String> args) {
  final tag = lastRelease(_git(['ls-remote', '--tags', '--refs', 'origin', 'v*']));
  if (tag == null) {
    stderr.writeln('No release tag at origin to compare with.');
    exitCode = 1;
    return;
  }
  final path = '$tag:${openApiPath.replaceFirst('../../', '')}';
  if (Process.runSync('git', ['cat-file', '-e', path]).exitCode != 0) {
    _git(['fetch', '--quiet', '--no-tags', '--depth=1', 'origin', '+refs/tags/$tag:refs/tags/$tag']);
  }

  // The routes the app calls: any name in its code that is an operation
  final names = <String>{
    for (final file in Directory('lib').listSync(recursive: true).whereType<File>())
      if (file.path.endsWith('.dart') && !file.path.endsWith('.g.dart'))
        for (final m in RegExp(r'\.(\w+)').allMatches(file.readAsStringSync())) m[1]!,
  };
  final lacked = membersOlderServersLack(File(openApiPath).readAsStringSync(), _git(['show', path]), names.contains);
  final file = File(olderServersPath);
  final listed = readOlderServers(file.readAsStringSync());
  final missing = {
    for (final MapEntry(:key, :value) in lacked.entries)
      if (!listed.containsKey(key)) key: value,
  };
  if (missing.isEmpty) {
    stdout.writeln('The app reads every answer of $tag (${lacked.length} members it does not send are listed).');
    return;
  }
  if (args.contains('--check')) {
    stderr.writeln(
      'A server of $tag does not send these required members, and an app newer than its server would lose the '
      'whole answer:\n${missing.keys.map((m) => '  $m').join('\n')}\n'
      'Run `dart run tool/older_servers.dart` in apps/mobile and look at the value it writes for each into '
      '$olderServersPath: null makes the member nullable in the app.',
    );
    exitCode = 1;
    return;
  }
  final all = {...listed, ...missing};
  final members = {for (final key in all.keys.toList()..sort()) key: all[key]};
  file.writeAsStringSync('${const JsonEncoder.withIndent('  ').convert({'members': members})}\n');
  stdout.writeln('Added to $olderServersPath, look at the values:\n${missing.keys.map((m) => '  $m').join('\n')}');
}

/// The highest version in [refs], the output of `git ls-remote --tags`, without pre-releases.
String? lastRelease(String refs) {
  (int, int, int)? best;
  for (final m in RegExp(r'refs/tags/v(\d+)\.(\d+)\.(\d+)$', multiLine: true).allMatches(refs)) {
    final v = (int.parse(m[1]!), int.parse(m[2]!), int.parse(m[3]!));
    if (best == null || _after(v, best)) best = v;
  }
  return best == null ? null : 'v${best.$1}.${best.$2}.${best.$3}';
}

bool _after((int, int, int) a, (int, int, int) b) =>
    a.$1 != b.$1 ? a.$1 > b.$1 : (a.$2 != b.$2 ? a.$2 > b.$2 : a.$3 > b.$3);

String _git(List<String> args) {
  final result = Process.runSync('git', args, stdoutEncoding: utf8, stderrEncoding: utf8);
  if (result.exitCode != 0) throw ProcessException('git', args, '${result.stderr}', result.exitCode);
  return result.stdout as String;
}
