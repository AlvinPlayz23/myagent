# Future milestone: reusable .jui components

**Status:** planned, not implemented. Start after the dev/release split so both paths share a component graph and error model.

The goal is to define a message row, composer, or button once and render it from multiple .jui files. Zig owns state and callbacks. Imports do not evaluate arbitrary Zig, run JavaScript, or load remote modules.

## Proposed syntax

```html
<import name="MessageRow" from="./MessageRow.jui" />

<div class="flex flex-col gap-3">
  <MessageRow id="recent-message" sender={sender} body={body} on:reply={reply} />
</div>
```

Imports appear before the single root and alias files to PascalCase names. Intrinsic tags remain lowercase. A component exposes a typed Zig contract for text, numeric and boolean props and callbacks. Unknown props or missing required props fail with a source span. Component instances get scoped IDs, so repeated instances can use the same internal button IDs without mixing focus or actions. The first version leaves out slots, loops, component-local state, and remote imports.

## Implementation order

1. Extend the parser with import declarations, component call nodes, and span-aware props. Preserve existing documents.
2. Resolve a registry of Zig component contracts and build a dependency graph under the app source root. Reject path traversal, cycles, and duplicate names with an import trace.
3. Validate props and handlers and lower component calls to the existing view tree. Test two instances with independent IDs, focus, and callbacks.
4. In dev, watch dependencies and rebuild transactionally. Changes to a shared file update all instances; invalid edits keep the last good tree and report the correct file.
5. In release, embed the source graph and reuse validation and style resolution at comptime. Verify that the shipped app retains no parser or import loader.
6. Migrate one example to reusable components and compare dev/release output, including a dependency edit in dev and precise compile-fail diagnostics.

Decide how Zig declares defaulted props, how parent callbacks map into component actions, and how instances name their scoped keys before writing the parser changes. Add composition slots only when an example needs them.
