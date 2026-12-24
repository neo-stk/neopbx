// Turns neopbx-server/openapi/openapi.json into a typed Dart client:
// one class per schema with fromJson and toJson, and one method per
// operation on NeoPbxApi.
//
// The output is not in git: tool/gen_api.dart writes it, and
// hook/build.dart before every flutter test.
import 'dart:convert';

/// The Dart source for [source], the text of openapi.json. [olderServers] is the text of
/// tool/older_servers.json: the members of answers that a released server does not send, each with
/// what the app reads in their place.
String generateApi(String source, String olderServers) => _ApiGenerator(source, readOlderServers(olderServers)).run();

/// The members of tool/older_servers.json, `Class.member` with its value.
Map<String, Object?> readOlderServers(String text) =>
    (jsonDecode(text) as Map<String, Object?>)['members']! as Map<String, Object?>;

/// The required members that [source] has in the answers of [operations] and [release], the
/// openapi.json of a released server, does not promise: `Class.member` with the value that stands
/// for "none" of its type, null where there is none.
Map<String, Object?> membersOlderServersLack(String source, String release, bool Function(String id) operations) =>
    _ApiGenerator(source).lackedBy(_ApiGenerator(release), operations);

const _reserved = {
  'assert',
  'break',
  'case',
  'catch',
  'class',
  'const',
  'continue',
  'default',
  'do',
  'else', //
  'enum',
  'extends',
  'false',
  'final',
  'finally',
  'for',
  'if',
  'in',
  'is',
  'new',
  'null', //
  'rethrow',
  'return',
  'super',
  'switch',
  'this',
  'throw',
  'true',
  'try',
  'var',
  'void', //
  'while',
  'with',
  'hashCode',
  'runtimeType',
  'toString',
  'noSuchMethod',
  'toJson',
  'fromJson', //
  'operator',
  'get',
  'set',
  'late',
  'required',
  'covariant',
  'dynamic',
  'external',
  'factory', //
  'Function',
  'import',
  'library',
  'part',
  'static',
  'typedef',
  'async',
  'await',
  'yield', //
};

/// A Dart type and how to read it from JSON and write it back.
class _Type {
  const _Type(this.name, this.decode, this.encode, {this.nullable = false});

  /// The type without the question mark.
  final String name;

  /// An expression that reads the non-null value [v] (an Object?).
  final String Function(String v) decode;

  /// An expression that writes the non-null value [v].
  final String Function(String v) encode;
  final bool nullable;

  _Type asNullable() => _Type(name, decode, encode, nullable: true);

  String get declared => nullable || name == 'Object?' ? (name.endsWith('?') ? name : '$name?') : name;

  bool get isObject => name == 'Object?';

  String read(String v) {
    if (isObject) return v;
    if (nullable) return '$v == null ? null : ${decode(v)}';
    return decode(v);
  }

  /// [local] values are promoted after the null check and take no `!`.
  String write(String v, {bool local = false}) {
    if (isObject) return v;
    if (nullable) {
      if (encode(v) == v) return v;
      return '$v == null ? null : ${encode(local ? v : '$v!')}';
    }
    return encode(v);
  }
}

final _string = _Type('String', (v) => '$v as String', (v) => v);
final _int = _Type('int', (v) => '($v as num).toInt()', (v) => v);
final _double = _Type('double', (v) => '($v as num).toDouble()', (v) => v);
final _bool = _Type('bool', (v) => '$v as bool', (v) => v);
final _object = _Type('Object?', (v) => v, (v) => v);
final _jsonMap = _Type('Map<String, Object?>', (v) => '$v as Map<String, Object?>', (v) => v);

class _Field {
  _Field(this.json, this.dart, this.type, this.doc, this.instead);

  final String json;
  final String dart;
  final _Type type;
  final String? doc;

  /// What is read when an older server leaves the member out.
  final String? instead;
}

class _ApiGenerator {
  _ApiGenerator(this.source, [this.olderServers = const {}]) : spec = jsonDecode(source) as Map<String, Object?>;

  final String source;

  /// Members a released server may leave out, `Class.member` with the value read instead.
  final Map<String, Object?> olderServers;
  final _applied = <String>{};
  final Map<String, Object?> spec;
  final _classes = <String, String>{};
  final _building = <String>{};

  Map<String, Object?> get _schemas =>
      (spec['components']! as Map<String, Object?>)['schemas']! as Map<String, Object?>;

