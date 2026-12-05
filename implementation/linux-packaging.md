# M10: Linux packaging and release-size checks

## Goal

Provide a conventional Linux desktop distribution artifact without publishing
it or installing files on the build host. Package all four examples as a
versioned `tar.gz` containing the executables, the counter/dashboard markup
files, the repository license and README, and a runtime-dependency note. Keep
X11/OpenGL and text/font libraries as explicit host dependencies rather than
bundling copies of system libraries.

## Staging and packaging flow

From `justui/`, run:

```sh
./scripts/package-linux.sh
```

The script builds the examples with Zig `ReleaseSmall` and `-Dmarkup=release`
by default, stages them in a
temporary directory, creates and cleanly extracts a deterministic archive for
validation, checks the extracted executables and markup assets, and writes the
archive under `zig-out/packages/`. The default artifact is
`justui-dev-linux-<architecture>.tar.gz`; set `PACKAGE_VERSION` to a release
version when preparing a named build. The script does not upload artifacts,
modify system directories, or install dependencies.

The archive has a single top-level directory with
`bin/{counter,dashboard,chat,primitives}`, `README.md`, `LICENSE`,
`DEPENDENCIES.md`, and `BINARY_SIZES.txt`. Dev-mode archives also contain
`bin/{Counter,Dashboard}.jui` beside their binaries; release-mode archives
omit those source assets because the build compiles them into static tables.
Fonts are not bundled; the default counter font is DejaVu Sans and
`JUSTUI_FONT` can select another installed font file. The dependency note
names X11, OpenGL, FreeType, HarfBuzz, FriBidi, libpng, librsvg and the
GTK 3 runtime, and the distribution's compatible transitive runtime
libraries. Chat links GTK 3 for its native Edit menu; install `libgtk-3-0t64`
on Ubuntu 24.04 or `libgtk-3-0` on other Debian versions.

For a relocatable archive, no Desktop Entry is emitted by default. When
extracting to a known absolute path, the optional entry can point at the
counter binary there; no install operation is performed:

```sh
PACKAGE_VERSION=1.0.0 ./scripts/package-linux.sh \
  --desktop-entry \
  --install-root "/opt/justui-1.0.0-linux-$(uname -m)" \
  --icon ./path/to/icon.svg
```

The install root must be the final path of the archive's top-level directory
and use only letters, digits, `/`, `.`, `_`, `+`, and `-`. The optional icon
must be PNG or SVG. The generated entry and icon live inside the archive for
the user to place where desired; the script does not register them with the
desktop environment.

Use `--markup-mode dev` to package a development build and include its runtime
markup files. Choose another Zig optimization mode with `--optimize`; for
other build options, use repeatable `--build-arg` flags:

```sh
./scripts/package-linux.sh --markup-mode dev --optimize ReleaseFast
```

The default optimization is `ReleaseSmall`; extra build options are
repeatable. `BINARY_SIZES.txt` records the markup mode, optimization, build
arguments, and size of each staged executable to make release comparisons
reviewable.

## Verification

The packaging script always verifies the archive structure after a clean
extraction and checks dynamic libraries with `ldd` when available, including
GTK 3 for chat. To also prove the extracted apps start under a headless X11
server with software GL, run:

```sh
./scripts/package-linux.sh --verify-runtime
```

This smoke-launches every executable from the extracted archive under
`xvfb-run`; it requires `xvfb-run`, `timeout`, a working Mesa/OpenGL stack,
and the host runtime libraries listed in the archive's `DEPENDENCIES.md`,
including GTK 3 for chat. For the existing interactive and rendering checks, run
`./scripts/verify-native.sh` as well.

For an M9 dev-versus-release markup-size comparison, build/package each mode
with the same optimization and compare the resulting `BINARY_SIZES.txt` files:

```sh
tmp=$(mktemp -d)
PACKAGE_VERSION=markup-dev ./scripts/package-linux.sh --markup-mode dev --output-dir "$tmp/dev"
PACKAGE_VERSION=markup-release ./scripts/package-linux.sh --markup-mode release --output-dir "$tmp/release"
mkdir -p "$tmp/dev-unpacked" "$tmp/release-unpacked"
tar -xzf "$tmp/dev/justui-markup-dev-linux-$(uname -m).tar.gz" -C "$tmp/dev-unpacked"
tar -xzf "$tmp/release/justui-markup-release-linux-$(uname -m).tar.gz" -C "$tmp/release-unpacked"
cat "$tmp/dev-unpacked/justui-markup-dev-linux-$(uname -m)/BINARY_SIZES.txt"
cat "$tmp/release-unpacked/justui-markup-release-linux-$(uname -m)/BINARY_SIZES.txt"
```

Ensure both builds use the same Zig version, target, and optimization. The
measurement is a binary-size comparison, not a claim about runtime
performance. Remove the temporary comparison directory when finished.
