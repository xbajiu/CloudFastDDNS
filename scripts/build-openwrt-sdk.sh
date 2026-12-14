#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
set -euo pipefail

if [ "$#" -lt 1 ] || [ "$#" -gt 2 ]; then
	echo "Usage: $0 OPENWRT_SDK_DIR [REPOSITORY_DIR]" >&2
	exit 2
fi

sdk_dir="$(cd "$1" && pwd)"
repo_dir="$(cd "${2:-$(dirname "$0")/..}" && pwd)"
build_luci="${CFD_BUILD_LUCI:-1}"
make_jobs="${CFD_MAKE_JOBS:-}"

cd "$sdk_dir"
make_args=()
if [ -n "$make_jobs" ]; then
	make_args+=("-j$make_jobs")
fi

[ -f feeds.conf ] || cp feeds.conf.default feeds.conf
feed_line="src-link cloudfastddns $repo_dir"
if grep -q '^src-link cloudfastddns ' feeds.conf; then
	grep -Fxq "$feed_line" feeds.conf || {
		echo "feeds.conf already contains a different src-link cloudfastddns path" >&2
		exit 2
	}
else
	printf '%s\n' "$feed_line" >> feeds.conf
fi

./scripts/feeds update -a
feed_packages=(cloudfastddns)
if [ "$build_luci" = "1" ]; then
	feed_packages+=(luci-app-cloudfastddns)
fi
./scripts/feeds install -p cloudfastddns -f "${feed_packages[@]}"

touch .config
sed -i '/^CONFIG_PACKAGE_cloudfastddns=/d; /^# CONFIG_PACKAGE_cloudfastddns is not set$/d' .config
sed -i '/^CONFIG_PACKAGE_luci-app-cloudfastddns=/d; /^# CONFIG_PACKAGE_luci-app-cloudfastddns is not set$/d' .config
printf '%s\n' CONFIG_PACKAGE_cloudfastddns=m >> .config
if [ "$build_luci" = "1" ]; then
	printf '%s\n' CONFIG_PACKAGE_luci-app-cloudfastddns=m >> .config
fi

make defconfig "${make_args[@]}"
make package/feeds/cloudfastddns/cloudfastddns/compile V=s "${make_args[@]}"
if [ "$build_luci" = "1" ]; then
	make package/feeds/cloudfastddns/luci-app-cloudfastddns/compile V=s "${make_args[@]}"
fi

find bin/packages -type f \( -name '*cloudfastddns*.ipk' -o -name '*cloudfastddns*.apk' \) -print
