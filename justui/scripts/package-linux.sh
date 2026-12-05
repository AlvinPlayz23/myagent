#!/usr/bin/env bash
set -euo pipefail

usage() {
    cat <<'USAGE'
Usage: scripts/package-linux.sh [options]

Build and stage the four Linux examples into a self-contained tar.gz archive.

Options:
  --output-dir DIR       Archive output directory (default: zig-out/packages)
  --markup-mode MODE     Markup mode: release (default) or dev
  --optimize MODE        Zig optimization mode (default: ReleaseSmall)
  --build-arg ARG        Extra argument forwarded to `zig build` (repeatable)
  --desktop-entry        Include a counter Desktop Entry (requires --install-root)
  --install-root PATH    Absolute path where the archive root will be extracted
  --icon FILE            Optional .png or .svg icon for the Desktop Entry
  --verify-runtime       Launch all extracted binaries briefly under Xvfb
  -h, --help             Show this help

PACKAGE_VERSION defaults to "dev". The build uses ReleaseSmall and release
markup mode by default.
USAGE
}

die() {
    printf 'package-linux: %s\n' "$*" >&2
    exit 1
}

script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
project_dir=$(cd -- "$script_dir/.." && pwd)
output_dir="$project_dir/zig-out/packages"
package_version=${PACKAGE_VERSION:-dev}
markup_mode=release
optimize_mode=ReleaseSmall
desktop_entry=0
install_root=
icon_file=
verify_runtime=0
build_args=()