  String run() {
    final out = StringBuffer()
      ..writeln('// Generated from neopbx-server/openapi/openapi.json by `dart run tool/gen_api.dart`')
      ..writeln('// and, before every flutter test, by hook/build.dart. Not in git; edits are lost.')
      ..writeln('// ignore_for_file: type=lint')
      ..writeln()
      ..writeln("import '../api_caller.dart';")
      ..writeln();

    // Every component schema that is an object becomes a class.
    for (final name in _schemas.keys) {
      final schema = _resolveAllOf(_schemas[name]! as Map<String, Object?>);
      if (_isObjectSchema(schema)) _classFor(name, schema);
    }

    final ops = StringBuffer();
    final paths = spec['paths']! as Map<String, Object?>;
    for (final entry in paths.entries) {
      final item = entry.value! as Map<String, Object?>;
      final shared = (item['parameters'] as List<Object?>?) ?? const [];
      for (final method in ['get', 'put', 'post', 'patch', 'delete', 'head']) {
        final op = item[method] as Map<String, Object?>?;
        if (op == null) continue;
        _operation(ops, entry.key, method.toUpperCase(), op, shared);
      }
    }

    out
      ..writeln('/// Every route of the NeoPBX HTTP API. Each method sends one request and')
      ..writeln('/// answers the `data` of the envelope, or throws an [ApiException].')
      ..writeln('class NeoPbxApi {')
      ..writeln('  NeoPbxApi(this._caller);')
      ..writeln()
      ..writeln('  final ApiCaller _caller;')
      ..write(ops)
      ..writeln('}')
      ..writeln();
    for (final c in _classes.values) {
      out
        ..write(c)
        ..writeln();
    }
    final stale = olderServers.keys.where((m) => !_applied.contains(m)).toList();
    if (stale.isNotEmpty) {
      throw StateError(
        'tool/older_servers.json names members openapi.json does not have or does not require: '
        '${stale.join(', ')}. Take them out.',
      );
    }
    return out.toString();
  }

  // ----------------------------------------------------------- older servers

  Map<String, Object?> lackedBy(_ApiGenerator old, bool Function(String id) operations) {
    final lacked = <String, Object?>{};
    final before = {for (final (id, op) in old._operations()) id: op};
    for (final (id, op) in _operations()) {
      final then = before[id];
      // A route the older server does not have answers 404, which is not read here
      if (then == null || !operations(id)) continue;
      final now = _dataSchema(op);
      final was = old._dataSchema(then);
      if (now != null && was != null) _compare(now, '${_pascal(id)}Data', old, was, lacked, {});
    }
    return lacked;
  }

  Iterable<(String, Map<String, Object?>)> _operations() sync* {
    for (final item in (spec['paths']! as Map<String, Object?>).values.cast<Map<String, Object?>>()) {
      for (final op in item.values) {
        if (op is Map<String, Object?> && op['operationId'] is String) yield (op['operationId']! as String, op);
      }
    }
  }

  /// [schema] behind its references and without the null of a `oneOf`, with the class name the
  /// client gives it.
  (Map<String, Object?>, String) _bare(Map<String, Object?> schema, String hint) {
    if (schema[r'$ref'] case final String ref) {
      return _bare(_schemas[_refName(ref)]! as Map<String, Object?>, _refName(ref));
    }
    for (final key in ['oneOf', 'anyOf']) {
      final real = (schema[key] as List<Object?>?)?.cast<Map<String, Object?>>().where((o) => o['type'] != 'null');
      if (real != null && real.length == 1) return _bare(real.single, hint);
    }
    return (_resolveAllOf(schema), hint);
  }

  void _compare(
    Map<String, Object?> schema,
    String hint,
    _ApiGenerator old,
    Map<String, Object?> oldSchema,
    Map<String, Object?> lacked,
    Set<(String, String)> seen,
  ) {
    final (now, name) = _bare(schema, hint);
    final (was, oldName) = old._bare(oldSchema, hint);
    if (now['items'] case final Map<String, Object?> items) {
      if (was['items'] case final Map<String, Object?> oldItems) {
        _compare(items, '${name}Item', old, oldItems, lacked, seen);
      }
      return;
    }
    if (!_isObjectSchema(now) || !seen.add((name, oldName))) return;
    final required = ((now['required'] as List<Object?>?) ?? const []).toSet();
    final oldRequired = ((was['required'] as List<Object?>?) ?? const []).toSet();
    final oldProps = (was['properties'] as Map<String, Object?>?) ?? const {};
    for (final MapEntry(key: member, :value) in (now['properties']! as Map<String, Object?>).entries) {
      final prop = value! as Map<String, Object?>;
      final before = oldProps[member] as Map<String, Object?>?;
      if (required.contains(member) && (before == null || !oldRequired.contains(member))) {
        final type = _typeOf(prop, '$name${_pascal(member)}');
        if (!type.nullable && !type.isObject) lacked['$name.$member'] = _noneOf(type, prop['enum'] as List<Object?>?);
      }
      if (before != null) _compare(prop, '$name${_pascal(member)}', old, before, lacked, seen);
    }
  }

