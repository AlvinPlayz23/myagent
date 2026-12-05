# M6: shared Tailwind resolver

The counter and any other markup document call the same allocation-free class resolver. [M7](grid.md) adds grid utilities through the same API. It translates each supported token into a field on a view style. A typed Zig theme can override or extend the Tailwind v3.4.17 palette and pixel spacing scale.

The same resolver runs at runtime and at comptime. Runtime failures expose byte spans inside the class list; the markup layer maps those spans back to the source file. The comptime API accepts an optional source origin through `resolveComptimeAt` and reports the offending token at its file, line, and column. Static callers get just the resolved style values. The counter still reads its markup at runtime; full document compilation and parser removal are M9.

| Area | Examples |
| --- | --- |
| Flexbox | `flex`, `flex-row`, `flex-col`, `flex-wrap`, `items-center`, `justify-between`, `grow`, `shrink-0` |
| Spacing and sizing | `p-4`, `px-6`, `pt-2`, `gap-3`, `w-1/2`, `h-11`, `w-full`, `max-w-[460px]` |
| Colors and opacity | `bg-blue-500`, `text-white`, `border-zinc-700`, `bg-[#70e3c0]`, `opacity-50` |
| Typography | `text-sm`, `text-xl`, `text-[25px]`, `font-normal`, `font-bold`, `text-center` |
| Borders and shadows | `border`, `border-2`, `rounded-lg`, `rounded-[15px]`, `shadow-lg`, `shadow-none` |
| Visual states | `hover:bg-blue-400`, `focus:border-2`, `disabled:opacity-50` |

The default flex direction is column. This is a native style subset, not a CSS cascade: there is no inheritance, media query support, compound variants, arbitrary CSS expression evaluation, or per-side border/gap support. Opacity applies to each painted primitive and text on its own node, not as group compositing. Bold uses FreeType's synthetic emboldening and caches its glyphs separately from normal text.

Tests validate the counter's actual class strings at comptime, check that misspelled utilities fail compilation at an exact source location, and exercise runtime style errors and visual states against the native counter.
