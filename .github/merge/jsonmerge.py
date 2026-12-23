#!/usr/bin/env python3
"""A git merge driver for the JSON files every part of NeoPBX adds to:
openapi.json, the CLI's commands.json and the 26 language files.

Two branches that each add a route, a command or a string change the same
lists, and git's line merge sees a conflict where there is none. This
driver merges by name instead:

- an object member by member: each side's additions are kept, a member
  only one side changed takes that side's value, and objects both sides
  changed are merged the same way inside;
- a list of objects that all have a "name" (tags, groups, commands, flags)
  or all have a "route" (the CLI's excluded routes) element by that name;
- a list of strings as a set: both sides' additions, without what a side
  removed, each behind the string it followed (ours before theirs at the
  same place), because the order can matter (an enum a test compares).

The text of every value is kept as it was written, so hand-formatted
files (openapi.json writes short objects on one line) keep their layout.
An object or list whose keys or names were sorted on both sides stays
sorted. When both sides changed the same value differently, or a file is
not JSON, the driver leaves the merge to git's line merge, with the usual
conflict markers.

Wiring, once per clone (.github/merge/setup.sh does it):

  git config merge.neopbx-json.name "NeoPBX JSON by name"
  git config merge.neopbx-json.driver "python3 -I .github/merge/jsonmerge.py %O %A %B %P"

.gitattributes names the files. Usage as git calls it:

  jsonmerge.py <base> <ours, written with the result> <theirs> [<path>]
"""

import json
import os
import re
import subprocess
import sys


class Conflict(Exception):
    pass


# ---- a JSON parser that keeps where each value is in the text ----

_WS = re.compile(r"[ \t\r\n]*")
_STR = re.compile(r'"(?:[^"\\]|\\.)*"', re.S)
_NUM = re.compile(r"-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?")


class Node:
    __slots__ = ("kind", "text", "start", "end", "members", "items", "value")

    def __init__(self, kind, text, start, end):
        self.kind = kind  # "object", "array" or "scalar"
        self.text = text
        self.start = start
        self.end = end
        self.members = None  # [(key, key text, Node)]
        self.items = None  # [Node]
        self.value = None

    def src(self):
        return self.text[self.start:self.end]

    def data(self):
        if self.value is None:
            self.value = json.loads(self.src())
        return self.value

    def multiline(self):
        return "\n" in self.src()


def parse(text):
    pos = _WS.match(text, 0).end()
    node, pos = _value(text, pos)
    pos = _WS.match(text, pos).end()
    if pos != len(text):
        raise ValueError("text after the JSON value at %d" % pos)
    return node


def _value(text, pos):
    c = text[pos:pos + 1]
    if c == "{":
        node = Node("object", text, pos, 0)
        node.members = []
        pos = _WS.match(text, pos + 1).end()
        if text[pos:pos + 1] == "}":
            node.end = pos + 1
            return node, pos + 1
        while True:
            m = _STR.match(text, pos)
            if not m:
                raise ValueError("a key expected at %d" % pos)
            keytext = m.group(0)
            pos = _WS.match(text, m.end()).end()
            if text[pos:pos + 1] != ":":
                raise ValueError("':' expected at %d" % pos)
            pos = _WS.match(text, pos + 1).end()
            child, pos = _value(text, pos)
            node.members.append((json.loads(keytext), keytext, child))
            pos = _WS.match(text, pos).end()
            c = text[pos:pos + 1]
            if c == ",":
                pos = _WS.match(text, pos + 1).end()
                continue
            if c == "}":
                node.end = pos + 1
                return node, pos + 1
            raise ValueError("',' or '}' expected at %d" % pos)
    if c == "[":
        node = Node("array", text, pos, 0)
        node.items = []
        pos = _WS.match(text, pos + 1).end()
        if text[pos:pos + 1] == "]":
            node.end = pos + 1
            return node, pos + 1
        while True:
            child, pos = _value(text, pos)
            node.items.append(child)
            pos = _WS.match(text, pos).end()
            c = text[pos:pos + 1]
            if c == ",":
                pos = _WS.match(text, pos + 1).end()
                continue
            if c == "]":
                node.end = pos + 1
                return node, pos + 1
            raise ValueError("',' or ']' expected at %d" % pos)
    if c == '"':
        m = _STR.match(text, pos)
    elif c in "-0123456789":
        m = _NUM.match(text, pos)
    else:
        m = re.compile(r"true|false|null").match(text, pos)
    if not m:
        raise ValueError("a value expected at %d" % pos)
    return Node("scalar", text, pos, m.end()), m.end()