  static Object? _noneOf(_Type type, List<Object?>? values) => switch (type.name) {
    _ when values != null && !values.contains('') => values.first,
    'bool' => false,
    'String' => '',
    'int' || 'double' => 0,
    final name when name.startsWith('List<') => const <Object?>[],
    _ => null,
  };

  /// The Dart literal of [value] from tool/older_servers.json for a member of [type].
  String _literal(String member, _Type type, Object? value) => switch (value) {
    bool() when type.name == 'bool' => '$value',
    int() when type.name == 'int' => '$value',
    num() when type.name == 'double' => '${value.toDouble()}',
    String() when type.name == 'String' =>
      "'${value.replaceAll(r'\', r'\\').replaceAll("'", r"\'").replaceAll(r'$', r'\$')}'",
    [] when type.name.startsWith('List<') => 'const []',
    _ => throw StateError('tool/older_servers.json: $member is a ${type.name}, not ${jsonEncode(value)}'),
  };

  // ---------------------------------------------------------------- schemas

  Map<String, Object?> _deref(Map<String, Object?> schema) {
    var s = schema;
    for (var i = 0; i < 10 && s.containsKey(r'$ref'); i++) {
      s = _schemas[_refName(s[r'$ref']! as String)]! as Map<String, Object?>;
    }
    return s;
  }

  String _refName(String ref) => ref.split('/').last;

  /// Merges allOf parts into one schema; the schema's own members win.
  Map<String, Object?> _resolveAllOf(Map<String, Object?> schema) {
    final parts = schema['allOf'] as List<Object?>?;
    if (parts == null) return schema;
    final props = <String, Object?>{};
    final required = <String>{};
    for (final part in parts) {
      final p = _resolveAllOf(_deref(part! as Map<String, Object?>));
      props.addAll((p['properties'] as Map<String, Object?>?) ?? const {});
      required.addAll(((p['required'] as List<Object?>?) ?? const []).cast<String>());
    }
    final own = (schema['properties'] as Map<String, Object?>?) ?? const {};
    for (final e in own.entries) {
      final base = props[e.key] as Map<String, Object?>?;
      final mine = e.value! as Map<String, Object?>;
      // A page's `items` names only its item type: keep the base's array.
      props[e.key] = base == null ? mine : {...base, ...mine};
    }
    required.addAll(((schema['required'] as List<Object?>?) ?? const []).cast<String>());
    return {...schema, 'type': 'object', 'properties': props, 'required': required.toList()}..remove('allOf');
  }

  bool _isObjectSchema(Map<String, Object?> s) => s['properties'] is Map && (s['properties']! as Map).isNotEmpty;

  /// A class name for an inline object that no other class has.
  String _uniqueName(String wanted) {
    var name = wanted;
    while (_classes.containsKey(name) || _building.contains(name) || _schemas.containsKey(name)) {
      name = '${name}Inline';
    }
    return name;
  }

