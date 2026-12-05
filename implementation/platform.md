# M10: Linux platform polish

The Linux build now exposes optional X11 clipboard and file-drop support. The Switchback composer uses the system clipboard for copy, cut, and paste and offers a GTK-native Edit menu on right-click. A local XDND file drop inserts filenames as draft text; it does not open or upload those files. Linux packaging stages native binaries in a relocatable archive, with optional desktop entries and icons.

- Clipboard transfers are UTF-8 with legacy plain-text fallback and use X11's selection ownership. Selection data is served while the owner runs. Large incremental selections and the legacy compound-text encoding are not supported.
- File-drop support accepts ordinary local file-copy offers, not remote URIs or drag-out. File paths are application data and are not executed.
- The Linux examples use system OpenGL and font libraries; Switchback also needs GTK for its context menu. See [Linux packaging](linux-packaging.md).
- `JUSTUI_ACCESSIBILITY=1` opts the markup examples into a read-only AT-SPI preview. A native client can discover the window and visible labels/buttons, read the current count, and inspect roles, focus state, and bounds. It does not yet expose actions or text editing to assistive technology. The ordinary apps remain usable when the session has no AT-SPI bus.

## Remaining platform work

Metal/macOS and D3D11/Windows, their packaging, and device-level verification are still open. The current build selects only X11/OpenGL. The [D3D11 handoff](platform-backends.md) identifies the needed explicit window-to-renderer surface contract and a Windows rendering parity gate. On macOS, make a Cocoa window/view own a Metal drawable layer and explicit device/queue, port the same draw modes and atlases, then test with hardware-backed golden images and native input. Do not label a new platform supported based on a cross-compile alone.

Accessibility still needs action dispatch, a text/editing interface, and screen-reader walkthroughs. The platform milestone stays open until those accessibility and backend checks pass.

Verification in this workspace uses Xvfb with Mesa OpenGL, a separate X11 clipboard client, an XDND selection exchange with Switchback, and a separate AT-SPI client that discovers the counter, reads its button role, and observes a live value change. Running the Zig build for `x86_64-windows-gnu` or `aarch64-macos` currently returns `justui currently targets Linux/X11`; this workspace also has no Windows or Mac desktop runner attached.
