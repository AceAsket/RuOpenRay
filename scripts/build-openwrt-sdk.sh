#!/bin/sh
set -eu

# SDK make recipes interpolate PATH; Windows entries with spaces break its Go
# configure step in WSL. Build with a Linux-only tool path.
export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
repo_dir="$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)"
work_dir="${RUOPENRAY_SDK_WORK_DIR:-$repo_dir/.private/openwrt-sdk}"
sdk_url="${OPENWRT_SDK_URL:-https://downloads.openwrt.org/releases/25.12.4/targets/x86/64/openwrt-sdk-25.12.4-x86-64_gcc-14.3.0_musl.Linux-x86_64.tar.zst}"
sdk_sha="${OPENWRT_SDK_SHA256:-28e004c1be4d215d19c1f12a6aa4c8d8f80689549eb707d0ff5a71f16fa8d05f}"
mkdir -p "$work_dir"
case "$sdk_url" in
    *.tar.zst) archive="$work_dir/sdk.tar.zst" ;;
    *.tar.xz) archive="$work_dir/sdk.tar.xz" ;;
    *.tar.gz|*.tgz) archive="$work_dir/sdk.tar.gz" ;;
    *) archive="$work_dir/sdk.tar" ;;
esac
trap 'rm -f "$archive.next"' EXIT HUP INT TERM
if ! [ -f "$archive" ] || ! printf '%s  %s\n' "$sdk_sha" "$archive" | sha256sum -c --status; then
    curl --fail --location --retry 3 --connect-timeout 15 --max-time 600 -o "$archive.next" -- "$sdk_url"
    printf '%s  %s\n' "$sdk_sha" "$archive.next" | sha256sum -c --strict
    mv -f "$archive.next" "$archive"
    rm -rf "$work_dir"/openwrt-sdk-*
fi
set -- "$work_dir"/openwrt-sdk-*
if [ "$#" -ne 1 ] || ! [ -d "$1" ]; then
    rm -rf "$work_dir"/openwrt-sdk-*
    case "$archive" in
        *.tar.zst) tar --zstd -xf "$archive" -C "$work_dir" ;;
        *.tar.xz) tar -xJf "$archive" -C "$work_dir" ;;
        *.tar.gz) tar -xzf "$archive" -C "$work_dir" ;;
        *) tar -xf "$archive" -C "$work_dir" ;;
    esac
    set -- "$work_dir"/openwrt-sdk-*
fi
[ "$#" -eq 1 ] && [ -d "$1" ] || { echo 'Expected exactly one SDK directory' >&2; exit 1; }
cd "$1"
./scripts/feeds update packages
./scripts/feeds install golang
rm -rf package/ruopenray-ui
mkdir -p package/ruopenray-ui
cp "$repo_dir/packaging/openwrt/Makefile" package/ruopenray-ui/Makefile
cp -a "$repo_dir/packaging/openwrt/files" package/ruopenray-ui/
touch .config
sed -i '/^CONFIG_ALL=/d; /^CONFIG_ALL_KMODS=/d; /^CONFIG_ALL_NONSHARED=/d; /^CONFIG_PACKAGE_ruopenray-ui=/d' .config
cat >> .config <<'EOF'
# CONFIG_ALL is not set
# CONFIG_ALL_KMODS is not set
# CONFIG_ALL_NONSHARED is not set
CONFIG_PACKAGE_ruopenray-ui=m
EOF
make defconfig
# Fetches the immutable Git source from the recipe; no working-tree override.
make package/ruopenray-ui/clean V=s
make package/ruopenray-ui/compile V=s -j"${JOBS:-2}"
mkdir -p "$repo_dir/dist/openwrt"
rm -f "$repo_dir/dist/openwrt"/ruopenray-ui*.apk "$repo_dir/dist/openwrt"/ruopenray-ui*.ipk
find bin -type f \( -name 'ruopenray-ui*.apk' -o -name 'ruopenray-ui*.ipk' \) -exec cp '{}' "$repo_dir/dist/openwrt/" \;
(
	cd "$repo_dir/dist/openwrt"
	rm -f ruopenray-ui*.apk.sha256 ruopenray-ui*.ipk.sha256
	found=0
	for file in ruopenray-ui*.apk ruopenray-ui*.ipk; do
		[ -f "$file" ] || continue
		sha256sum "$file" > "$file.sha256"
		found=1
	done
	[ "$found" = 1 ]
)