  /// The Dart type of [schema]; [hint] names a class made for an inline object.
  _Type _typeOf(Map<String, Object?> schema, String hint) {
    if (schema.containsKey(r'$ref')) {
      final name = _refName(schema[r'$ref']! as String);
      final target = _resolveAllOf(_schemas[name]! as Map<String, Object?>);
      if (_isObjectSchema(target)) return _classType(_classFor(name, target));
      return _typeOf(target, name);
    }
    if (schema.containsKey('allOf')) {
      final merged = _resolveAllOf(schema);
      if (_isObjectSchema(merged)) return _classType(_inlineClass(hint, merged));
    }
    for (final key in ['oneOf', 'anyOf']) {
      final options = schema[key] as List<Object?>?;
      if (options == null) continue;
      final real = options.cast<Map<String, Object?>>().where((o) => o['type'] != 'null').toList();
      final hasNull = real.length < options.length;
      if (real.length == 1) {
        final t = _typeOf(real.single, hint);
        return hasNull ? t.asNullable() : t;
      }
      return _object;
    }
    var type = schema['type'];
    var nullable = false;
    if (type is List) {
      final types = type.cast<String>().where((t) => t != 'null').toList();
      nullable = types.length < type.length;
      type = types.length == 1 ? types.single : null;
      if (type == null) return _object;
    }
    if (type == null) {
      if (schema['const'] is bool) type = 'boolean';
      if (schema['const'] is String) type = 'string';
      if (schema['const'] is num) type = 'number';
      final values = schema['enum'] as List<Object?>?;
      if (values != null && values.every((v) => v is String)) type = 'string';
      if (schema.containsKey('items')) type = 'array';
      if (schema.containsKey('properties')) type = 'object';
    }
    _Type t;
    switch (type) {
      case 'string':
        t = _string;
      case 'integer':
        t = _int;
      case 'number':
        t = _double;
      case 'boolean':
        t = _bool;
      case 'array':
        final items = schema['items'];
        final item = items is Map<String, Object?> ? _typeOf(items, '${hint}Item') : _object;
        t = _Type(
          'List<${item.declared}>',
          (v) => '($v as List<Object?>).map((e) => ${item.read('e')}).toList()',
          (v) => '$v.map((e) => ${item.write('e')}).toList()',
        );
      case 'object':
        t = _isObjectSchema(schema) ? _classType(_inlineClass(hint, schema)) : _jsonMap;
      default:
        t = _object;
    }
    return nullable ? t.asNullable() : t;
  }

  _Type _classType(String name) =>
      _Type(name, (v) => '$name.fromJson($v as Map<String, Object?>)', (v) => '$v.toJson()');

  String _inlineClass(String hint, Map<String, Object?> schema) {
    final name = _uniqueName(hint);
    return _classFor(name, schema, inline: true);
  }

  String _classFor(String name, Map<String, Object?> schema, {bool inline = false}) {
    if (_classes.containsKey(name) || _building.contains(name)) return name;
    _building.add(name);
    final props = (schema['properties'] as Map<String, Object?>?) ?? const {};
    final required = ((schema['required'] as List<Object?>?) ?? const []).cast<String>().toSet();
    final fields = <_Field>[];
    final used = <String>{};
    for (final e in props.entries) {
      final ps = e.value! as Map<String, Object?>;
      var t = _typeOf(ps, '$name${_pascal(e.key)}');
      if (!required.contains(e.key)) t = t.asNullable();
      final member = '$name.${e.key}';
      String? instead;
      if (olderServers.containsKey(member) && !t.nullable && !t.isObject) {
        _applied.add(member);
        final value = olderServers[member];
        if (value == null) {
          t = t.asNullable();
        } else {
          instead = _literal(member, t, value);
        }
      }
      var dart = _identifier(e.key);
      while (!used.add(dart)) {
        dart = '${dart}2';
      }
      fields.add(_Field(e.key, dart, t, _doc(ps['description'] ?? _deref(ps)['description']), instead));
    }
    final out = StringBuffer();
    final doc = _doc(schema['description']);
    if (doc != null) out.writeln('/// $doc');
    out
      ..writeln('class $name {')
      ..writeln('  const $name(${fields.isEmpty ? '' : '{'}');
    for (final f in fields) {
      out.writeln('    ${f.type.nullable || f.type.isObject ? '' : 'required '}this.${f.dart},');
    }
    out
      ..writeln('  ${fields.isEmpty ? '' : '}'});')
      ..writeln()
      ..writeln('  factory $name.fromJson(Map<String, Object?> json) => $name(');
    for (final f in fields) {
      final value = "json['${f.json}']";
      final read = f.type.read(value);
      out.writeln('    ${f.dart}: ${f.instead == null ? read : '$value == null ? ${f.instead} : $read'},');
    }
    out
      ..writeln('  );')
      ..writeln();
    for (final f in fields) {
      if (f.doc != null) out.writeln('  /// ${f.doc}');
      out.writeln('  final ${f.type.declared} ${f.dart};');
    }
    out
      ..writeln()
      ..writeln('  Map<String, Object?> toJson() => {');
    for (final f in fields) {
      if (f.type.nullable || f.type.isObject) {
        out.writeln("    if (${f.dart} != null) '${f.json}': ${f.type.write(f.dart)},");
      } else {
        out.writeln("    '${f.json}': ${f.type.write(f.dart)},");
      }
    }
    out
      ..writeln('  };')
      ..writeln('}');
    _building.remove(name);
    _classes[name] = out.toString();
    return name;
  }