# ---- the merge ----


def _indent_of(node):
    """The indentation of a multi-line container's elements and of its
    closing bracket, read from its text."""
    src = node.src()
    lines = src.split("\n")
    inner = lines[1][: len(lines[1]) - len(lines[1].lstrip())] if len(lines) > 1 else "  "
    close = lines[-1][: len(lines[-1]) - len(lines[-1].lstrip())]
    return inner, close


def _reindent(src, old, new):
    """Moves a value's text from one indentation to another."""
    if old == new or "\n" not in src:
        return src
    out = []
    for i, line in enumerate(src.split("\n")):
        if i > 0 and line.startswith(old):
            line = new + line[len(old):]
        out.append(line)
    return "\n".join(out)


def _line_indent(node):
    """The indentation of the line a value starts on."""
    text = node.text
    start = text.rfind("\n", 0, node.start) + 1
    line = text[start:node.start]
    return line[: len(line) - len(line.lstrip())]


def _render(container, entries, open_, close_):
    """Writes a container in the layout of ours: entries are
    (prefix text, value text, the node the text comes from)."""
    if not entries:
        return open_ + close_
    if container is not None and container.multiline():
        inner, close = _indent_of(container)
        parts = []
        for prefix, text, node in entries:
            if node is not None:
                text = _reindent(text, _line_indent(node), inner)
            parts.append(inner + prefix + text)
        return open_ + "\n" + ",\n".join(parts) + "\n" + close + close_
    sep = ", " if container is not None and ", " in container.src() else ","
    if container is not None and container.src().startswith(open_ + " "):
        return open_ + " " + sep.join(p + t for p, t, _ in entries) + " " + close_
    return open_ + sep.join(p + t for p, t, _ in entries) + close_


def _order(base_keys, our_keys, their_keys, sort):
    """Ours' order with theirs' additions after the key before them in
    theirs (and after what ours added there), or sorted when both sides
    were."""
    keys = list(our_keys)
    seen = set(keys)
    base_set = set(base_keys)
    if sort:
        merged = set(our_keys) | (set(their_keys) - set(base_keys) - set(our_keys))
        # A key theirs added that ours removed cannot be: ours never had it
        return sorted(merged)
    for i, k in enumerate(their_keys):
        if k in seen or k in base_keys:
            continue
        prev = None
        for j in range(i - 1, -1, -1):
            if their_keys[j] in seen:
                prev = their_keys[j]
                break
        pos = keys.index(prev) + 1 if prev is not None else 0
        # After what ours added at the same place, and theirs' own
        # additions before it: ours' block first, then theirs'
        while pos < len(keys) and keys[pos] not in base_set:
            pos += 1
        keys.insert(pos, k)
        seen.add(k)
    return keys


def _merge_entries(b, o, t, sort, path):
    """b, o and t map a key to (prefix, Node); the key lists are in their
    files' order. Returns [(key, prefix, text, node)]."""
    bm, om, tm = dict(b), dict(o), dict(t)
    keys = _order([k for k, _ in b], [k for k, _ in o], [k for k, _ in t], sort)
    out = []
    for k in keys:
        bv, ov, tv = bm.get(k), om.get(k), tm.get(k)
        if ov is None and tv is None:
            continue
        if ov is None:
            if bv is None:
                out.append((k, tv[0], tv[1].src(), tv[1]))
            elif tv[1].data() != bv[1].data():
                raise Conflict("%s: removed by ours, changed by theirs" % "/".join(path + [str(k)]))
            continue
        if tv is None:
            if bv is None:
                out.append((k, ov[0], ov[1].src(), ov[1]))
            elif ov[1].data() != bv[1].data():
                raise Conflict("%s: changed by ours, removed by theirs" % "/".join(path + [str(k)]))
            continue
        text = merge_node(bv[1] if bv else None, ov[1], tv[1], path + [str(k)])
        node = ov[1] if text == ov[1].src() else (tv[1] if text == tv[1].src() else ov[1])
        out.append((k, ov[0], text, node))
    return out


def _named(node):
    """The element key of a list of objects: "name" or "route", when every
    element has it once."""
    if node is None or node.kind != "array" or not node.items:
        return None
    for field in ("name", "route"):
        for it in node.items:
            if it.kind != "object":
                return None
            v = [m[2] for m in it.members if m[0] == field]
            if len(v) != 1 or v[0].kind != "scalar" or not isinstance(v[0].data(), str):
                break
        else:
            return field
    return None