while (($#)); do
    case "$1" in
        --output-dir)
            (($# >= 2)) || die "--output-dir requires a path"
            output_dir=$2
            shift 2
            ;;
        --build-arg)
            (($# >= 2)) || die "--build-arg requires an argument"
            build_args+=("$2")
            shift 2
            ;;
        --build-arg=*)
            build_args+=("${1#*=}")
            shift
            ;;
        --markup-mode)
            (($# >= 2)) || die "--markup-mode requires dev or release"
            markup_mode=$2
            shift 2
            ;;
        --markup-mode=*)
            markup_mode=${1#*=}
            shift
            ;;
        --optimize)
            (($# >= 2)) || die "--optimize requires Debug, ReleaseFast, ReleaseSafe, or ReleaseSmall"
            optimize_mode=$2
            shift 2
            ;;
        --optimize=*)
            optimize_mode=${1#*=}
            shift
            ;;
        --desktop-entry)
            desktop_entry=1
            shift
            ;;
        --install-root)
            (($# >= 2)) || die "--install-root requires an absolute path"
            install_root=$2
            shift 2
            ;;
        --icon)
            (($# >= 2)) || die "--icon requires a .png or .svg file"
            icon_file=$2
            shift 2
            ;;
        --verify-runtime)
            verify_runtime=1
            shift
            ;;
        -h|--help)
            usage
            exit 0
            ;;
        *)
            die "unknown option: $1 (see --help)"
            ;;
    esac
done

[[ $(uname -s) == Linux ]] || die "packages must be built on Linux"
[[ $package_version =~ ^[A-Za-z0-9][A-Za-z0-9._+-]*$ ]] || die "PACKAGE_VERSION must contain only letters, digits, '.', '_', '+', or '-'"
[[ $markup_mode == dev || $markup_mode == release ]] || die "--markup-mode must be dev or release"
case "$optimize_mode" in
    Debug|ReleaseFast|ReleaseSafe|ReleaseSmall) ;;
    *) die "--optimize must be Debug, ReleaseFast, ReleaseSafe, or ReleaseSmall" ;;
esac

if ((desktop_entry)); then
    [[ -n $install_root ]] || die "--desktop-entry requires --install-root"
    [[ $install_root == /* ]] || die "--install-root must be absolute"
    [[ $install_root != *[!A-Za-z0-9_./+-]* ]] || die "--install-root may contain only letters, digits, '/', '.', '_', '+', and '-'"
else
    [[ -z $install_root ]] || die "--install-root is only used with --desktop-entry"
    [[ -z $icon_file ]] || die "--icon requires --desktop-entry"
fi

if [[ -n $icon_file ]]; then
    [[ -f $icon_file ]] || die "icon file not found: $icon_file"
    case "${icon_file##*.}" in
        png|PNG) icon_ext=png ;;
        svg|SVG) icon_ext=svg ;;
        *) die "icon must have a .png or .svg extension" ;;
    esac
fi

expected_zig=$(tr -d '\r\n' < "$project_dir/.zig-version")
command -v zig >/dev/null 2>&1 || die "zig $expected_zig is required"
actual_zig=$(zig version)
[[ $actual_zig == "$expected_zig" ]] || die "expected Zig $expected_zig, found $actual_zig"

command -v tar >/dev/null 2>&1 || die "tar is required"
command -v gzip >/dev/null 2>&1 || die "gzip is required"

arch=$(uname -m)
archive_root="justui-${package_version}-linux-${arch}"
archive_name="${archive_root}.tar.gz"
mkdir -p -- "$output_dir"
output_dir=$(cd -- "$output_dir" && pwd)

printf 'Building Linux examples with Zig %s (%s, %s)...\n' "$actual_zig" "$markup_mode" "$optimize_mode"
(cd -- "$project_dir" && zig build "-Doptimize=$optimize_mode" "${build_args[@]}" "-Dmarkup=$markup_mode")

tmp_dir=$(mktemp -d "${TMPDIR:-/tmp}/justui-package.XXXXXX")
archive_tmp="$output_dir/.${archive_name}.tmp.$$"
cleanup() {
    rm -rf -- "$tmp_dir"
    rm -f -- "$archive_tmp"
}
trap cleanup EXIT

stage_dir="$tmp_dir/$archive_root"
mkdir -p -- "$stage_dir/bin" "$stage_dir/share/justui"

apps=(counter dashboard chat primitives)
for app in "${apps[@]}"; do
    source_bin="$project_dir/zig-out/bin/$app"
    [[ -f $source_bin && -x $source_bin ]] || die "expected executable not found: $source_bin"
    install -m 0755 -- "$source_bin" "$stage_dir/bin/$app"
done

# Dev builds resolve their .jui files beside the executable; release builds
# compile those assets into static tables.
if [[ $markup_mode == dev ]]; then
    for mapping in counter:Counter.jui dashboard:Dashboard.jui; do
        app=${mapping%%:*}
        asset=${mapping#*:}
        source_asset="$project_dir/examples/$app/$asset"
        [[ -f $source_asset ]] || die "expected markup asset not found: $source_asset"
        install -m 0644 -- "$source_asset" "$stage_dir/bin/$asset"
    done
fi

install -m 0644 -- "$project_dir/README.md" "$stage_dir/README.md"
install -m 0644 -- "$project_dir/../LICENSE" "$stage_dir/LICENSE"

cat > "$stage_dir/DEPENDENCIES.md" <<'DEPENDENCIES'
# Runtime dependencies

This archive contains application binaries, not a private copy of the Linux
desktop stack. The host needs compatible runtime libraries for X11, OpenGL,
FreeType, HarfBuzz, FriBidi, libpng, librsvg, and GTK 3, along with the
transitive libraries supplied by the distribution. On Ubuntu 24.04, the GTK 3
runtime package is `libgtk-3-0t64`; on other Debian versions it is
`libgtk-3-0`. Chat uses GTK 3 for its native Edit menu. A working X11 session
and an OpenGL driver are required to display windows.

Fonts are not bundled. The default counter font is DejaVu Sans; install a
compatible system font or set `JUSTUI_FONT` to a readable font file. Chat also
uses the system text-shaping and font stack.

Use the distribution package manager to satisfy these dependencies. This
archive does not install system packages or copy system libraries.
DEPENDENCIES

if ((desktop_entry)); then
    mkdir -p -- "$stage_dir/share/applications"
    icon_path=
    if [[ -n $icon_file ]]; then
        case "$icon_ext" in
            png) icon_dir=256x256/apps ;;
            svg) icon_dir=scalable/apps ;;
        esac
        icon_rel="share/icons/hicolor/$icon_dir/justui.$icon_ext"
        mkdir -p -- "$stage_dir/share/icons/hicolor/$icon_dir"
        install -m 0644 -- "$icon_file" "$stage_dir/$icon_rel"
        icon_path="$install_root/$icon_rel"
    fi

    {
        printf '[Desktop Entry]\n'
        printf 'Type=Application\n'
        printf 'Name=JustUI Counter\n'
        printf 'Comment=Run the JustUI native markup counter\n'
        printf 'TryExec=%s/bin/counter\n' "$install_root"
        printf 'Exec=%s/bin/counter\n' "$install_root"
        if [[ -n $icon_path ]]; then
            printf 'Icon=%s\n' "$icon_path"
        fi
        printf 'Terminal=false\n'
        printf 'Categories=Utility;Development;\n'
    } > "$stage_dir/share/applications/justui-counter.desktop"
fi

{
    printf 'Build: zig build -Doptimize=%s' "$optimize_mode"
    for arg in "${build_args[@]}"; do
        printf ' %q' "$arg"
    done
    printf ' -Dmarkup=%s\n' "$markup_mode"
    printf 'Binary sizes (bytes):\n'
    total=0
    for app in "${apps[@]}"; do
        size=$(wc -c < "$stage_dir/bin/$app" | tr -d '[:space:]')
        printf '%-12s %s\n' "$app" "$size"
        total=$((total + size))
    done
    printf '%-12s %s\n' TOTAL "$total"
} > "$stage_dir/BINARY_SIZES.txt"

if ((verify_runtime)); then
    command -v xvfb-run >/dev/null 2>&1 || die "--verify-runtime requires xvfb-run"
    command -v timeout >/dev/null 2>&1 || die "--verify-runtime requires timeout"
fi

if [[ ${SOURCE_DATE_EPOCH:-0} =~ ^[0-9]+$ ]]; then
    archive_mtime="@${SOURCE_DATE_EPOCH:-0}"
else
    die "SOURCE_DATE_EPOCH must be a non-negative integer"
fi
tar -C "$tmp_dir" --sort=name --mtime="$archive_mtime" --owner=0 --group=0 --numeric-owner -cf - "$archive_root" | gzip -n -9 > "$archive_tmp"
tar -tzf "$archive_tmp" >/dev/null || die "archive verification failed"

extract_dir="$tmp_dir/extracted"
mkdir -p -- "$extract_dir"
tar -xzf "$archive_tmp" -C "$extract_dir"
package_dir="$extract_dir/$archive_root"
for app in "${apps[@]}"; do
    [[ -x $package_dir/bin/$app ]] || die "archive is missing executable: $app"
done
if [[ $markup_mode == dev ]]; then
    for asset in Counter.jui Dashboard.jui; do
        [[ -f $package_dir/bin/$asset ]] || die "archive is missing markup asset: $asset"
    done
fi
[[ -s $package_dir/LICENSE && -s $package_dir/README.md && -s $package_dir/DEPENDENCIES.md ]] || die "archive is missing package documentation"

if command -v ldd >/dev/null 2>&1; then
    for app in "${apps[@]}"; do
        if deps=$(ldd "$package_dir/bin/$app" 2>&1); then
            if grep -q 'not found' <<<"$deps"; then
                printf '%s\n' "$deps" >&2
                die "unresolved dynamic library for $app"
            fi
        else
            printf '%s\n' "$deps" >&2
            die "could not inspect dynamic libraries for $app"
        fi
    done
else
    printf 'package-linux: warning: ldd unavailable; dynamic dependency check skipped\n' >&2
fi

if ((verify_runtime)); then
    for app in "${apps[@]}"; do
        log_file="$tmp_dir/$app.log"
        rc=0
        timeout --signal=TERM --kill-after=2s 4s xvfb-run -a env LIBGL_ALWAYS_SOFTWARE=1 "$package_dir/bin/$app" >"$log_file" 2>&1 || rc=$?
        case "$rc" in
            0|124) printf 'Xvfb launch passed: %s\n' "$app" ;;
            *)
                cat "$log_file" >&2
                die "Xvfb launch failed for $app (exit $rc)"
                ;;
        esac
    done
fi

mv -f -- "$archive_tmp" "$output_dir/$archive_name"
printf 'Created %s\n' "$output_dir/$archive_name"
cat "$stage_dir/BINARY_SIZES.txt"