  // ------------------------------------------------------------- operations

  void _operation(StringBuffer out, String path, String method, Map<String, Object?> op, List<Object?> shared) {
    final id = op['operationId']! as String;
    final params = <Map<String, Object?>>[];
    for (final p in [...shared, ...((op['parameters'] as List<Object?>?) ?? const [])]) {
      params.add(_deref(p! as Map<String, Object?>));
    }
    final args = <String>[];
    final pathParts = <String, String>{};
    final query = <String, (String, _Type, bool)>{};
    final headers = <String, String>{};
    final usedArgs = <String>{};
    for (final p in params) {
      final where = p['in'];
      // A required header (DPoP, the app version, the SIP password) is the
      // transport's or the feature's own; an optional one (If-Match) is the
      // route's choice and becomes an argument
      final optionalHeader = where == 'header' && p['required'] != true;
      if (where != 'path' && where != 'query' && !optionalHeader) continue;
      final name = p['name']! as String;
      var dart = _identifier(name);
      while (!usedArgs.add(dart)) {
        dart = '${dart}2';
      }
      if (optionalHeader) {
        args.add('String? $dart');
        headers[name] = dart;
        continue;
      }
      final schema = (p['schema'] as Map<String, Object?>?) ?? const {'type': 'string'};
      final t = where == 'path' ? _string : _queryType(schema);
      final required = where == 'path' || p['required'] == true;
      args.add('${required ? 'required ' : ''}${t.name}${required ? '' : '?'} $dart');
      if (where == 'path') {
        pathParts[name] = dart;
      } else {
        query[name] = (dart, t, required);
      }
    }

    String? bodyArg;
    String bodyExpr = 'null';
    var rawBody = false;
    final body = op['requestBody'] as Map<String, Object?>?;
    if (body != null) {
      final content = (body['content'] as Map<String, Object?>?) ?? const {};
      final required = body['required'] == true;
      final jsonSchema = (content['application/json'] as Map<String, Object?>?)?['schema'] as Map<String, Object?>?;
      if (jsonSchema != null) {
        final t = _typeOf(jsonSchema, '${_pascal(id)}Body');
        bodyArg =
            '${required ? 'required ' : ''}${t.name == 'Object?' ? 'Object?' : '${t.name}${required ? '' : '?'}'} body';
        bodyExpr = required || t.isObject ? t.write('body', local: true) : t.asNullable().write('body', local: true);
      } else {
        rawBody = true;
        bodyArg = '${required ? 'required ' : ''}ApiBody${required ? '' : '?'} body';
        bodyExpr = 'body';
      }
    }
    if (bodyArg != null) args.add(bodyArg);

    final result = _resultOf(id, op);
    final doc = _doc(op['summary']);
    out.writeln();
    if (doc != null) out.writeln('  /// $doc');
    out.writeln('  ///');
    out.writeln('  /// `$method $path`');
    final signature = args.isEmpty ? '' : '{${args.join(', ')}}';
    final pathExpr = path.replaceAllMapped(RegExp(r'\{([^}]+)\}'), (m) {
      final dart = pathParts[m[1]!];
      return dart == null ? m[0]! : '\${Uri.encodeComponent($dart)}';
    });
    final queryExpr = query.isEmpty
        ? ''
        : ', query: {${query.entries.map((e) => e.value.$3 ? "'${e.key}': ${_queryString(e.value.$1, e.value.$2, '')}" : "if (${e.value.$1} != null) '${e.key}': ${_queryString(e.value.$1, e.value.$2, '')}").join(', ')}}';
    final bodyPart = body == null ? '' : ', body: $bodyExpr';
    final headersPart = headers.isEmpty
        ? ''
        : ', headers: {${headers.entries.map((e) => "if (${e.value} != null) '${e.key}': ${e.value}").join(', ')}}';
    if (result == null && headers.isNotEmpty) {
      throw StateError('$id: a header argument on a route that does not answer JSON');
    }
    if (result == null) {
      final rawPart = body == null ? '' : (rawBody ? bodyPart : ', body: ApiBody.json($bodyExpr)');
      out.writeln("  Future<ApiResponse> $id($signature) => _caller.raw('$method', '$pathExpr'$queryExpr$rawPart);");
    } else if (result.name == 'void') {
      out
        ..writeln('  Future<void> $id($signature) async {')
        ..writeln(
          "    await _caller.json('$method', '$pathExpr'$queryExpr$bodyPart${rawBody ? ', raw: true' : ''}$headersPart);",
        )
        ..writeln('  }');
    } else {
      out
        ..writeln('  Future<${result.declared}> $id($signature) async {')
        ..writeln(
          "    final data = await _caller.json('$method', '$pathExpr'$queryExpr$bodyPart${rawBody ? ', raw: true' : ''}$headersPart);",
        )
        ..writeln('    return ${result.read('data')};')
        ..writeln('  }');
    }
  }

