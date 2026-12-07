#!/bin/sh
set -eu

if [ "$#" -ne 5 ]; then
    echo "Usage: $0 <fnpack> <flclash-web ELF> <gateway ELF> <web assets> <licenses>" >&2
    exit 2
fi

root=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
fnpack=$(realpath -- "$1")
core=$(realpath -- "$2")
gateway=$(realpath -- "$3")
web=$(realpath -- "$4")
licenses=$(realpath -- "$5")
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT

stage=$work/flclash-web
cp -R -- "$root/package" "$stage"
install -d -- "$stage/app/bin" "$stage/app/ui/images" "$stage/wizard"
install -m 0755 -- "$fnpack" "$work/fnpack"
install -m 0755 -- "$core" "$stage/app/bin/flclash-web"
install -m 0755 -- "$gateway" "$stage/app/bin/flclash-gateway"
cp -R -- "$web" "$stage/app/web"
rm -rf -- "$stage/app/web/dashboard"
cp -R -- "$root/dashboard" "$stage/app/web/dashboard"
cp -R -- "$licenses" "$stage/app/licenses"

for filename in ICON.PNG ICON_256.PNG; do
    install -m 0644 -- "$root/art/$filename" "$stage/$filename"
done
install -m 0644 -- "$root/art/ICON.PNG" "$stage/app/ui/images/flclash-fnos_64.png"
install -m 0644 -- "$root/art/ICON_256.PNG" "$stage/app/ui/images/flclash-fnos_256.png"
chmod 0755 -- "$stage"/cmd/*
for script in "$stage"/cmd/*; do sh -n "$script"; done
cd "$work"
"$work/fnpack" build -d "$stage"

version=$(sed -n 's/^version=//p' "$stage/manifest")
dest=$root/dist
mkdir -p -- "$dest"
name=FlClash-fnos-$version-x86.fpk
cp -- "$work/flclash-web.fpk" "$dest/$name"
cd "$dest"
sha256sum -- "$name" > "$name.sha256"
printf '%s\n' "$dest/$name"
