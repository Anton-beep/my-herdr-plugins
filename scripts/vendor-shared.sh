#!/bin/sh
set -eu

root=$(CDPATH= cd "$(dirname "$0")/.." && pwd)

for plugin in "$root"/plugins/*; do
	if [ ! -f "$plugin/go.mod" ]; then
		continue
	fi
	if ! grep -q 'github.com/Anton-beep/my-herdr-plugins/shared' "$plugin/go.mod"; then
		continue
	fi
	(cd "$plugin" && go mod tidy && go mod vendor)
done
