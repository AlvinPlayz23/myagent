# M10: desktop platform polish

Linux/X11 exposes optional system clipboard and file-drop support. Switchback uses the system clipboard for copy, cut, and paste, shows a native Edit menu, and inserts only local filenames when files are dropped. Linux packaging stages the examples in a relocatable archive, with optional desktop entries and icons. See [Linux packaging](linux-packaging.md).

Clipboard data stays available while the selection owner runs. Large incremental clipboard and drop transfers are unsupported, as are remote file offers and drag-out.

## Accessibility

The Linux bridge exposes an interactive AT-SPI tree. A separate client can activate buttons, request keyboard focus, edit and select Unicode text in Switchback's composer, and change its text-size slider. It also receives changes to text, selection, caret and control states. See [accessibility verification and limits](accessibility.md).

## Alternate backends

[Windows/D3D11 and macOS/Metal](platform-backends.md) target the shared Primitives demo. D3D11 is cross-built and verified against the OpenGL golden under Wine; Cocoa/Metal still needs an Apple SDK and a Mac run. The full application examples, native screen-reader walkthroughs and device-level validation remain open, so M10 is not marked complete.
