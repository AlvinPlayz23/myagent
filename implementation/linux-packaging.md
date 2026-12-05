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

The script builds the examples with Zig `ReleaseSmall`, stages them in a
temporary directory, creates and cleanly extracts a deterministic archive for
validation, checks the extracted executables and markup assets, and writes the
archive under `zig-out/packages/`. The default artifact is
`justui-dev-linux-<architecture>.tar.gz`; set `PACKAGE_VERSION` to a release
version when preparing a named build. The script does not upload artifacts,
modify system directories, or install dependencies.

The archive has a single top-level directory with `bin/{counter,dashboard,
chat,primitives}`, `bin/{Counter,Dashboard}.jui`, `README.md`, `LICENSE`,
`DEPENDENCIES.md`, and `BINARY_SIZES.txt`. Keeping the `.jui` assets beside
their binaries preserves the markup examples' default asset lookup. Fonts are
not bundled; the default counter font is DejaVu Sans and `JUSTUI_FONT` can
select another installed font file. The dependency note names X11, OpenGL,
FreeType, HarfBuzz, FriBidi, libpng, librsvg and the distribution's compatible
transitive runtime libraries.

For a relocatable archive, no Desktop Entry is emitted by default. When
extracting to a known absolute path, the optional entry can point at the
counter binary there; no install operation is performed:

```sh
PACKAGE_VERSION=1.0.0 ./scripts/package-linux.sh \
  --desktop-entry \
  --install-root /opt/justui-1.0.0-linux-x86_64 \
  --icon ./path/to/icon.svg
```

The install root must be the final path of the archive's top-level directory
and use only letters, digits, `/`, `.`, `_`, `+`, and `-`. The optional icon
must be PNG or SVG. The generated entry and icon live inside the archive for
the user to place where desired; the script does not register them with the
desktop environment.

Additional Zig build arguments are forwarded without the packaging script
assuming any future option names. This is intentional while M9's markup-mode
option is still under development: the script follows the current build
default, and the archive includes markup assets in either mode. Once the build
accepts explicit modes, select one through a forwarded argument, for example:

```sh
./scripts/package-linux.sh --build-arg=-Dmarkup=release
```

The default build is `ReleaseSmall`; other build options can be forwarded with
repeatable `--build-arg` flags. `BINARY_SIZES.txt` records those arguments and
the size of each staged executable to make release comparisons reviewable.

## Verification

The packaging script always verifies the archive structure after a clean
extraction and checks dynamic libraries with `ldd` when available. To also
prove the extracted apps start under a headless X11 server with software GL,
run:

```sh
./scripts/package-linux.sh --verify-runtime
```

This smoke-launches every executable from the extracted archive under
`xvfb-run`; it requires `xvfb-run`, `timeout`, and a working Mesa/OpenGL stack.
For the existing interactive and rendering checks, run
`./scripts/verify-native.sh` as well.

For an M9 dev-versus-release markup-size comparison, build/package each mode
with the same optimization and record the resulting `BINARY_SIZES.txt` files:

```sh
tmp=$(mktemp -d)
./scripts/package-linux.sh --output-dir "$tmp/dev" --build-arg=-Dmarkup=dev
./scripts/package-linux.sh --output-dir "$tmp/release" --build-arg=-Dmarkup=release
mkdir -p "$tmp/dev-unpacked" "$tmp/release-unpacked"
tar -xzf "$tmp/dev/justui-dev-linux-$(uname -m).tar.gz" -C "$tmp/dev-unpacked"
tar -xzf "$tmp/release/justui-dev-linux-$(uname -m).tar.gz" -C "$tmp/release-unpacked"
cat "$tmp/dev-unpacked/justui-dev-linux-$(uname -m)/BINARY_SIZES.txt"
cat "$tmp/release-unpacked/justui-dev-linux-$(uname -m)/BINARY_SIZES.txt"
```

Extract each archive and compare its `BINARY_SIZES.txt`. Set
`PACKAGE_VERSION` separately for the two builds if distinct archive names are
needed; ensure both builds use the same Zig version, target, and optimization.
The measurement is a binary-size comparison, not a claim about runtime
performance. Remove the temporary comparison directory when finished.
