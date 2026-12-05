const markup = @import("justui").markup;

test "the release document compiler rejects misspelled style tokens" {
    _ = markup.Program(void).initComptime("Broken.jui", "<div>\n  <p class=\"p-4 bg-blu-500\">text</p>\n</div>", .{});
}