  _Type _queryType(Map<String, Object?> schema) {
    final t = _typeOf(schema, 'Query');
    if (t.name.startsWith('List<')) return _Type('List<String>', (v) => v, (v) => v);
    if (t.name == 'int' || t.name == 'bool' || t.name == 'double') return t;
    return _string;
  }

  String _queryString(String dart, _Type t, String bang) => t.name == 'String'
      ? '$dart$bang'
      : (t.name == 'List<String>' ? '$dart$bang.join(\',\')' : '$dart$bang.toString()');

  /// The type of a success answer's `data`; void when it has none; null when
  /// the answer is not the JSON envelope (audio, files, the description).
  _Type? _resultOf(String id, Map<String, Object?> op) {
    final responses = (op['responses'] as Map<String, Object?>?) ?? const {};
    for (final code in responses.keys.where((c) => c.startsWith('2'))) {
      var response = responses[code]! as Map<String, Object?>;
      if (response.containsKey(r'$ref')) {
        final ref = _refName(response[r'$ref']! as String);
        response =
            ((spec['components']! as Map<String, Object?>)['responses']! as Map<String, Object?>)[ref]!
                as Map<String, Object?>;
      }
      final content = response['content'] as Map<String, Object?>?;
      if (content == null) return const _Type('void', _same, _same);
      final json = content['application/json'] as Map<String, Object?>?;
      if (json == null) return null;
      final schema = _deref(json['schema']! as Map<String, Object?>);
      final props = schema['properties'] as Map<String, Object?>?;
      final success = props?['success'] as Map<String, Object?>?;
      if (props == null || success == null) return null;
      final data = props['data'] as Map<String, Object?>?;
      if (data == null) return const _Type('void', _same, _same);
      return _typeOf(data, '${_pascal(id)}Data');
    }
    return const _Type('void', _same, _same);
  }

  /// The schema of a success answer's `data`, null when it has none.
  Map<String, Object?>? _dataSchema(Map<String, Object?> op) {
    final responses = (op['responses'] as Map<String, Object?>?) ?? const {};
    final code = responses.keys.where((c) => c.startsWith('2')).firstOrNull;
    if (code == null) return null;
    var response = responses[code]! as Map<String, Object?>;
    if (response[r'$ref'] case final String ref) {
      final shared = (spec['components']! as Map<String, Object?>)['responses']! as Map<String, Object?>;
      response = shared[_refName(ref)]! as Map<String, Object?>;
    }
    final json = (response['content'] as Map<String, Object?>?)?['application/json'] as Map<String, Object?>?;
    if (json == null) return null;
    final (schema, _) = _bare(json['schema']! as Map<String, Object?>, '');
    return (schema['properties'] as Map<String, Object?>?)?['data'] as Map<String, Object?>?;
  }

  // ---------------------------------------------------------------- helpers

  String _identifier(String name) {
    final parts = name.split(RegExp(r'[^A-Za-z0-9]+')).where((p) => p.isNotEmpty).toList();
    if (parts.isEmpty) return 'value';
    var id = parts.first[0].toLowerCase() + parts.first.substring(1) + parts.skip(1).map(_pascal).join();
    if (RegExp(r'^[0-9]').hasMatch(id)) id = 'n$id';
    return _reserved.contains(id) ? '${id}Value' : id;
  }

  String? _doc(Object? text) {
    if (text is! String || text.trim().isEmpty) return null;
    final first = text.trim().split('\n').first.trim();
    return first.replaceAll('*/', '* /');
  }
}

String _same(String v) => v;

String _pascal(String s) {
  final parts = s.split(RegExp(r'[^A-Za-z0-9]+')).where((p) => p.isNotEmpty);
  return parts.map((p) => p[0].toUpperCase() + p.substring(1)).join();
}
