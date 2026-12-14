#!/usr/bin/env python3
"""Verify zh_Hans .po completeness and syntax against LuCI JS and menu sources."""

from __future__ import annotations

import json
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
PO_PATH = ROOT / "luci-app-cloudfastddns" / "po" / "zh_Hans" / "cloudfastddns.po"
JS_PATH = ROOT / "luci-app-cloudfastddns" / "htdocs" / "luci-static" / "resources" / "view" / "cloudfastddns" / "config.js"
MENU_PATH = ROOT / "luci-app-cloudfastddns" / "root" / "usr" / "share" / "luci" / "menu.d" / "luci-app-cloudfastddns.json"

GETTEXT_RE = re.compile(r"""_\(\s*(?:'((?:\\.|[^'\\])*)'|"((?:\\.|[^"\\])*)")""")


def unescape_po(raw: str) -> str:
    return (
        raw.replace(r"\"", '"')
        .replace(r"\n", "\n")
        .replace(r"\t", "\t")
        .replace(r"\\", "\\")
    )


def unescape_js(raw: str) -> str:
    return (
        raw.replace(r"\'", "'")
        .replace(r"\"", '"')
        .replace(r"\n", "\n")
        .replace(r"\t", "\t")
        .replace(r"\\", "\\")
    )


def parse_po(path: Path) -> dict[str, str]:
    entries: dict[str, str] = {}
    current_id: list[str] | None = None
    current_str: list[str] | None = None
    mode: str | None = None

    def flush() -> None:
        if current_id is None or current_str is None:
            return
        msgid = "".join(current_id)
        msgstr = "".join(current_str)
        if msgid in entries:
            raise SystemExit(f"Duplicate msgid in {path}: {msgid!r}")
        if msgid and not msgstr.strip():
            raise SystemExit(f"Empty msgstr for msgid in {path}: {msgid!r}")
        entries[msgid] = msgstr

    for lineno, raw_line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
        line = raw_line.strip()
        if not line or line.startswith("#"):
            continue
        if line.startswith("msgid "):
            flush()
            current_id = [unescape_po(json.loads(line[6:].strip()))]
            current_str = None
            mode = "id"
        elif line.startswith("msgstr "):
            if current_id is None:
                raise SystemExit(f"{path}:{lineno}: msgstr without msgid")
            current_str = [unescape_po(json.loads(line[7:].strip()))]
            mode = "str"
        elif line.startswith('"') and line.endswith('"'):
            piece = unescape_po(json.loads(line))
            if mode == "id" and current_id is not None:
                current_id.append(piece)
            elif mode == "str" and current_str is not None:
                current_str.append(piece)
            else:
                raise SystemExit(f"{path}:{lineno}: unexpected quoted line")
        else:
            raise SystemExit(f"{path}:{lineno}: invalid PO syntax: {raw_line}")
    flush()
    return entries


def main() -> int:
    catalog = parse_po(PO_PATH)
    js_src = JS_PATH.read_text(encoding="utf-8")

    needed: set[str] = set()
    for m in GETTEXT_RE.finditer(js_src):
        raw = m.group(1) if m.group(1) is not None else m.group(2)
        needed.add(unescape_js(raw))

    menu_data = json.loads(MENU_PATH.read_text(encoding="utf-8"))
    for entry in menu_data.values():
        if isinstance(entry, dict) and isinstance(entry.get("title"), str):
            needed.add(entry["title"])

    missing = sorted(s for s in needed if s not in catalog)
    if missing:
        print("Missing translations in", PO_PATH, file=sys.stderr)
        for item in missing:
            print("  -", repr(item), file=sys.stderr)
        return 1

    print(f"PO check passed: {len(needed)} LuCI strings translated ({len(catalog) - 1} entries in catalog).")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
