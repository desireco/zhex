#!/bin/sh
set -eu

runtime=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd -P)
root=$(CDPATH= cd -- "$runtime/../.." && pwd -P)
archive=${1:-"$root/dist/editors/zhex-vim.tar.gz"}
case "$archive" in
    /*) ;;
    *) archive="$PWD/$archive" ;;
esac

for path in ftdetect ftplugin syntax doc/zhex.txt LICENSE; do
    if [ ! -e "$runtime/$path" ]; then
        printf 'Missing Vim plugin input: %s\n' "$runtime/$path" >&2
        exit 1
    fi
done

temporary=$(mktemp -d)
trap 'rm -rf "$temporary"' EXIT HUP INT TERM

plugin="$temporary/zhex"
mkdir -p "$plugin/doc"
cp -R "$runtime/ftdetect" "$runtime/ftplugin" "$runtime/syntax" "$plugin/"
cp "$runtime/doc/zhex.txt" "$plugin/doc/zhex.txt"
cp "$runtime/LICENSE" "$plugin/LICENSE"

if command -v vim >/dev/null 2>&1; then
    ZHEX_HELPTAGS_DIR="$plugin/doc" vim -Nu NONE -n -es \
        -c "execute 'helptags ' . fnameescape(\$ZHEX_HELPTAGS_DIR)" -c 'qa!'
elif command -v nvim >/dev/null 2>&1; then
    ZHEX_HELPTAGS_DIR="$plugin/doc" nvim --headless -u NONE -n \
        -c "execute 'helptags ' . fnameescape(\$ZHEX_HELPTAGS_DIR)" -c 'qa!'
else
    echo 'vim or nvim is required to generate Vim help tags' >&2
    exit 1
fi

if [ ! -s "$plugin/doc/tags" ]; then
    echo 'Vim help tags were not generated' >&2
    exit 1
fi

mkdir -p "$(dirname -- "$archive")"
tar -czf "$archive" -C "$temporary" zhex
printf 'packaged %s\n' "$archive"