def _by(node, field):
    """The elements by name. A name that is there twice is told apart by
    the count of its earlier elements: "system", "system\x002"."""
    out = []
    count = {}
    for it in node.items if node is not None else []:
        name = [m[2] for m in it.members if m[0] == field][0].data()
        count[name] = count.get(name, 0) + 1
        out.append((name if count[name] == 1 else "%s\x00%d" % (name, count[name]), ("", it)))
    return out


def _is_sorted(keys):
    return list(keys) == sorted(keys)


def merge_node(b, o, t, path):
    """Returns the merged text of a value, in ours' layout."""
    if o.src() == t.src():
        return o.src()
    # A side that left the text alone takes the other's, also when the
    # other only changed the layout
    if b is not None:
        if b.src() == o.src():
            return t.src()
        if b.src() == t.src():
            return o.src()
    od, td = o.data(), t.data()
    if od == td:
        return o.src()
    # A container that one side only laid out anew is merged inside, so
    # that side's layout stays
    if b is not None and (o.kind == "scalar" or t.kind == "scalar" or b.kind == "scalar"):
        bd = b.data()
        if bd == od:
            return t.src()
        if bd == td:
            return o.src()
    if o.kind == "object" and t.kind == "object" and (b is None or b.kind == "object"):
        bm = [(k, (kt + ": ", n)) for k, kt, n in b.members] if b is not None else []
        om = [(k, (kt + ": ", n)) for k, kt, n in o.members]
        tm = [(k, (kt + ": ", n)) for k, kt, n in t.members]
        sort = _is_sorted([k for k, _ in om]) and _is_sorted([k for k, _ in tm]) and len(om) > 1
        merged = _merge_entries(bm, om, tm, sort, path)
        return _render(o, [(p, txt, n) for _, p, txt, n in merged], "{", "}")
    if o.kind == "array" and t.kind == "array" and (b is None or b.kind == "array"):
        field = _named(o) or _named(t)
        if field and _named(o) in (field, None) and _named(t) in (field, None) and (b is None or not b.items or _named(b) == field):
            bm, om, tm = _by(b, field), _by(o, field), _by(t, field)
            sort = _is_sorted([k for k, _ in om]) and _is_sorted([k for k, _ in tm]) and len(om) > 1
            merged = _merge_entries(bm, om, tm, sort, path)
            return _render(o, [("", txt, n) for _, _, txt, n in merged], "[", "]")
        values = [od, td] + ([b.data()] if b is not None else [])
        if all(all(isinstance(x, str) for x in v) for v in values):
            bset = set(b.data()) if b is not None else set()
            keys = _order(b.data() if b is not None else [], od, td, False)
            keep = [x for x in keys if x not in bset or (x in od and x in td)]
            nodes = {it.data(): it for it in t.items}
            nodes.update({it.data(): it for it in o.items})
            return _render(o, [("", nodes[x].src(), nodes[x]) for x in keep], "[", "]")
    raise Conflict("%s: both sides changed it" % ("/".join(path) or "the file"))


def merge_text(base, ours, theirs):
    """Merges three JSON texts; raises Conflict or ValueError when it
    cannot."""
    b = parse(base) if base.strip() else None
    o, t = parse(ours), parse(theirs)
    lead = ours[: o.start]
    trail = ours[o.end:]
    out = lead + merge_node(b, o, t, []) + trail
    json.loads(out)
    return out


def main(argv):
    if len(argv) < 4:
        print(__doc__, file=sys.stderr)
        return 2
    base_p, ours_p, theirs_p = argv[1:4]
    path = argv[4] if len(argv) > 4 else ours_p
    read = lambda p: open(p, encoding="utf-8").read()
    try:
        merged = merge_text(read(base_p), read(ours_p), read(theirs_p))
    except (Conflict, ValueError, UnicodeDecodeError) as e:
        print("jsonmerge: %s: %s; leaving it to git's line merge" % (path, e), file=sys.stderr)
        return subprocess.call(["git", "merge-file", "-L", "ours", "-L", "base", "-L", "theirs",
                                ours_p, base_p, theirs_p])
    with open(ours_p, "w", encoding="utf-8") as f:
        f.write(merged)
    if os.environ.get("NEOPBX_JSONMERGE_VERBOSE"):
        print("jsonmerge: merged %s by name" % path, file=sys.stderr)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
