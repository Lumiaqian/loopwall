#!/bin/bash
set -euo pipefail

project="$(cd "$(dirname "$0")/.." && pwd -P)"

if [ "$#" -eq 0 ]; then
  if output=$(cd "$project" && NO_COLOR=1 TERM=dumb go tool mygo i18n check 2>&1); then
    printf '%s\n' "$output"
  else
    printf '%s\n' "$output" >&2
    exit 1
  fi
  # MyGo v0.11.1 warns, but exits successfully for omitted translations or arguments.
  if printf '%s\n' "$output" | grep -Eq '^[[:space:]]*(▲|!)[[:space:]]'; then
    echo "The Go localization catalogs have warnings." >&2
    exit 1
  fi
fi

python3 - "$project" "$@" <<'PYTHON'
from pathlib import Path
import plistlib
import re
import subprocess
import sys

languages = ("zh-Hans", "en")


def read(path):
    return plistlib.loads(subprocess.check_output(["plutil", "-convert", "xml1", "-o", "-", str(path)]))


def strings(root, language, table):
    path = root / f"{language}.lproj" / f"{table}.strings"
    values = read(path)
    if not values or any(not isinstance(value, str) or not value.strip() for value in values.values()):
        raise SystemExit(f"{path}: missing localized strings")
    return values


project = Path(sys.argv[1])
host_resources = project / "resources/darwin"
extension_resources = project / "LoopwallExtension"
source = strings(extension_resources, "zh-Hans", "Localizable")
translation = strings(extension_resources, "en", "Localizable")
if source.keys() != translation.keys():
    raise SystemExit("Wallpaper extension catalogs have different keys")
formats = re.compile(r"%(?:\d+\$)?(?:@|lld)")
for key, value in source.items():
    if sorted(formats.findall(value)) != sorted(formats.findall(translation[key])):
        raise SystemExit(f"Wallpaper extension catalog has different arguments for {key}")

for app_arg in sys.argv[2:]:
    contents = Path(app_arg) / "Contents"
    extension = contents / "Extensions/LoopwallExtension.appex/Contents"
    for bundle in (contents, extension):
        info = read(bundle / "Info.plist")
        if info.get("CFBundleDevelopmentRegion") != "zh-Hans" or set(info.get("CFBundleLocalizations", ())) != set(languages):
            raise SystemExit(f"{bundle}: expected Simplified Chinese and English bundle localizations")
    info = read(contents / "Info.plist")
    if info.get("NSBonjourServices") != ["_loopwall._tcp"] or not info.get("NSLocalNetworkUsageDescription"):
        raise SystemExit(f"{contents}: missing local network declarations")
    for language in languages:
        for bundle, root, table in (
            (contents, host_resources, "InfoPlist"),
            (extension, extension_resources, "InfoPlist"),
            (extension, extension_resources, "Localizable"),
        ):
            packed = strings(bundle / "Resources", language, table)
            for key, value in strings(root, language, table).items():
                if packed.get(key) != value:
                    raise SystemExit(f"{bundle}: missing or incorrect {language} string {key}")
    print(f"Verified bilingual resources in {app_arg}")
PYTHON
